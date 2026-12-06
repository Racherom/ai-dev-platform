package workspace

import (
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"encoding/pem"
	"errors"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-billy/v5/osfs"
	git "github.com/go-git/go-git/v5"
	gitconfig "github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/cache"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/storage/filesystem"
	"golang.org/x/crypto/ssh"

	"github.com/racherom/ai-dev-platform/services/control/internal/runloop"
)

func discard() *slog.Logger { return slog.New(slog.DiscardHandler) }

func pemKey(t *testing.T, key any, passphrase string) []byte {
	t.Helper()
	var block *pem.Block
	var err error
	if passphrase == "" {
		block, err = ssh.MarshalPrivateKey(key, "")
	} else {
		block, err = ssh.MarshalPrivateKeyWithPassphrase(key, "", []byte(passphrase))
	}
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(block)
}

func TestParseKey(t *testing.T) {
	_, ed, _ := ed25519.GenerateKey(rand.Reader)
	rsaKey, _ := rsa.GenerateKey(rand.Reader, 2048)
	ec, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	cases := map[string]struct {
		pem     []byte
		wantErr string
	}{
		"ed25519":         {pemKey(t, ed, ""), ""},
		"rsa":             {pemKey(t, rsaKey, ""), ""},
		"ecdsa":           {pemKey(t, ec, ""), "want ed25519 or RSA"},
		"with passphrase": {pemKey(t, ed, "secret"), "passphrase"},
		"garbage":         {[]byte("not a key"), "not a private key"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := ParseKey(tc.pem)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if !errors.Is(err, ErrSSHKey) || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("got %v, want ErrSSHKey with %q", err, tc.wantErr)
			}
		})
	}
}

func authorizedLine(t *testing.T, pub ssh.PublicKey) string {
	t.Helper()
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pub)))
}

func TestHostKeyAlgorithms(t *testing.T) {
	_, ed, _ := ed25519.GenerateKey(rand.Reader)
	rsaKey, _ := rsa.GenerateKey(rand.Reader, 2048)
	edSigner, _ := ssh.NewSignerFromKey(ed)
	rsaSigner, _ := ssh.NewSignerFromKey(rsaKey)
	keys, err := HostKeys([]string{
		authorizedLine(t, edSigner.PublicKey()), authorizedLine(t, rsaSigner.PublicKey()), authorizedLine(t, edSigner.PublicKey()),
	})
	if err != nil {
		t.Fatal(err)
	}
	got := hostKeyAlgorithms(keys)
	want := []string{ssh.KeyAlgoED25519, ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if _, err := HostKeys([]string{"garbage"}); err == nil {
		t.Error("a garbage key line was accepted")
	}
	if _, err := HostKeys(nil); err == nil {
		t.Error("no keys was accepted")
	}
}

// origin makes a bare repo with one commit on main at <dir>/acme/widgets.git and returns its file
// URL and head. The commit is made through a worktree elsewhere, straight into the bare storage.
func origin(t *testing.T) (string, plumbing.Hash) {
	t.Helper()
	bare := filepath.Join(t.TempDir(), "acme", "widgets.git")
	work := osfs.New(t.TempDir())
	storer := filesystem.NewStorage(osfs.New(bare), cache.NewObjectLRUDefault())
	repo, err := git.InitWithOptions(storer, work, git.InitOptions{DefaultBranch: plumbing.Main})
	if err != nil {
		t.Fatal(err)
	}
	f, err := work.Create("README.md")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.Write([]byte("hello\n"))
	_ = f.Close()
	wt, _ := repo.Worktree()
	if _, err := wt.Add("README.md"); err != nil {
		t.Fatal(err)
	}
	sig := &object.Signature{Name: "test", Email: "test@example.com", When: time.Now()}
	head, err := wt.Commit("feat: first", &git.CommitOptions{Author: sig})
	if err != nil {
		t.Fatal(err)
	}
	return "file://" + bare, head
}

// newWorkspace returns a workspace in a fresh folder whose .git subfolder exists, as the volumes
// make it.
func newWorkspace(t *testing.T, url string) (*Workspace, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "workspace")
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	return New(dir, url, nil, discard()), dir
}

func headOf(t *testing.T, dir string) plumbing.Hash {
	t.Helper()
	repo, err := git.PlainOpen(dir)
	if err != nil {
		t.Fatal(err)
	}
	head, err := repo.Head()
	if err != nil {
		t.Fatal(err)
	}
	return head.Hash()
}

// AC-3, AC-4: ls-remote passes and a fresh workspace is cloned in full at the default branch; a
// second Ensure only opens it.
func TestCloneAndReopen(t *testing.T) {
	url, want := origin(t)
	w, dir := newWorkspace(t, url)
	ctx := context.Background()
	if err := w.Check(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if err := w.Ensure(ctx, "main", nil); err != nil {
		t.Fatal(err)
	}
	if got := headOf(t, dir); got != want {
		t.Errorf("head %s, want %s", got, want)
	}
	if _, err := os.Stat(filepath.Join(dir, "README.md")); err != nil {
		t.Errorf("the tree was not checked out: %v", err)
	}
	marker := filepath.Join(dir, "kept.txt")
	if err := os.WriteFile(marker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := w.Ensure(ctx, "main", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Error("an openable workspace was emptied")
	}
}

// AC-4: a workspace with another origin, or one that cannot be opened, is emptied and cloned again,
// dotfiles and symlinks included, while the two mount folders stay.
func TestEnsureClonesAgain(t *testing.T) {
	url, want := origin(t)
	cases := map[string]func(t *testing.T, dir string){
		"other origin": func(t *testing.T, dir string) {
			repo, err := git.PlainOpen(dir)
			if err != nil {
				t.Fatal(err)
			}
			if err := repo.DeleteRemote("origin"); err != nil {
				t.Fatal(err)
			}
			if _, err := repo.CreateRemote(&gitconfig.RemoteConfig{Name: "origin", URLs: []string{"file:///elsewhere/a/b.git"}}); err != nil {
				t.Fatal(err)
			}
		},
		"broken git folder": func(t *testing.T, dir string) {
			if err := os.RemoveAll(filepath.Join(dir, ".git", "HEAD")); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, breakIt := range cases {
		t.Run(name, func(t *testing.T) {
			w, dir := newWorkspace(t, url)
			ctx := context.Background()
			if err := w.Ensure(ctx, "main", nil); err != nil {
				t.Fatal(err)
			}
			breakIt(t, dir)
			leftover := filepath.Join(dir, ".leftover")
			if err := os.WriteFile(leftover, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			outside := filepath.Join(t.TempDir(), "outside")
			if err := os.WriteFile(outside, []byte("keep"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Dir(outside), filepath.Join(dir, "link")); err != nil {
				t.Fatal(err)
			}
			if err := w.Ensure(ctx, "main", nil); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Lstat(leftover); !errors.Is(err, os.ErrNotExist) {
				t.Error("a leftover file survived the new clone")
			}
			if _, err := os.Stat(outside); err != nil {
				t.Error("emptying followed a symlink out of the workspace")
			}
			if got := headOf(t, dir); got != want {
				t.Errorf("head %s, want %s", got, want)
			}
			repo, _ := git.PlainOpen(dir)
			if o, err := repo.Remote("origin"); err != nil || o.Config().URLs[0] != url {
				t.Errorf("origin not reset: %v", err)
			}
		})
	}
}

// sshServer accepts SSH connections with hostKey and refuses every client key.
func sshServer(t *testing.T, hostKey ssh.Signer) string {
	t.Helper()
	cfg := &ssh.ServerConfig{
		PublicKeyCallback: func(ssh.ConnMetadata, ssh.PublicKey) (*ssh.Permissions, error) {
			return nil, errors.New("key not allowed")
		},
	}
	cfg.AddHostKey(hostKey)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				_, _, _, _ = ssh.NewServerConn(conn, cfg)
			}()
		}
	}()
	return ln.Addr().String()
}

// AC-3: over SSH a foreign host key is a mismatch, a refused key is a bad value, and a closed port
// is an outage to retry.
func TestCheckSortsSSHFailures(t *testing.T) {
	_, hostPriv, _ := ed25519.GenerateKey(rand.Reader)
	hostKey, _ := ssh.NewSignerFromKey(hostPriv)
	_, otherPriv, _ := ed25519.GenerateKey(rand.Reader)
	otherKey, _ := ssh.NewSignerFromKey(otherPriv)
	_, clientPriv, _ := ed25519.GenerateKey(rand.Reader)
	client, _ := ssh.NewSignerFromKey(clientPriv)
	addr := sshServer(t, hostKey)
	closed, _ := net.Listen("tcp", "127.0.0.1:0")
	closedAddr := closed.Addr().String()
	_ = closed.Close()

	cases := map[string]struct {
		addr          string
		trust         ssh.Signer
		wantMismatch  bool
		wantBadValue  bool
		wantRetryable bool
	}{
		"foreign host key": {addr, otherKey, true, false, false},
		"key refused":      {addr, hostKey, false, true, false},
		"port closed":      {closedAddr, hostKey, false, false, true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			w := New(t.TempDir(), "ssh://git@"+tc.addr+"/acme/widgets.git", client, discard())
			err := w.Check(context.Background(), []string{authorizedLine(t, tc.trust.PublicKey())})
			if err == nil {
				t.Fatal("no error")
			}
			if errors.Is(err, runloop.ErrHostKeyMismatch) != tc.wantMismatch {
				t.Errorf("mismatch: got %v, want %v", err, tc.wantMismatch)
			}
			if errors.Is(err, runloop.ErrBadValue) != tc.wantBadValue {
				t.Errorf("bad value: got %v, want %v", err, tc.wantBadValue)
			}
			retryable := !errors.Is(err, runloop.ErrHostKeyMismatch) && !errors.Is(err, runloop.ErrBadValue)
			if retryable != tc.wantRetryable {
				t.Errorf("retryable: got %v, want %v", retryable, tc.wantRetryable)
			}
		})
	}
}
