// Package forge is control's thin interface to GitHub (spec 0003): the repo URL, the REST client
// with its rate limit rule and ETag cache, and the reads the loop needs. GitLab can follow behind
// the same ports later.
package forge

import (
	"errors"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strings"
)

// githubHost is the only SSH host allowed while the API is GitHub's own.
const githubHost = "github.com"

var (
	scpURL    = regexp.MustCompile(`^git@([a-z0-9.-]+):([A-Za-z0-9-]+)/([A-Za-z0-9._-]+)\.git$`)
	nameRule  = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	ownerRule = regexp.MustCompile(`^[A-Za-z0-9-]+$`)
)

// ErrRepoURL reports an ADP_REPO_URL control cannot use.
var ErrRepoURL = errors.New("repo url")

// Repo names the one repo the platform works on.
type Repo struct {
	URL   string // ADP_REPO_URL as given; git clones and pushes with it
	Host  string // the SSH host; empty for a file:// URL
	Owner string
	Name  string
}

// ParseRepoURL reads ADP_REPO_URL. It takes git@<host>:<owner>/<name>.git and
// ssh://git@<host>[:port]/<owner>/<name>.git, with host github.com while defaultAPI is true
// (GitHub Enterprise is out of scope), and a file:// URL only when defaultAPI is false (tests,
// where owner and name are the last two path segments).
func ParseRepoURL(raw string, defaultAPI bool) (Repo, error) {
	r, err := parse(raw)
	if err != nil {
		return Repo{}, err
	}
	switch {
	case r.Host == "" && defaultAPI:
		return Repo{}, fmt.Errorf("%w: a file:// URL needs ADP_GITHUB_API_URL set to a test API", ErrRepoURL)
	case r.Host != "" && r.Host != githubHost && defaultAPI:
		return Repo{}, fmt.Errorf("%w: host %q is not %s", ErrRepoURL, r.Host, githubHost)
	}
	return r, nil
}

func parse(raw string) (Repo, error) {
	if m := scpURL.FindStringSubmatch(raw); m != nil {
		return Repo{URL: raw, Host: m[1], Owner: m[2], Name: m[3]}, nil
	}
	u, err := url.Parse(raw)
	if err != nil {
		return Repo{}, fmt.Errorf("%w: %w", ErrRepoURL, err)
	}
	switch {
	case u.Scheme == "ssh" && u.User.Username() == "git" && u.Host != "":
		owner, name, ok := ownerAndName(u.Path)
		if !ok || !strings.HasSuffix(u.Path, ".git") {
			return Repo{}, fmt.Errorf("%w: want ssh://git@<host>/<owner>/<name>.git", ErrRepoURL)
		}
		return Repo{URL: raw, Host: u.Hostname(), Owner: owner, Name: name}, nil
	case u.Scheme == "file" && u.Host == "" && path.IsAbs(u.Path):
		owner, name, ok := ownerAndName(u.Path)
		if !ok {
			return Repo{}, fmt.Errorf("%w: want file:///<dir>/<owner>/<name>[.git]", ErrRepoURL)
		}
		return Repo{URL: raw, Owner: owner, Name: name}, nil
	}
	return Repo{}, fmt.Errorf("%w: want git@github.com:<owner>/<name>.git or ssh://git@github.com/<owner>/<name>.git",
		ErrRepoURL)
}

// ownerAndName takes the last two segments of p, without a .git suffix.
func ownerAndName(p string) (owner, name string, ok bool) {
	segs := strings.Split(strings.Trim(path.Clean(p), "/"), "/")
	if len(segs) < 2 {
		return "", "", false
	}
	owner, name = segs[len(segs)-2], strings.TrimSuffix(segs[len(segs)-1], ".git")
	return owner, name, ownerRule.MatchString(owner) && nameRule.MatchString(name) && name != "." && name != ".."
}
