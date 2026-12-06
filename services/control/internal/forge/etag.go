package forge

import (
	"bytes"
	"fmt"
	"io"
	"maps"
	"net/http"
	"sync"
)

// maxCachedBody caps one stored answer, so a huge answer cannot grow control's memory.
const maxCachedBody = 8 << 20

// ETagCache makes every repeated GET a conditional request (spec 0003, R-7). It keeps the last
// ETag and body per URL, sends If-None-Match, and answers a 304 with the stored body as a 200,
// which GitHub does not count against the rate limit. The memory is lost on restart, so the first
// read after a restart is a full read. It is safe for concurrent use.
type ETagCache struct {
	next http.RoundTripper

	mu      sync.Mutex
	entries map[string]etagEntry
}

type etagEntry struct {
	etag   string
	header http.Header
	body   []byte
}

// NewETagCache returns an ETagCache in front of next.
func NewETagCache(next http.RoundTripper) *ETagCache {
	return &ETagCache{next: next, entries: map[string]etagEntry{}}
}

// RoundTrip implements http.RoundTripper.
func (c *ETagCache) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Method != http.MethodGet || req.Header.Get("If-None-Match") != "" {
		return c.next.RoundTrip(req)
	}
	key := req.URL.String()
	c.mu.Lock()
	cached, ok := c.entries[key]
	c.mu.Unlock()
	if ok {
		req = req.Clone(req.Context())
		req.Header.Set("If-None-Match", cached.etag)
	}
	resp, err := c.next.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	switch {
	case resp.StatusCode == http.StatusNotModified && ok:
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		return stored(req, resp, cached), nil
	case resp.StatusCode == http.StatusOK && resp.Header.Get("ETag") != "":
		return c.store(key, resp)
	}
	return resp, nil
}

// store keeps a 200 answer with an ETag and hands the caller a fresh copy of its body. An answer
// above maxCachedBody is not kept, and the caller reads it whole from the network.
func (c *ETagCache) store(key string, resp *http.Response) (*http.Response, error) {
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxCachedBody+1))
	if err != nil {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("read github answer: %w", err)
	}
	if len(body) > maxCachedBody {
		resp.Body = readCloser{io.MultiReader(bytes.NewReader(body), resp.Body), resp.Body}
		return resp, nil
	}
	_ = resp.Body.Close()
	c.mu.Lock()
	c.entries[key] = etagEntry{etag: resp.Header.Get("ETag"), header: resp.Header.Clone(), body: body}
	c.mu.Unlock()
	resp.Body = io.NopCloser(bytes.NewReader(body))
	return resp, nil
}

// readCloser reads from one reader and closes another.
type readCloser struct {
	io.Reader
	io.Closer
}

// stored answers a 304 as the stored 200, keeping the fresh rate limit headers of the 304.
func stored(req *http.Request, notModified *http.Response, e etagEntry) *http.Response {
	h := e.header.Clone()
	maps.Copy(h, notModified.Header)
	return &http.Response{
		Status:        "200 OK",
		StatusCode:    http.StatusOK,
		Proto:         notModified.Proto,
		ProtoMajor:    notModified.ProtoMajor,
		ProtoMinor:    notModified.ProtoMinor,
		Header:        h,
		Body:          io.NopCloser(bytes.NewReader(e.body)),
		ContentLength: int64(len(e.body)),
		Request:       req,
	}
}
