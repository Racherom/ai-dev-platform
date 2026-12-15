package forge

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/racherom/ai-dev-platform/services/control/internal/runloop"
)

const token = "github_pat_not-a-real-token-0123456789"

func TestParseRepoURL(t *testing.T) {
	cases := map[string]struct {
		raw        string
		defaultAPI bool
		want       Repo
		wantErr    bool
	}{
		"scp form":           {"git@github.com:acme/widgets.git", true, Repo{Host: "github.com", Owner: "acme", Name: "widgets"}, false},
		"ssh form":           {"ssh://git@github.com/acme/wid.gets.git", true, Repo{Host: "github.com", Owner: "acme", Name: "wid.gets"}, false},
		"ssh form with port": {"ssh://git@github.com:22/acme/widgets.git", true, Repo{Host: "github.com", Owner: "acme", Name: "widgets"}, false},
		"other host":         {"git@gitlab.com:acme/widgets.git", true, Repo{}, true},
		"other host in test": {"ssh://git@127.0.0.1:2222/acme/widgets.git", false, Repo{Host: "127.0.0.1", Owner: "acme", Name: "widgets"}, false},
		"file in test":       {"file:///srv/git/acme/widgets.git", false, Repo{Owner: "acme", Name: "widgets"}, false},
		"file with real api": {"file:///srv/git/acme/widgets.git", true, Repo{}, true},
		"https":              {"https://github.com/acme/widgets.git", true, Repo{}, true},
		"ssh without .git":   {"ssh://git@github.com/acme/widgets", true, Repo{}, true},
		"ssh other user":     {"ssh://root@github.com/acme/widgets.git", true, Repo{}, true},
		"file one segment":   {"file:///widgets.git", false, Repo{}, true},
		"file dot dot":       {"file:///srv/acme/..", false, Repo{}, true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got, err := ParseRepoURL(tc.raw, tc.defaultAPI)
			if (err != nil) != tc.wantErr {
				t.Fatalf("got %v, want error %v", err, tc.wantErr)
			}
			if err != nil {
				if !errors.Is(err, ErrRepoURL) {
					t.Errorf("got %v, want ErrRepoURL", err)
				}
				return
			}
			tc.want.URL = tc.raw
			if got != tc.want {
				t.Errorf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

// fakeGitHub answers the start sequence's reads, or status with headers for every call.
func fakeGitHub(t *testing.T, status int, header http.Header) (*GitHub, *atomic.Int32) {
	t.Helper()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Authorization") != "Bearer "+token {
			t.Errorf("%s: no or wrong token", r.URL.Path)
		}
		maps.Copy(w.Header(), header)
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"message":"no"}`)
			return
		}
		switch r.URL.Path {
		case "/user":
			_, _ = io.WriteString(w, `{"login":"adp-bot","id":7}`)
		case "/repos/acme/widgets":
			_, _ = io.WriteString(w, `{"default_branch":"trunk","permissions":{"push":true}}`)
		case "/meta":
			_, _ = io.WriteString(w, `{"ssh_keys":["ssh-ed25519 AAAA"]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	base, _ := url.Parse(srv.URL)
	g, err := NewGitHub(base, token+"\n", Repo{Owner: "acme", Name: "widgets"}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	return g, &calls
}

// AC-3: the three reads of the start sequence, with the token trimmed and sent.
func TestGitHubReads(t *testing.T) {
	g, _ := fakeGitHub(t, http.StatusOK, nil)
	ctx := context.Background()
	if login, err := g.Login(ctx); err != nil || login != "adp-bot" {
		t.Errorf("login: %q, %v", login, err)
	}
	if repo, err := g.Repo(ctx); err != nil || repo != (runloop.Repo{DefaultBranch: "trunk", Push: true}) {
		t.Errorf("repo: %+v, %v", repo, err)
	}
	if keys, err := g.SSHHostKeys(ctx); err != nil || len(keys) != 1 {
		t.Errorf("meta: %v, %v", keys, err)
	}
}

// AC-3: the answer decides bad value, rate limit or outage.
func TestGitHubClassifies(t *testing.T) {
	reset := time.Now().Add(time.Hour).Truncate(time.Second)
	cases := map[string]struct {
		status    int
		header    http.Header
		wantBad   bool
		wantLimit bool
		wantUntil time.Time
	}{
		"401":                        {401, nil, true, false, time.Time{}},
		"403 forbidden":              {403, nil, true, false, time.Time{}},
		"404":                        {404, nil, true, false, time.Time{}},
		"500":                        {500, nil, false, false, time.Time{}},
		"503":                        {503, nil, false, false, time.Time{}},
		"403 rate limit with reset":  {403, http.Header{"X-Ratelimit-Remaining": {"0"}, "X-Ratelimit-Reset": {strconv.FormatInt(reset.Unix(), 10)}}, false, true, reset},
		"403 secondary retry after":  {403, http.Header{"Retry-After": {"0"}}, false, true, time.Now()},
		"429 without headers":        {429, nil, false, true, time.Time{}},
		"403 with remaining quota":   {403, http.Header{"X-Ratelimit-Remaining": {"42"}}, true, false, time.Time{}},
		"429 retry after http date":  {429, http.Header{"Retry-After": {reset.UTC().Format(http.TimeFormat)}}, false, true, reset},
		"429 reset ignored for date": {429, http.Header{"X-Ratelimit-Reset": {"not-a-number"}}, false, true, time.Time{}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			g, _ := fakeGitHub(t, tc.status, tc.header)
			_, err := g.Login(context.Background())
			if err == nil {
				t.Fatal("no error")
			}
			if errors.Is(err, runloop.ErrBadValue) != tc.wantBad {
				t.Errorf("bad value: got %v, want %v", err, tc.wantBad)
			}
			var rl *runloop.RateLimitError
			if errors.As(err, &rl) != tc.wantLimit {
				t.Fatalf("rate limit: got %v, want %v", err, tc.wantLimit)
			}
			if rl != nil && rl.Until.Sub(tc.wantUntil).Abs() > 2*time.Second {
				t.Errorf("until %v, want %v", rl.Until, tc.wantUntil)
			}
		})
	}
}

// R-7: a repeated GET sends If-None-Match and a 304 hands back the stored body.
func TestETagCache(t *testing.T) {
	var full, notModified atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Ratelimit-Remaining", strconv.Itoa(int(5000-full.Load())))
		if r.Header.Get("If-None-Match") == `"v1"` {
			notModified.Add(1)
			w.WriteHeader(http.StatusNotModified)
			return
		}
		full.Add(1)
		w.Header().Set("ETag", `"v1"`)
		_, _ = io.WriteString(w, `{"login":"adp-bot"}`)
	}))
	t.Cleanup(srv.Close)
	client := &http.Client{Transport: NewETagCache(http.DefaultTransport)}
	for i := range 3 {
		req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL+"/user", nil)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK || string(body) != `{"login":"adp-bot"}` {
			t.Errorf("call %d: %d %q", i, resp.StatusCode, body)
		}
	}
	if full.Load() != 1 || notModified.Load() != 2 {
		t.Errorf("full reads %d, 304s %d; want 1 and 2", full.Load(), notModified.Load())
	}
}

// getBody sends one GET through client and returns the status, a header and the whole body.
func getBody(t *testing.T, client *http.Client, target, header string) (int, string, []byte) {
	t.Helper()
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, target, nil)
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, resp.Header.Get(header), body
}

// R-7: only a GET is made conditional and cached; a write always goes out plain.
func TestETagCachePassesNonGETThrough(t *testing.T) {
	var conditional atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") != "" {
			conditional.Add(1)
		}
		w.Header().Set("ETag", `"v1"`)
		_, _ = io.WriteString(w, `{}`)
	}))
	t.Cleanup(srv.Close)
	client := &http.Client{Transport: NewETagCache(http.DefaultTransport)}
	for range 2 {
		req, _ := http.NewRequestWithContext(context.Background(), http.MethodPost, srv.URL+"/x", nil)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
	}
	if conditional.Load() != 0 {
		t.Errorf("a POST was sent with If-None-Match %d times", conditional.Load())
	}
}

// R-7: a 304 answers with the stored body but the fresh rate limit headers, so the caller never
// acts on a stale quota.
func TestETagCacheKeepsFreshHeadersOn304(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("ETag", `"v1"`)
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("X-Ratelimit-Remaining", "4999")
			_, _ = io.WriteString(w, `{"a":1}`)
			return
		}
		w.Header().Set("X-Ratelimit-Remaining", "4998")
		w.WriteHeader(http.StatusNotModified)
	}))
	t.Cleanup(srv.Close)
	client := &http.Client{Transport: NewETagCache(http.DefaultTransport)}
	getBody(t, client, srv.URL+"/meta", "")

	status, remaining, body := getBody(t, client, srv.URL+"/meta", "X-Ratelimit-Remaining")

	if status != http.StatusOK || string(body) != `{"a":1}` {
		t.Errorf("got %d %q, want the stored 200", status, body)
	}
	if remaining != "4998" {
		t.Errorf("X-Ratelimit-Remaining %q, want the fresh 4998", remaining)
	}
}

// R-7: the cache keys by full URL, so a different query never gets another URL's body.
func TestETagCacheKeysByURL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") != "" {
			t.Errorf("%s: conditional on a URL never read", r.URL)
		}
		w.Header().Set("ETag", `"`+r.URL.RawQuery+`"`)
		_, _ = io.WriteString(w, r.URL.RawQuery)
	}))
	t.Cleanup(srv.Close)
	client := &http.Client{Transport: NewETagCache(http.DefaultTransport)}
	_, _, one := getBody(t, client, srv.URL+"/issues?page=1", "")
	_, _, two := getBody(t, client, srv.URL+"/issues?page=2", "")
	if string(one) != "page=1" || string(two) != "page=2" {
		t.Errorf("got %q and %q", one, two)
	}
}

// An answer above maxCachedBody still reaches the caller whole, but is not kept, so the next read
// is a full read again.
func TestETagCacheSkipsOversizedBody(t *testing.T) {
	big := make([]byte, maxCachedBody+10)
	for i := range big {
		big[i] = 'x'
	}
	var conditional atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") != "" {
			conditional.Add(1)
		}
		w.Header().Set("ETag", `"big"`)
		_, _ = w.Write(big)
	}))
	t.Cleanup(srv.Close)
	client := &http.Client{Transport: NewETagCache(http.DefaultTransport)}

	_, _, body := getBody(t, client, srv.URL+"/big", "")
	getBody(t, client, srv.URL+"/big", "")

	if len(body) != len(big) {
		t.Errorf("read %d bytes, want %d", len(body), len(big))
	}
	if conditional.Load() != 0 {
		t.Error("an oversized answer was cached")
	}
}

// AC-3: Repo and SSHHostKeys sort failures like Login does: a 404 is a bad value, a 503 is retried.
func TestGitHubRepoAndMetaClassify(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusServiceUnavailable} {
		g, _ := fakeGitHub(t, status, nil)
		wantBad := status == http.StatusNotFound
		_, repoErr := g.Repo(context.Background())
		_, metaErr := g.SSHHostKeys(context.Background())
		for call, err := range map[string]error{"repo": repoErr, "meta": metaErr} {
			if err == nil || errors.Is(err, runloop.ErrBadValue) != wantBad {
				t.Errorf("%s on %d: got %v, want bad value %v", call, status, err, wantBad)
			}
		}
	}
}

// AC-3: an answer that lacks what the start needs is an error, never a silent empty value.
func TestGitHubRejectsIncompleteAnswers(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/acme/widgets":
			_, _ = io.WriteString(w, `{"permissions":{"push":true}}`)
		case "/meta":
			_, _ = io.WriteString(w, `{"ssh_keys":[]}`)
		}
	}))
	t.Cleanup(srv.Close)
	base, _ := url.Parse(srv.URL)
	g, err := NewGitHub(base, token, Repo{Owner: "acme", Name: "widgets"}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := g.Repo(context.Background()); err == nil {
		t.Error("repo without default_branch: no error")
	}
	if keys, err := g.SSHHostKeys(context.Background()); err == nil {
		t.Errorf("meta without ssh_keys: got %v, no error", keys)
	}
}

// AC-5 and the log rule: every call logs method, path and status, and never the token, also when
// the call fails.
func TestGitHubLogsCallsWithoutToken(t *testing.T) {
	var logs bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&logs, nil))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"login":"adp-bot"}`)
	}))
	base, _ := url.Parse(srv.URL)
	g, err := NewGitHub(base, token, Repo{Owner: "acme", Name: "widgets"}, log)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := g.Login(context.Background()); err != nil {
		t.Fatal(err)
	}
	srv.Close()
	if _, err := g.Login(context.Background()); err == nil {
		t.Fatal("a closed server answered")
	}

	out := logs.String()
	for _, want := range []string{`"msg":"github call"`, `"method":"GET"`, `"path":"/user"`, `"status":200`, `"msg":"github call failed"`} {
		if !strings.Contains(out, want) {
			t.Errorf("log lacks %s:\n%s", want, out)
		}
	}
	if strings.Contains(out, token) || strings.Contains(out, "Bearer") {
		t.Errorf("log holds the token:\n%s", out)
	}
}
