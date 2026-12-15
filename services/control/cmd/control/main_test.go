package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/racherom/modular-platform/sdk"
	"golang.org/x/crypto/ssh"

	"github.com/racherom/ai-dev-platform/services/control/internal/config"
)

// The secret values in these tests: control's binding token for runner and the API token. None is
// real. The SSH key is a fresh ed25519 key per test (newKey).
const (
	runnerToken = "control-token-for-runner-0123456789abcdef"
	githubToken = "github_pat_not-a-real-token-0123456789"
)

// newKey returns a fresh unencrypted ed25519 private key in OpenSSH form, or with a passphrase.
func newKey(t *testing.T, passphrase string) string {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	var block *pem.Block
	if passphrase == "" {
		block, err = ssh.MarshalPrivateKey(priv, "")
	} else {
		block, err = ssh.MarshalPrivateKeyWithPassphrase(priv, "", []byte(passphrase))
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(block))
}

func writeFile(t *testing.T, path, content string) string {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o400); err != nil {
		t.Fatal(err)
	}
	return path
}

// validEnv is a complete config; runner is never reached, since its client connects lazily.
func validEnv(t *testing.T) map[string]string {
	t.Helper()
	dir := t.TempDir()
	return map[string]string{
		"MP_INSTANCE":           "control",
		"ADP_REPO_URL":          "git@github.com:racherom/ai-dev-platform.git",
		"ADP_PLATFORM_LOGIN":    "adp-bot",
		"ADP_GITHUB_TOKEN_FILE": writeFile(t, filepath.Join(dir, "github_token"), githubToken+"\n"),
		"ADP_SSH_KEY_FILE":      writeFile(t, filepath.Join(dir, "ssh_key"), newKey(t, "")),
		"ADP_RUNNER_URL":        "http://127.0.0.1:1",
		"ADP_RUNNER_TOKEN_FILE": writeFile(t, filepath.Join(dir, "runner_token"), runnerToken+"\n"),
		"ADP_WORKSPACE_DIR":     filepath.Join(dir, "workspace"),
		"ADP_POLL_INTERVAL":     "30s",
		"ADP_GITHUB_API_URL":    "https://api.github.com/",
	}
}

// emptyFile returns the path of an empty file, as a secret file setup.sh has not filled.
func emptyFile(t *testing.T) string {
	t.Helper()
	return writeFile(t, filepath.Join(t.TempDir(), "empty"), "")
}

// syncBuffer is a bytes.Buffer safe for concurrent use. sdk.Build starts a readiness poll per
// required binding, and that goroutine logs a warning while the test reads the logs.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func build(t *testing.T, env map[string]string) (http.Handler, string, error) {
	t.Helper()
	var logs syncBuffer
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	h, err := sdk.Build(ctx, config.Module, setup(nil),
		sdk.WithEnv(env), sdk.WithLogger(slog.New(slog.NewJSONHandler(&logs, nil))))
	return h, logs.String(), err
}

// AC-3, AC-5: a good config boots, serves health, stays unready until runner answered, has no
// other route, and logs no secret.
func TestBoots(t *testing.T) {
	h, logs, err := build(t, validEnv(t))
	if err != nil {
		t.Fatalf("start refused: %v\n%s", err, logs)
	}
	cases := []struct {
		method, path string
		want         int
	}{
		{http.MethodGet, "/healthz", http.StatusOK},
		{http.MethodGet, "/readyz", http.StatusServiceUnavailable}, // runner has not answered
		{http.MethodPost, "/webhooks/github", http.StatusNotFound}, // no webhooks (spec 0003, R-7)
		{http.MethodGet, "/other", http.StatusNotFound},
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(c.method, c.path, nil))
		if rec.Code != c.want {
			t.Errorf("%s %s: got %d, want %d", c.method, c.path, rec.Code, c.want)
		}
	}
	for _, secret := range []string{runnerToken, githubToken, "PRIVATE KEY"} {
		if strings.Contains(logs, secret) {
			t.Errorf("a secret reached a log line: %s", logs)
		}
	}
}

// AC-3: a missing or invalid value stops the start with one problem line naming it.
func TestRefusesBadConfig(t *testing.T) {
	cases := map[string]struct {
		change func(t *testing.T, e map[string]string)
		line   string
	}{
		"missing repo url": {
			func(_ *testing.T, e map[string]string) { delete(e, "ADP_REPO_URL") },
			"config: repo-url (ADP_REPO_URL): missing",
		},
		"https repo url": {
			func(_ *testing.T, e map[string]string) {
				e["ADP_REPO_URL"] = "https://github.com/racherom/ai-dev-platform.git"
			},
			"config: repo-url (ADP_REPO_URL): no_match",
		},
		"repo url without .git": {
			func(_ *testing.T, e map[string]string) { e["ADP_REPO_URL"] = "git@github.com:racherom/ai-dev-platform" },
			"config: repo-url (ADP_REPO_URL): no_match",
		},
		"missing login": {
			func(_ *testing.T, e map[string]string) { delete(e, "ADP_PLATFORM_LOGIN") },
			"config: platform-login (ADP_PLATFORM_LOGIN): missing",
		},
		"login with a trailing hyphen": {
			func(_ *testing.T, e map[string]string) { e["ADP_PLATFORM_LOGIN"] = "adp-" },
			"config: platform-login (ADP_PLATFORM_LOGIN): no_match",
		},
		"missing token": {
			func(_ *testing.T, e map[string]string) { delete(e, "ADP_GITHUB_TOKEN_FILE") },
			"config: github-token (ADP_GITHUB_TOKEN): missing",
		},
		"empty token file": {
			func(t *testing.T, e map[string]string) { e["ADP_GITHUB_TOKEN_FILE"] = emptyFile(t) },
			"github-token (ADP_GITHUB_TOKEN",
		},
		"ssh key with a passphrase": {
			func(t *testing.T, e map[string]string) {
				e["ADP_SSH_KEY_FILE"] = writeFile(t, filepath.Join(t.TempDir(), "k"), newKey(t, "secret"))
			},
			"config: ssh-key (ADP_SSH_KEY): ssh key: the key has a passphrase",
		},
		"ssh key that is no key": {
			func(t *testing.T, e map[string]string) {
				e["ADP_SSH_KEY_FILE"] = writeFile(t, filepath.Join(t.TempDir(), "k"), "not a key\n")
			},
			"config: ssh-key (ADP_SSH_KEY): ssh key: not a private key",
		},
		"repo host other than github.com": {
			func(_ *testing.T, e map[string]string) {
				e["ADP_REPO_URL"] = "git@gitlab.com:racherom/ai-dev-platform.git"
			},
			"config: repo-url (ADP_REPO_URL): repo url: host",
		},
		"file repo url with the real api": {
			func(_ *testing.T, e map[string]string) { e["ADP_REPO_URL"] = "file:///srv/acme/widgets.git" },
			"config: repo-url (ADP_REPO_URL): repo url: a file:// URL needs",
		},
		"missing ssh key": {
			func(_ *testing.T, e map[string]string) { delete(e, "ADP_SSH_KEY_FILE") },
			"config: ssh-key (ADP_SSH_KEY): missing",
		},
		"poll interval below 10s": {
			func(_ *testing.T, e map[string]string) { e["ADP_POLL_INTERVAL"] = "5s" },
			"config: poll-interval (ADP_POLL_INTERVAL): out_of_range",
		},
		"relative workspace": {
			func(_ *testing.T, e map[string]string) { e["ADP_WORKSPACE_DIR"] = "workspace" },
			"config: workspace-dir (ADP_WORKSPACE_DIR): no_match",
		},
		"missing runner url": {
			func(_ *testing.T, e map[string]string) { delete(e, "ADP_RUNNER_URL") },
			"config: uses.runner.url (ADP_RUNNER_URL): missing",
		},
		"empty runner token": {
			func(t *testing.T, e map[string]string) { e["ADP_RUNNER_TOKEN_FILE"] = emptyFile(t) },
			"uses.runner.token_file (ADP_RUNNER_TOKEN_FILE): missing",
		},
	}
	// refused by control's setup, after the sdk loaded the config
	inSetup := map[string]bool{
		"ssh key with a passphrase": true, "ssh key that is no key": true,
		"repo host other than github.com": true, "file repo url with the real api": true,
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			env := validEnv(t)
			tc.change(t, env)
			_, logs, err := build(t, env)
			if !errors.Is(err, sdk.ErrStart) {
				t.Fatalf("got %v, want a refused start", err)
			}
			if !strings.Contains(logs, tc.line) {
				t.Errorf("no problem line %q in:\n%s", tc.line, logs)
			}
			if !inSetup[name] && strings.Contains(logs, "config loaded") {
				t.Error("a refused start logged config loaded")
			}
		})
	}
}

// AC-5: a secret given as a plain environment variable is refused; only its _FILE form counts.
func TestRefusesSecretInEnv(t *testing.T) {
	for _, name := range []string{"ADP_GITHUB_TOKEN", "ADP_SSH_KEY"} {
		t.Run(name, func(t *testing.T) {
			env := validEnv(t)
			delete(env, name+"_FILE")
			env[name] = "plain-value-in-env"
			_, logs, err := build(t, env)
			if !errors.Is(err, sdk.ErrStart) {
				t.Fatalf("got %v, want a refused start", err)
			}
			if strings.Contains(logs, "plain-value-in-env") {
				t.Errorf("the value reached a log line: %s", logs)
			}
		})
	}
}
