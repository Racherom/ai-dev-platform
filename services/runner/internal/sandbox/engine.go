// Package sandbox talks to the Docker engine through the socket proxy, the only way runner reaches
// it (spec 0001). The scaffold holds the start check; feature #5 adds creating and removing sandboxes.
package sandbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

// ErrRuntimeMissing reports an engine that does not list the sandbox runtime.
var ErrRuntimeMissing = errors.New("sandbox runtime not registered")

// Engine is the Docker engine API behind the socket proxy.
type Engine struct {
	base   *url.URL
	client *http.Client
}

// NewEngine returns an Engine for host, like tcp://socket-proxy:2375. Only tcp, http and https
// are accepted, so runner can never be pointed at the raw unix socket.
func NewEngine(host *url.URL, client *http.Client) (*Engine, error) {
	base := *host
	switch base.Scheme {
	case "tcp", "http":
		base.Scheme = "http"
	case "https":
	default:
		return nil, fmt.Errorf("docker host scheme %q: want tcp, http or https", host.Scheme)
	}
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	return &Engine{base: &base, client: client}, nil
}

// CheckRuntime asks the engine (GET /info) whether it lists runtime, and returns an error wrapping
// ErrRuntimeMissing when it does not.
func (e *Engine) CheckRuntime(ctx context.Context, runtime string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, e.base.JoinPath("info").String(), nil)
	if err != nil {
		return fmt.Errorf("engine info: %w", err)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return fmt.Errorf("engine info: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("engine info: status %d", resp.StatusCode)
	}
	var info struct {
		Runtimes map[string]json.RawMessage `json:"Runtimes"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		return fmt.Errorf("engine info: %w", err)
	}
	if _, ok := info.Runtimes[runtime]; !ok {
		return fmt.Errorf("%w: %s", ErrRuntimeMissing, runtime)
	}
	return nil
}

// The run states runner reports (spec 0003, Run calls).
const (
	StateStarting = "starting"
	StateRunning  = "running"
	StateExited   = "exited"
)

// The container labels runner sets on every sandbox and reads back.
const (
	labelManaged = "adp.managed"
	labelRun     = "adp.run"
)

// Run is one sandbox runner knows of, rebuilt from its container (Docker is runner's only state).
type Run struct {
	ID    string `json:"run_id"`
	State string `json:"state"`
}

// ListRuns lists every container labelled adp.managed=true, stopped ones included (GET
// /containers/json, allowed by the socket proxy).
func (e *Engine) ListRuns(ctx context.Context) ([]Run, error) {
	filters, err := json.Marshal(map[string][]string{"label": {labelManaged + "=true"}})
	if err != nil {
		return nil, fmt.Errorf("list runs: %w", err)
	}
	query := url.Values{"all": {"true"}, "filters": {string(filters)}}.Encode()
	target := e.base.JoinPath("containers", "json").String() + "?" + query
	//nolint:gosec // G704: the host is ADP_DOCKER_HOST from config, the path and query are fixed; only ctx comes from a request
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, fmt.Errorf("list runs: %w", err)
	}
	resp, err := e.client.Do(req) //nolint:gosec // G704: same fixed engine URL as above
	if err != nil {
		return nil, fmt.Errorf("list runs: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("list runs: status %d", resp.StatusCode)
	}
	var containers []struct {
		State  string            `json:"State"`
		Labels map[string]string `json:"Labels"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&containers); err != nil {
		return nil, fmt.Errorf("list runs: %w", err)
	}
	runs := make([]Run, 0, len(containers))
	for _, c := range containers {
		runs = append(runs, Run{ID: c.Labels[labelRun], State: runState(c.State)})
	}
	return runs, nil
}

// runState maps a Docker container state to a run state.
func runState(docker string) string {
	switch docker {
	case "created":
		return StateStarting
	case "exited", "dead", "removing":
		return StateExited
	default: // running, restarting, paused
		return StateRunning
	}
}
