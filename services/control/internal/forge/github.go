package forge

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/go-github/v93/github"

	"github.com/racherom/ai-dev-platform/services/control/internal/runloop"
)

// requestTimeout bounds one GitHub API call.
const requestTimeout = 30 * time.Second

// GitHub reads the platform account and its repo through the REST API. It is safe for concurrent
// use.
type GitHub struct {
	client *github.Client
	repo   Repo
}

// NewGitHub returns a client for the API at base that sends token (trailing whitespace trimmed)
// only to that origin. Every call goes through the ETag cache (R-7) and logs method, path and
// status, never a body or the token. go-github's own rate limit check stays off, so every rate
// limit decision comes from a real answer.
func NewGitHub(base *url.URL, token string, repo Repo, log *slog.Logger) (*GitHub, error) {
	token = strings.TrimRight(token, " \t\r\n")
	baseURL := base.String()
	if !strings.HasSuffix(baseURL, "/") {
		baseURL += "/"
	}
	transport := NewETagCache(&logTransport{next: http.DefaultTransport, log: log})
	c, err := github.NewClient(
		github.WithHTTPClient(&http.Client{Transport: transport, Timeout: requestTimeout}),
		github.WithURLs(&baseURL, &baseURL),
		github.WithAuthToken(token),
		github.WithDisableRateLimitCheck(),
	)
	if err != nil {
		return nil, fmt.Errorf("github client: %w", err)
	}
	return &GitHub{client: c, repo: repo}, nil
}

// Login returns the login the token belongs to (GET /user).
func (g *GitHub) Login(ctx context.Context) (string, error) {
	u, resp, err := g.client.Users.Get(ctx, "")
	if err != nil {
		return "", classify(resp, err)
	}
	return u.GetLogin(), nil
}

// Repo reads the default branch and the push permission (GET /repos/{owner}/{name}).
func (g *GitHub) Repo(ctx context.Context) (runloop.Repo, error) {
	r, resp, err := g.client.Repositories.Get(ctx, g.repo.Owner, g.repo.Name)
	if err != nil {
		return runloop.Repo{}, classify(resp, err)
	}
	if r.GetDefaultBranch() == "" {
		return runloop.Repo{}, errors.New("repo answer names no default branch")
	}
	return runloop.Repo{
		DefaultBranch: r.GetDefaultBranch(),
		Push:          r.GetPermissions().GetPush(),
	}, nil
}

// SSHHostKeys returns GitHub's SSH host keys (GET /meta, field ssh_keys).
func (g *GitHub) SSHHostKeys(ctx context.Context) ([]string, error) {
	m, resp, err := g.client.Meta.Get(ctx)
	if err != nil {
		return nil, classify(resp, err)
	}
	if len(m.SSHKeys) == 0 {
		return nil, errors.New("meta answer lists no ssh_keys")
	}
	return m.SSHKeys, nil
}

// classify turns a failed call into the kinds the start sequence branches on (spec 0003, AC-3): a
// rate limit (a 429, or a 403 with x-ratelimit-remaining: 0 or Retry-After) becomes a
// runloop.RateLimitError; a 401, another 403 or a 404 wraps runloop.ErrBadValue; everything else
// (no answer, a 5xx) stays a plain error the caller retries with backoff.
func classify(resp *github.Response, err error) error {
	if resp == nil || resp.Response == nil {
		return err
	}
	h := resp.Header
	status := resp.StatusCode
	limited := status == http.StatusTooManyRequests ||
		status == http.StatusForbidden && (h.Get("X-Ratelimit-Remaining") == "0" || h.Get("Retry-After") != "")
	switch {
	case limited:
		return &runloop.RateLimitError{Until: retryTime(h, time.Now()), Err: err}
	case status == http.StatusUnauthorized, status == http.StatusForbidden, status == http.StatusNotFound:
		return fmt.Errorf("%w: %w", runloop.ErrBadValue, err)
	}
	return err
}

// retryTime reads when GitHub allows the next call: Retry-After (seconds or an HTTP date) first,
// else x-ratelimit-reset (Unix seconds), else zero.
func retryTime(h http.Header, now time.Time) time.Time {
	if ra := h.Get("Retry-After"); ra != "" {
		if secs, err := strconv.Atoi(ra); err == nil && secs >= 0 {
			return now.Add(time.Duration(secs) * time.Second)
		}
		if t, err := http.ParseTime(ra); err == nil {
			return t
		}
	}
	if reset := h.Get("X-Ratelimit-Reset"); reset != "" {
		if secs, err := strconv.ParseInt(reset, 10, 64); err == nil {
			return time.Unix(secs, 0)
		}
	}
	return time.Time{}
}

// logTransport logs one line per GitHub call: method, path and status (304 included).
type logTransport struct {
	next http.RoundTripper
	log  *slog.Logger
}

func (t *logTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.next.RoundTrip(req)
	if err != nil {
		t.log.WarnContext(req.Context(), "github call failed",
			slog.String("method", req.Method), slog.String("path", req.URL.Path), slog.Any("error", err))
		return nil, err
	}
	t.log.InfoContext(req.Context(), "github call",
		slog.String("method", req.Method), slog.String("path", req.URL.Path), slog.Int("status", resp.StatusCode))
	return resp, nil
}
