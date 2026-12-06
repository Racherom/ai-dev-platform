// Package branchrules tests scripts/branch-rules.sh, the check behind the Branch rules CI job. The
// package holds only tests: the script is shell, and running it here keeps it in `task test`.
package branchrules

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const script = "../../scripts/branch-rules.sh"

// run starts the script with args, as CI does (no shell between the values and the script), and
// returns its exit code and combined output.
func run(t *testing.T, args ...string) (int, string) {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), "sh", append([]string{script}, args...)...).CombinedOutput()
	if err == nil {
		return 0, string(out)
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		t.Fatalf("cannot run %s: %v", script, err)
	}
	return exit.ExitCode(), string(out)
}

func TestBranchRules(t *testing.T) {
	t.Parallel()

	const (
		pass = 0
		fail = 1
	)
	tests := []struct {
		name  string
		base  string
		head  string
		title string
		want  int
	}{
		// into main
		{"main takes dev", "main", "dev", "Release 1.2.0", pass},
		{"main takes the release please branch", "main", "release-please--branches--main", "chore(main): release 1.2.0", pass},
		{"main takes a hotfix with a conventional title", "main", "hotfix/db-lock", "fix(db): release the lock", pass},
		{"main rejects a hotfix with a plain title", "main", "hotfix/db-lock", "release the lock", fail},
		{"main rejects a hotfix with an empty title", "main", "hotfix/db-lock", "", fail},
		{"main rejects a feature branch", "main", "feat/board", "feat: add the board", fail},
		{"main rejects a branch that only starts like dev", "main", "dev-2", "feat: x", fail},
		{"main rejects a branch that only starts like hotfix", "main", "hotfix", "fix: x", fail},

		// into dev: conventional commit titles
		{"dev takes a plain type", "dev", "feat/x", "feat: add a board", pass},
		{"dev takes a scope", "dev", "feat/x", "feat(web): show a failed check", pass},
		{"dev takes a scope with dots, slashes and dashes", "dev", "feat/x", "fix(a.b/c-d1): x", pass},
		{"dev takes a breaking mark", "dev", "feat/x", "feat!: drop the v1 api", pass},
		{"dev takes a scope and a breaking mark", "dev", "feat/x", "refactor(api)!: rename a field", pass},
		{"dev takes the perf type", "dev", "feat/x", "perf: faster", pass},
		{"dev rejects an unknown type", "dev", "feat/x", "wip: half done", fail},
		{"dev rejects an uppercase type", "dev", "feat/x", "Feat: add a board", fail},
		{"dev rejects a missing space after the colon", "dev", "feat/x", "feat:add a board", fail},
		{"dev rejects an empty description", "dev", "feat/x", "feat: ", fail},
		{"dev rejects an empty scope", "dev", "feat/x", "feat(): x", fail},
		{"dev rejects an uppercase scope", "dev", "feat/x", "feat(Web): x", fail},
		{"dev rejects an empty title", "dev", "feat/x", "", fail},
		{"dev rejects a title with no type", "dev", "feat/x", "add a board", fail},
		{"dev rejects a type that is not at the start", "dev", "feat/x", "please feat: x", fail},

		// into dev: GitHub's revert form
		{"dev takes a GitHub revert title", "dev", "revert-12-x", `Revert "feat: add a board"`, pass},
		{"dev rejects an empty revert", "dev", "revert-12-x", `Revert ""`, fail},
		{"dev rejects a revert without the closing quote", "dev", "revert-12-x", `Revert "feat: x`, fail},
		{"dev rejects a lowercase revert", "dev", "revert-12-x", `revert "feat: x"`, fail},

		// a title is one line: a good line must not hide a bad one
		{"dev rejects a bad first line over a good second line", "dev", "feat/x", "oops\nfeat: x", fail},
		{"dev rejects a good first line over a bad second line", "dev", "feat/x", "feat: x\noops", fail},
		{"dev rejects a trailing newline", "dev", "feat/x", "feat: x\n", fail},
		{"main rejects a hotfix with a two line title", "main", "hotfix/x", "fix: x\nsecond", fail},

		// other bases are not checked
		{"another base takes any title", "release/1", "feat/x", "whatever", pass},
		{"another base takes any head", "feat/x", "feat/y", "", pass},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			code, out := run(t, tt.base, tt.head, tt.title)
			if code != tt.want {
				t.Fatalf("exit %d, want %d; output: %q", code, tt.want, out)
			}
		})
	}
}

func TestBranchRulesMessages(t *testing.T) {
	t.Parallel()

	t.Run("a pass says which branches it checked", func(t *testing.T) {
		t.Parallel()
		code, out := run(t, "dev", "feat/x", "feat: x")
		if code != 0 || !strings.Contains(out, "branch rules pass: feat/x into dev") {
			t.Errorf("exit %d, output %q", code, out)
		}
	})
	t.Run("a failure is one GitHub error line that names the branch or the fix", func(t *testing.T) {
		t.Parallel()
		code, out := run(t, "main", "feat/x", "feat: x")
		if code != 1 || !strings.HasPrefix(out, "::error::") || !strings.Contains(out, "'feat/x'") {
			t.Errorf("exit %d, output %q", code, out)
		}
		if n := strings.Count(strings.TrimRight(out, "\n"), "\n"); n != 0 {
			t.Errorf("want one line, got %d extra: %q", n, out)
		}
	})
	t.Run("a bad dev title points at the conventional commit form", func(t *testing.T) {
		t.Parallel()
		code, out := run(t, "dev", "feat/x", "nope")
		if code != 1 || !strings.Contains(out, "conventional commit") {
			t.Errorf("exit %d, output %q", code, out)
		}
	})
}

func TestBranchRulesUsage(t *testing.T) {
	t.Parallel()

	for _, args := range [][]string{nil, {"dev"}, {"dev", "feat/x"}, {"dev", "feat/x", "feat: x", "extra"}} {
		code, out := run(t, args...)
		if code != 2 || !strings.Contains(out, "usage:") {
			t.Errorf("args %q: exit %d, output %q; want exit 2 with a usage line", args, code, out)
		}
	}
}

// TestBranchRulesTreatsInputAsText checks that a hostile head branch or title is only compared,
// never run: the values come from a pull request anyone can open.
func TestBranchRulesTreatsInputAsText(t *testing.T) {
	t.Parallel()

	marker := filepath.Join(t.TempDir(), "ran")
	hostile := "$(touch " + marker + ");`touch " + marker + "`;touch " + marker
	run(t, "main", hostile, hostile)
	run(t, "dev", hostile, hostile)
	run(t, "main", "hotfix/"+hostile, hostile)
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the script ran a command taken from its input")
	}
}
