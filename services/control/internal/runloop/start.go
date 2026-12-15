// Package runloop holds control's loop: the start sequence now (spec 0003, AC-3 and AC-4), and
// polling, picking, starting and following runs from #7 and #28 on. It defines the ports it needs
// (Runs, GitHub, Git) and never imports an adapter.
package runloop

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync/atomic"
	"time"
)

// The backoff for a network error or a GitHub outage (spec 0003, AC-3).
const (
	minBackoff = time.Second
	maxBackoff = 60 * time.Second
)

// ErrBadValue reports a check that only a changed setting can fix: a 401, a 403 that is not a rate
// limit, a 404, a login mismatch, a missing push permission, an SSH auth failure, or a host key
// that still does not match after reading /meta again. control stops with exit 1 on it.
var ErrBadValue = errors.New("bad value")

// ErrHostKeyMismatch reports an SSH host key that none of GitHub's /meta keys matches.
var ErrHostKeyMismatch = errors.New("ssh host key does not match GitHub's /meta keys")

// RateLimitError reports a rate limit answer. Until is when GitHub allows the next call; zero
// means GitHub named no time, so the caller backs off as for an outage.
type RateLimitError struct {
	Until time.Time
	Err   error
}

func (e *RateLimitError) Error() string { return "rate limited: " + e.Err.Error() }

func (e *RateLimitError) Unwrap() error { return e.Err }

// CheckError names the start check that failed, for the one problem line control logs.
type CheckError struct {
	Check string
	Err   error
}

func (e *CheckError) Error() string { return e.Check + ": " + e.Err.Error() }

func (e *CheckError) Unwrap() error { return e.Err }

// Repo is what the start sequence needs to know about the repo on GitHub.
type Repo struct {
	DefaultBranch string
	Push          bool // the token may push
}

// Runs lists the runs runner reports (GET /v1/runs).
type Runs interface {
	// Live reports whether runner lists any run, live or exited but not yet confirmed (R-5).
	Live(ctx context.Context) (bool, error)
}

// GitHub is the part of the GitHub API the start sequence reads.
type GitHub interface {
	// Login returns the login the API token belongs to (GET /user).
	Login(ctx context.Context) (string, error)
	// Repo reads the repo of ADP_REPO_URL (GET /repos/{owner}/{name}).
	Repo(ctx context.Context) (Repo, error)
	// SSHHostKeys returns GitHub's SSH host keys as authorized key lines (GET /meta).
	SSHHostKeys(ctx context.Context) ([]string, error)
}

// Git is the checkout of ADP_REPO_URL that control alone writes.
type Git interface {
	// Check lists the remote's refs over SSH (ls-remote), trusting only hostKeys.
	Check(ctx context.Context, hostKeys []string) error
	// Ensure opens the checkout, or empties it and clones branch when it cannot be opened or its
	// origin differs from ADP_REPO_URL.
	Ensure(ctx context.Context, branch string, hostKeys []string) error
}

// Start runs control's start sequence and keeps the readiness it reports.
type Start struct {
	Runs   Runs
	GitHub GitHub
	Git    Git
	Login  string // ADP_PLATFORM_LOGIN
	Log    *slog.Logger
	// Sleep waits d or until ctx ends; nil means a real timer. Tests replace it.
	Sleep func(ctx context.Context, d time.Duration) error
	// Now returns the current time; nil means time.Now. Tests replace it.
	Now func() time.Time

	ready atomic.Bool
}

// Ready reports whether the start sequence has passed. It is safe from any goroutine.
func (s *Start) Ready() bool { return s.ready.Load() }

// Run runs the sequence until it passes, ctx ends, or a check finds a bad value. A network error,
// a GitHub 5xx or a rate limit is retried: after the rate limit's time, else with backoff from 1
// second doubling to 60 seconds. It returns nil once ready, ctx's error when ctx ends, and an error
// wrapping ErrBadValue (and naming the check in a CheckError) when control must stop.
func (s *Start) Run(ctx context.Context) error {
	backoff := minBackoff
	for {
		err := s.once(ctx)
		if err == nil {
			s.ready.Store(true)
			s.Log.InfoContext(ctx, "start checks passed; control is ready")
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, ErrBadValue) {
			return err
		}
		wait := backoff
		if until, ok := rateLimitUntil(err); ok {
			wait = max(until.Sub(s.now()), 0)
		} else {
			backoff = min(backoff*2, maxBackoff)
		}
		s.Log.WarnContext(ctx, "start check not passed yet; retrying",
			slog.String("check", checkName(err)), slog.Duration("wait", wait), slog.Any("error", err))
		if err := s.sleep(ctx, wait); err != nil {
			return err
		}
	}
}

// once runs every check one time, in the order of AC-3.
func (s *Start) once(ctx context.Context) error {
	live, err := s.Runs.Live(ctx)
	if err != nil {
		return &CheckError{"runner runs", err}
	}
	login, err := s.GitHub.Login(ctx)
	if err != nil {
		return &CheckError{"token login", err}
	}
	if !strings.EqualFold(login, s.Login) {
		return &CheckError{"token login", fmt.Errorf("%w: the token belongs to %q, not ADP_PLATFORM_LOGIN %q",
			ErrBadValue, login, s.Login)}
	}
	repo, err := s.GitHub.Repo(ctx)
	if err != nil {
		return &CheckError{"repo", err}
	}
	if !repo.Push {
		return &CheckError{"repo push permission", fmt.Errorf("%w: the token may not push to the repo", ErrBadValue)}
	}
	keys, err := s.checkSSH(ctx)
	if err != nil {
		return err
	}
	if live {
		// R-5: a listed run means reattach; the checkout belongs to that run.
		s.Log.InfoContext(ctx, "runner lists a run; the workspace is left as it is")
		return nil
	}
	if err := s.Git.Ensure(ctx, repo.DefaultBranch, keys); err != nil {
		return &CheckError{"workspace", err}
	}
	return nil
}

// checkSSH reads GitHub's host keys and runs ls-remote. On a host key mismatch it reads /meta once
// more, since GitHub may have rotated a key, and a mismatch that remains is a bad value.
func (s *Start) checkSSH(ctx context.Context) ([]string, error) {
	keys, err := s.GitHub.SSHHostKeys(ctx)
	if err != nil {
		return nil, &CheckError{"ssh host keys", err}
	}
	err = s.Git.Check(ctx, keys)
	if errors.Is(err, ErrHostKeyMismatch) {
		s.Log.WarnContext(ctx, "ssh host key mismatch; reading /meta once more")
		if keys, err = s.GitHub.SSHHostKeys(ctx); err != nil {
			return nil, &CheckError{"ssh host keys", err}
		}
		err = s.Git.Check(ctx, keys)
		if errors.Is(err, ErrHostKeyMismatch) {
			return nil, &CheckError{"ssh host key", fmt.Errorf("%w: %w", ErrBadValue, err)}
		}
	}
	if err != nil {
		return nil, &CheckError{"ssh ls-remote", err}
	}
	return keys, nil
}

func (s *Start) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Start) sleep(ctx context.Context, d time.Duration) error {
	if s.Sleep != nil {
		return s.Sleep(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// rateLimitUntil returns the time a rate limit names, if err is one that names a time.
func rateLimitUntil(err error) (time.Time, bool) {
	var rl *RateLimitError
	if errors.As(err, &rl) && !rl.Until.IsZero() {
		return rl.Until, true
	}
	return time.Time{}, false
}

// checkName returns the check a CheckError names, or "start".
func checkName(err error) string {
	if ce, ok := errors.AsType[*CheckError](err); ok {
		return ce.Check
	}
	return "start"
}
