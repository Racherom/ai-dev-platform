// Package workspace is the one checkout of the repo that control alone writes (spec 0003, R-4).
// It runs git only through go-git, which runs no hook, filter, fsmonitor or credential helper and
// here reads no ssh_config. The tree lives in the workspace folder and the git folder in its .git
// subfolder, a separate volume; both are opened through a filesystem bound to its folder.
package workspace

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/go-git/go-billy/v5"
	"github.com/go-git/go-billy/v5/osfs"
	git "github.com/go-git/go-git/v5"
	gitconfig "github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/cache"
	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/go-git/go-git/v5/plumbing/transport/client"
	"github.com/go-git/go-git/v5/plumbing/transport/server"
	gitssh "github.com/go-git/go-git/v5/plumbing/transport/ssh"
	"github.com/go-git/go-git/v5/storage/filesystem"
	"github.com/go-git/go-git/v5/storage/memory"
	"golang.org/x/crypto/ssh"
)

// The go-git timeouts of R-4.
const (
	cloneTimeout = 10 * time.Minute
	callTimeout  = 2 * time.Minute
)

// go-git's refusals, named here so classify can match them.
var (
	errRepoNotFound = transport.ErrRepositoryNotFound
	errAuthRequired = transport.ErrAuthenticationRequired
	errAuthFailed   = transport.ErrAuthorizationFailed
)

var lockDown sync.Once

// lockDownGit makes go-git ignore every ssh_config file, and serves file:// URLs (tests only) with
// go-git's own in process server instead of running git-upload-pack, so control never runs a
// program for git.
func lockDownGit() {
	lockDown.Do(func() {
		gitssh.DefaultSSHConfig = nil
		client.InstallProtocol("file", server.NewClient(server.DefaultLoader))
	})
}

// Workspace is the checkout at Dir. One run at a time uses it (R-5); it is not safe for
// concurrent use.
type Workspace struct {
	dir    string
	url    string // ADP_REPO_URL, the origin control clones and pushes with
	signer ssh.Signer
	log    *slog.Logger
}

// New returns the workspace at dir (an absolute folder whose .git subfolder holds the git
// folder) for the repo at url, using signer for SSH.
func New(dir, url string, signer ssh.Signer, log *slog.Logger) *Workspace {
	lockDownGit()
	return &Workspace{dir: dir, url: url, signer: signer, log: log}
}

// Check lists the remote's refs (ls-remote), trusting only hostKeys. It proves the SSH key may
// read the repo.
func (w *Workspace) Check(ctx context.Context, hostKeys []string) error {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	auth, err := w.auth(hostKeys)
	if err != nil {
		return err
	}
	remote := git.NewRemote(memory.NewStorage(), &gitconfig.RemoteConfig{Name: "origin", URLs: []string{w.url}})
	refs, err := remote.ListContext(ctx, &git.ListOptions{Auth: authMethod(auth)})
	if err != nil {
		return fmt.Errorf("ls-remote: %w", auth.classify(err))
	}
	w.log.InfoContext(ctx, "ls-remote passed", slog.Int("refs", len(refs)))
	return nil
}

// Ensure opens the checkout. When it cannot be opened, or its origin is not ADP_REPO_URL, it
// empties the tree and the git folder and clones the repo in full at branch. The caller makes
// sure no run is live (R-5).
func (w *Workspace) Ensure(ctx context.Context, branch string, hostKeys []string) error {
	repo, err := w.open()
	if err == nil {
		origin, oerr := repo.Remote("origin")
		if oerr == nil && len(origin.Config().URLs) > 0 && origin.Config().URLs[0] == w.url {
			w.log.InfoContext(ctx, "workspace opened", slog.String("dir", w.dir))
			return nil
		}
		w.log.WarnContext(ctx, "workspace origin differs from ADP_REPO_URL; cloning again")
	} else {
		w.log.InfoContext(ctx, "workspace cannot be opened; cloning", slog.String("reason", err.Error()))
	}
	if err := w.empty(); err != nil {
		return err
	}
	return w.clone(ctx, branch, hostKeys)
}

func (w *Workspace) open() (*git.Repository, error) {
	storer, tree := w.filesystems()
	repo, err := git.Open(storer, tree)
	if err != nil {
		return nil, fmt.Errorf("open: %w", err)
	}
	return repo, nil
}

func (w *Workspace) clone(ctx context.Context, branch string, hostKeys []string) error {
	ctx, cancel := context.WithTimeout(ctx, cloneTimeout)
	defer cancel()
	auth, err := w.auth(hostKeys)
	if err != nil {
		return err
	}
	storer, tree := w.filesystems()
	repo, err := git.CloneContext(ctx, storer, tree, &git.CloneOptions{
		URL:           w.url,
		Auth:          authMethod(auth),
		RemoteName:    "origin",
		ReferenceName: plumbing.NewBranchReferenceName(branch),
	})
	if err != nil {
		return fmt.Errorf("clone: %w", auth.classify(err))
	}
	head, err := repo.Head()
	if err != nil {
		return fmt.Errorf("clone head: %w", err)
	}
	w.log.InfoContext(ctx, "workspace cloned", slog.String("branch", branch), slog.String("commit", head.Hash().String()))
	return nil
}

// filesystems returns the git folder storage and the tree, each bound to its folder, so no path
// in the repo can reach outside it.
func (w *Workspace) filesystems() (*filesystem.Storage, billy.Filesystem) {
	gitdir := osfs.New(filepath.Join(w.dir, git.GitDirName), osfs.WithBoundOS())
	return filesystem.NewStorage(gitdir, cache.NewObjectLRUDefault()), osfs.New(w.dir, osfs.WithBoundOS())
}

// empty removes everything in the tree and in the git folder, but not the two folders themselves:
// each is a volume mount point. os.RemoveAll never follows a symlink.
func (w *Workspace) empty() error {
	gitdir := filepath.Join(w.dir, git.GitDirName)
	for _, dir := range []string{w.dir, gitdir} {
		entries, err := os.ReadDir(dir)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("empty workspace: %w", err)
		}
		for _, e := range entries {
			p := filepath.Join(dir, e.Name())
			if p == gitdir {
				continue
			}
			if err := os.RemoveAll(p); err != nil {
				return fmt.Errorf("empty workspace: %w", err)
			}
		}
	}
	w.log.Info("workspace emptied", slog.String("dir", w.dir))
	return nil
}

// auth returns the SSH auth for one call, or nil for a file:// URL (tests).
func (w *Workspace) auth(hostKeys []string) (*keyAuth, error) {
	ep, err := transport.NewEndpoint(w.url)
	if err != nil {
		return nil, fmt.Errorf("repo url: %w", err)
	}
	if ep.Protocol != "ssh" {
		return nil, nil
	}
	keys, err := HostKeys(hostKeys)
	if err != nil {
		return nil, err
	}
	return newKeyAuth(w.signer, keys), nil
}

// authMethod turns a nil *keyAuth into a nil interface, as go-git expects for no auth.
func authMethod(a *keyAuth) transport.AuthMethod {
	if a == nil {
		return nil
	}
	return a
}
