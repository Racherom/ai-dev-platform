// Command control is the platform account on GitHub (spec 0003). It alone holds the API token
// and the SSH key, polls GitHub for work, keeps the one checkout of the repo and does every git
// step; it uses runner to start each agent run. At start it runs one sequence (AC-3, AC-4): ask
// runner for live runs, check the token, the repo and the SSH key against GitHub, then open or
// clone the checkout; /readyz turns ready once at its end. The features from #4 on add the rest.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/racherom/modular-platform/sdk"

	"github.com/racherom/ai-dev-platform/services/control/internal/config"
	"github.com/racherom/ai-dev-platform/services/control/internal/forge"
	"github.com/racherom/ai-dev-platform/services/control/internal/runloop"
	"github.com/racherom/ai-dev-platform/services/control/internal/runnerclient"
	"github.com/racherom/ai-dev-platform/services/control/internal/workspace"
)

// defaultAPI is the GitHub API base; any other value means a test points control at a fake.
const defaultAPI = "https://api.github.com/"

// errStopped is the cause control's context ends with when a start check found a bad value.
var errStopped = errors.New("a start check found a bad value")

func main() {
	if len(os.Args) > 1 { // healthcheck and the sdk's commands
		sdk.Run(config.Module, setup(nil))
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	ctx, fail := context.WithCancelCause(ctx)
	code := sdk.Main(ctx, config.Module, setup(fail))
	if errors.Is(context.Cause(ctx), errStopped) {
		code = 1
	}
	stop()
	os.Exit(code)
}

// setup returns the sdk setup. It checks the repo URL and the SSH key, wires the start sequence,
// runs it in one goroutine, and adds its readiness. fail ends the process when a start check finds
// a bad value; nil (healthcheck) never starts the sequence.
func setup(fail context.CancelCauseFunc) sdk.Setup[config.Config, config.Uses] {
	return func(ctx context.Context, m *sdk.Module[config.Config, config.Uses]) (http.Handler, error) {
		start, err := wire(ctx, m)
		if err != nil {
			return nil, err
		}
		m.AddReady(start.Ready)
		if fail != nil {
			go func() {
				err := start.Run(ctx)
				if errors.Is(err, runloop.ErrBadValue) {
					m.Log.ErrorContext(ctx, "start check failed; control stops", slog.String("check", checkName(err)),
						slog.Any("error", err))
					fail(errStopped)
				}
			}()
		}
		// No routes: nothing calls control. Every path but the sdk's health answers 404.
		return http.NewServeMux(), nil
	}
}

// wire reads the config and builds the start sequence with its adapters.
func wire(ctx context.Context, m *sdk.Module[config.Config, config.Uses]) (*runloop.Start, error) {
	runner, err := m.Uses.Runner(ctx)
	if err != nil {
		return nil, fmt.Errorf("runner: %w", err)
	}
	api, err := m.Config.GithubApiUrl(ctx)
	if err != nil {
		return nil, fmt.Errorf("github api url: %w", err)
	}
	rawURL, err := m.Config.RepoUrl(ctx)
	if err != nil {
		return nil, fmt.Errorf("repo url: %w", err)
	}
	repo, err := forge.ParseRepoURL(rawURL, api.String() == defaultAPI)
	if err != nil {
		return nil, refuse(ctx, m.Log, "repo-url (ADP_REPO_URL)", err)
	}
	token, err := m.Config.GithubToken(ctx)
	if err != nil {
		return nil, fmt.Errorf("github token: %w", err)
	}
	key, err := m.Config.SshKey(ctx)
	if err != nil {
		return nil, fmt.Errorf("ssh key: %w", err)
	}
	signer, err := workspace.ParseKey([]byte(key.Reveal()))
	if err != nil {
		return nil, refuse(ctx, m.Log, "ssh-key (ADP_SSH_KEY)", err)
	}
	login, err := m.Config.PlatformLogin(ctx)
	if err != nil {
		return nil, fmt.Errorf("platform login: %w", err)
	}
	dir, err := m.Config.WorkspaceDir(ctx)
	if err != nil {
		return nil, fmt.Errorf("workspace dir: %w", err)
	}
	gh, err := forge.NewGitHub(api, token.Reveal(), repo, m.Log)
	if err != nil {
		return nil, refuse(ctx, m.Log, "github-token (ADP_GITHUB_TOKEN)", err)
	}
	return &runloop.Start{
		Runs:   runnerclient.New(runner),
		GitHub: gh,
		Git:    workspace.New(dir, repo.URL, signer, m.Log),
		Login:  login,
		Log:    m.Log,
	}, nil
}

// refuse logs the one problem line of a refused start and returns an error the sdk does not log
// a second time.
func refuse(ctx context.Context, log *slog.Logger, value string, err error) error {
	log.ErrorContext(ctx, "config: "+value+": "+err.Error())
	return fmt.Errorf("%w: %s: %w", sdk.ErrStart, value, err)
}

// checkName returns the start check a failure names.
func checkName(err error) string {
	if ce, ok := errors.AsType[*runloop.CheckError](err); ok {
		return ce.Check
	}
	return "start"
}
