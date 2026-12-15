// Package runnerclient calls runner's run calls (spec 0003, Run calls) over control's binding.
package runnerclient

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// callTimeout bounds one call that does not long poll.
const callTimeout = 10 * time.Second

// Doer sends a request built for runner; the sdk's binding client is one.
type Doer interface {
	NewRequest(ctx context.Context, method, ref string, body io.Reader) (*http.Request, error)
	Do(req *http.Request) (*http.Response, error)
}

// Client calls runner.
type Client struct {
	doer Doer
}

// New returns a Client that sends through doer.
func New(doer Doer) *Client { return &Client{doer: doer} }

// Live reports whether runner lists any run (GET /v1/runs). A listed run, live or exited but not
// yet confirmed with DELETE, holds the workspace (R-5).
func (c *Client) Live(ctx context.Context) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	req, err := c.doer.NewRequest(ctx, http.MethodGet, "/v1/runs", nil)
	if err != nil {
		return false, fmt.Errorf("list runs: %w", err)
	}
	resp, err := c.doer.Do(req)
	if err != nil {
		return false, fmt.Errorf("list runs: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("list runs: status %d", resp.StatusCode)
	}
	var list struct {
		Runs []json.RawMessage `json:"runs"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&list); err != nil {
		return false, fmt.Errorf("list runs: %w", err)
	}
	return len(list.Runs) > 0, nil
}
