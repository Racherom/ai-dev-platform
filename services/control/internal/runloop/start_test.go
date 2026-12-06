package runloop

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"testing"
	"time"
)

var errOutage = errors.New("503 service unavailable")

// fakes answers each port from a queue of errors; an empty queue answers success.
type fakes struct {
	live      bool
	login     string
	repo      Repo
	runsErrs  []error
	loginErrs []error
	repoErrs  []error
	keysErrs  []error
	checkErrs []error
	ensureErr error

	keysCalls  int
	ensured    []string
	checkedFor [][]string
}

func pop(q *[]error) error {
	if len(*q) == 0 {
		return nil
	}
	err := (*q)[0]
	*q = (*q)[1:]
	return err
}

func (f *fakes) Live(context.Context) (bool, error) { return f.live, pop(&f.runsErrs) }

func (f *fakes) Login(context.Context) (string, error) { return f.login, pop(&f.loginErrs) }

func (f *fakes) Repo(context.Context) (Repo, error) { return f.repo, pop(&f.repoErrs) }

func (f *fakes) SSHHostKeys(context.Context) ([]string, error) {
	f.keysCalls++
	return []string{fmt.Sprintf("key-%d", f.keysCalls)}, pop(&f.keysErrs)
}

func (f *fakes) Check(_ context.Context, keys []string) error {
	f.checkedFor = append(f.checkedFor, keys)
	return pop(&f.checkErrs)
}

func (f *fakes) Ensure(_ context.Context, branch string, _ []string) error {
	f.ensured = append(f.ensured, branch)
	return f.ensureErr
}

// newStart wires f into a Start whose sleeps are recorded instead of waited.
func newStart(f *fakes, now time.Time) (*Start, *[]time.Duration) {
	var slept []time.Duration
	return &Start{
		Runs: f, GitHub: f, Git: f,
		Login: "adp-bot",
		Log:   slog.New(slog.DiscardHandler),
		Sleep: func(_ context.Context, d time.Duration) error { slept = append(slept, d); return nil },
		Now:   func() time.Time { return now },
	}, &slept
}

func goodFakes() *fakes {
	return &fakes{login: "ADP-Bot", repo: Repo{DefaultBranch: "main", Push: true}}
}

// AC-3, AC-4: every check passes, the checkout is ensured at the default branch, control is ready.
func TestStartPasses(t *testing.T) {
	f := goodFakes()
	s, slept := newStart(f, time.Now())
	if err := s.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !s.Ready() {
		t.Error("not ready after the sequence passed")
	}
	if !slices.Equal(f.ensured, []string{"main"}) {
		t.Errorf("ensured %v, want [main]", f.ensured)
	}
	if len(*slept) != 0 {
		t.Errorf("slept %v on a clean pass", *slept)
	}
}

// AC-3, R-5: a run listed by runner leaves the workspace alone, and control still turns ready.
func TestStartLeavesWorkspaceToLiveRun(t *testing.T) {
	f := goodFakes()
	f.live = true
	s, _ := newStart(f, time.Now())
	if err := s.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(f.ensured) != 0 {
		t.Errorf("the workspace was touched under a live run: %v", f.ensured)
	}
	if !s.Ready() {
		t.Error("not ready")
	}
}

// AC-3: each bad value stops with ErrBadValue and names its check; control never turns ready.
func TestStartStopsOnBadValue(t *testing.T) {
	bad := fmt.Errorf("%w: 401 bad credentials", ErrBadValue)
	cases := map[string]struct {
		change func(f *fakes)
		check  string
	}{
		"401 on login":           {func(f *fakes) { f.loginErrs = []error{bad} }, "token login"},
		"other login":            {func(f *fakes) { f.login = "someone-else" }, "token login"},
		"404 on repo":            {func(f *fakes) { f.repoErrs = []error{bad} }, "repo"},
		"no push permission":     {func(f *fakes) { f.repo.Push = false }, "repo push permission"},
		"ssh auth failure":       {func(f *fakes) { f.checkErrs = []error{bad} }, "ssh ls-remote"},
		"host key stays unknown": {func(f *fakes) { f.checkErrs = []error{ErrHostKeyMismatch, ErrHostKeyMismatch} }, "ssh host key"},
		"bad value after outage": {func(f *fakes) { f.loginErrs = []error{errOutage, bad} }, "token login"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f := goodFakes()
			tc.change(f)
			s, _ := newStart(f, time.Now())
			err := s.Run(context.Background())
			if !errors.Is(err, ErrBadValue) {
				t.Fatalf("got %v, want ErrBadValue", err)
			}
			var ce *CheckError
			if !errors.As(err, &ce) || ce.Check != tc.check {
				t.Errorf("got check %v, want %q", err, tc.check)
			}
			if s.Ready() || len(f.ensured) != 0 {
				t.Error("a bad value turned ready or touched the workspace")
			}
		})
	}
}

// AC-3: a host key mismatch reads /meta once more, and the new keys pass.
func TestStartRereadsMetaOnMismatch(t *testing.T) {
	f := goodFakes()
	f.checkErrs = []error{ErrHostKeyMismatch}
	s, _ := newStart(f, time.Now())
	if err := s.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	want := [][]string{{"key-1"}, {"key-2"}}
	if !slices.EqualFunc(f.checkedFor, want, slices.Equal) {
		t.Errorf("checked with %v, want %v", f.checkedFor, want)
	}
}

// AC-3: an outage retries with backoff from 1 second doubling to 60; a rate limit waits until its
// time, or backs off when it names none.
func TestStartRetries(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	outages := func(n int) []error {
		q := make([]error, n)
		for i := range q {
			q[i] = errOutage
		}
		return q
	}
	cases := map[string]struct {
		change func(f *fakes)
		want   []time.Duration
	}{
		"runner unreachable": {
			func(f *fakes) { f.runsErrs = outages(3) },
			[]time.Duration{time.Second, 2 * time.Second, 4 * time.Second},
		},
		"backoff caps at 60s": {
			func(f *fakes) { f.loginErrs = outages(8) },
			seconds(1, 2, 4, 8, 16, 32, 60, 60),
		},
		"rate limit with a time": {
			func(f *fakes) {
				f.repoErrs = []error{&RateLimitError{Until: now.Add(90 * time.Second), Err: errOutage}}
			},
			[]time.Duration{90 * time.Second},
		},
		"rate limit in the past": {
			func(f *fakes) { f.loginErrs = []error{&RateLimitError{Until: now.Add(-time.Second), Err: errOutage}} },
			[]time.Duration{0},
		},
		"rate limit without a time": {
			func(f *fakes) { f.loginErrs = []error{&RateLimitError{Err: errOutage}, errOutage} },
			[]time.Duration{time.Second, 2 * time.Second},
		},
		"meta unreachable once": {
			func(f *fakes) { f.keysErrs = []error{errOutage} },
			[]time.Duration{time.Second},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f := goodFakes()
			tc.change(f)
			s, slept := newStart(f, now)
			if err := s.Run(context.Background()); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(*slept, tc.want) {
				t.Errorf("slept %v, want %v", *slept, tc.want)
			}
			if !s.Ready() {
				t.Error("not ready after recovery")
			}
		})
	}
}

func seconds(n ...int) []time.Duration {
	d := make([]time.Duration, len(n))
	for i, v := range n {
		d[i] = time.Duration(v) * time.Second
	}
	return d
}

// A cancelled start returns the context's error and stays unready.
func TestStartStopsOnCancel(t *testing.T) {
	f := goodFakes()
	f.runsErrs = []error{errOutage}
	s, _ := newStart(f, time.Now())
	ctx, cancel := context.WithCancel(context.Background())
	s.Sleep = func(context.Context, time.Duration) error { cancel(); return context.Canceled }
	if err := s.Run(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, want context.Canceled", err)
	}
	if s.Ready() {
		t.Error("ready after cancel")
	}
}
