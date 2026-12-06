package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-git/go-billy/v5/osfs"
	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/cache"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/storage/filesystem"
	"github.com/racherom/modular-platform/sdk"

	"github.com/racherom/ai-dev-platform/services/control/internal/config"
)

// bareOrigin makes a bare repo with one commit on trunk at <dir>/acme/widgets.git.
func bareOrigin(t *testing.T) (string, plumbing.Hash) {
	t.Helper()
	bare := filepath.Join(t.TempDir(), "acme", "widgets.git")
	work := osfs.New(t.TempDir())
	repo, err := git.InitWithOptions(filesystem.NewStorage(osfs.New(bare), cache.NewObjectLRUDefault()), work,
		git.InitOptions{DefaultBranch: plumbing.NewBranchReferenceName("trunk")})
	if err != nil {
		t.Fatal(err)
	}
	f, _ := work.Create("README.md")
	_, _ = f.Write([]byte("hello\n"))
	_ = f.Close()
	wt, _ := repo.Worktree()
	if _, err := wt.Add("README.md"); err != nil {
		t.Fatal(err)
	}
	head, err := wt.Commit("feat: first", &git.CommitOptions{
		Author: &object.Signature{Name: "test", Email: "test@example.com", When: time.Now()},
	})
	if err != nil {
		t.Fatal(err)
	}
	return "file://" + bare, head
}

// fakeGitHub answers the start reads as login, with status for /user first while failing is
// positive (it counts down per call).
func fakeGitHub(t *testing.T, login string, failing *atomic.Int32, status int) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+githubToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/user" && failing.Add(-1) >= 0 {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"message":"try later"}`)
			return
		}
		switch r.URL.Path {
		case "/user":
			_, _ = io.WriteString(w, `{"login":"`+login+`","id":7}`)
		case "/repos/acme/widgets":
			_, _ = io.WriteString(w, `{"default_branch":"trunk","permissions":{"push":true}}`)
		case "/meta":
			_, _ = io.WriteString(w, `{"ssh_keys":["ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl"]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/"
}

// fakeRunner answers GET /v1/runs with runs, and /readyz for the sdk's readiness poll.
func fakeRunner(t *testing.T, runs string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/runs" {
			_, _ = io.WriteString(w, `{"runs":`+runs+`}`)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

type startResult struct {
	handler http.Handler
	logs    *syncBuffer
	stopped chan error
}

// startControl builds control with the start sequence running against the fakes.
func startControl(t *testing.T, env map[string]string) startResult {
	t.Helper()
	logs := &syncBuffer{}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	stopped := make(chan error, 1)
	fail := func(cause error) { stopped <- cause }
	h, err := sdk.Build(ctx, config.Module, setup(fail),
		sdk.WithEnv(env), sdk.WithLogger(slog.New(slog.NewJSONHandler(logs, nil))))
	if err != nil {
		t.Fatalf("start refused: %v\n%s", err, logs)
	}
	return startResult{h, logs, stopped}
}

func readyz(h http.Handler) int {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	return rec.Code
}

func waitReady(t *testing.T, r startResult) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for readyz(r.handler) != http.StatusOK {
		select {
		case cause := <-r.stopped:
			t.Fatalf("control stopped: %v\n%s", cause, r.logs)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("not ready in time\n%s", r.logs)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func testEnv(t *testing.T, api, runner, repoURL string) map[string]string {
	t.Helper()
	env := validEnv(t)
	env["ADP_GITHUB_API_URL"] = api
	env["ADP_RUNNER_URL"] = runner
	env["ADP_REPO_URL"] = repoURL
	if err := os.MkdirAll(filepath.Join(env["ADP_WORKSPACE_DIR"], ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	return env
}

// AC-3, AC-4: with nothing on the volumes, control checks everything, clones the default branch
// and turns ready; a GitHub outage first only delays it.
func TestStartClonesAndTurnsReady(t *testing.T) {
	url, head := bareOrigin(t)
	var failing atomic.Int32
	failing.Store(1)
	env := testEnv(t, fakeGitHub(t, "ADP-Bot", &failing, http.StatusServiceUnavailable), fakeRunner(t, "[]"), url)
	r := startControl(t, env)
	waitReady(t, r)
	repo, err := git.PlainOpen(env["ADP_WORKSPACE_DIR"])
	if err != nil {
		t.Fatal(err)
	}
	got, err := repo.Head()
	if err != nil || got.Hash() != head || got.Name().Short() != "trunk" {
		t.Errorf("head %v (%v), want trunk at %s", got, err, head)
	}
	if !strings.Contains(r.logs.String(), `"status":503`) {
		t.Error("the outage was not logged")
	}
	for _, secret := range []string{githubToken, runnerToken, "PRIVATE KEY"} {
		if strings.Contains(r.logs.String(), secret) {
			t.Errorf("a secret reached a log line")
		}
	}
}

// AC-3, R-5: a run listed by runner leaves the workspace untouched.
func TestStartLeavesWorkspaceUnderLiveRun(t *testing.T) {
	url, _ := bareOrigin(t)
	var failing atomic.Int32
	env := testEnv(t, fakeGitHub(t, "adp-bot", &failing, 0), fakeRunner(t, `[{"run_id":"r1","state":"exited"}]`), url)
	keep := filepath.Join(env["ADP_WORKSPACE_DIR"], "agent-file.txt")
	if err := os.WriteFile(keep, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	waitReady(t, startControl(t, env))
	if _, err := os.Stat(keep); err != nil {
		t.Error("the workspace was emptied under a listed run")
	}
	if _, err := git.PlainOpen(env["ADP_WORKSPACE_DIR"]); !errors.Is(err, git.ErrRepositoryNotExists) {
		t.Errorf("the workspace was cloned under a listed run: %v", err)
	}
}

// AC-3: a token of another account, or a 401, stops control and names the check.
func TestStartStopsOnBadValue(t *testing.T) {
	cases := map[string]struct {
		login   string
		failing int32
		status  int
	}{
		"other login": {"someone-else", 0, 0},
		"401":         {"adp-bot", 1, http.StatusUnauthorized},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			url, _ := bareOrigin(t)
			var failing atomic.Int32
			failing.Store(tc.failing)
			env := testEnv(t, fakeGitHub(t, tc.login, &failing, tc.status), fakeRunner(t, "[]"), url)
			r := startControl(t, env)
			select {
			case cause := <-r.stopped:
				if !errors.Is(cause, errStopped) {
					t.Errorf("stopped with %v", cause)
				}
			case <-time.After(10 * time.Second):
				t.Fatalf("control did not stop\n%s", r.logs)
			}
			if readyz(r.handler) == http.StatusOK {
				t.Error("ready after a bad value")
			}
			if !strings.Contains(r.logs.String(), `"check":"token login"`) {
				t.Errorf("no problem line naming the check:\n%s", r.logs)
			}
		})
	}
}
