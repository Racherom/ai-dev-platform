package runnerclient

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/racherom/modular-platform/sdk/httpclient"
)

const token = "control-token-for-runner-0123456789abcdef"

// AC-3: GET /v1/runs with the binding token; any listed run counts as live.
func TestLive(t *testing.T) {
	cases := map[string]struct {
		status   int
		body     string
		wantLive bool
		wantErr  bool
	}{
		"no runs":        {200, `{"runs":[]}`, false, false},
		"one exited run": {200, `{"runs":[{"run_id":"r1","state":"exited"}]}`, true, false},
		"runner down":    {503, `engine unreachable`, false, true},
		"no route":       {404, `404 page not found`, false, true},
		"bad body":       {200, `not json`, false, true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/v1/runs" {
					t.Errorf("unexpected call %s %s", r.Method, r.URL.Path)
				}
				if r.Header.Get("Authorization") != "Bearer "+token {
					t.Error("no binding token")
				}
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			t.Cleanup(srv.Close)
			base, _ := url.Parse(srv.URL)
			live, err := New(httpclient.New(base, token)).Live(context.Background())
			if (err != nil) != tc.wantErr || live != tc.wantLive {
				t.Errorf("got %v, %v; want live %v, error %v", live, err, tc.wantLive, tc.wantErr)
			}
		})
	}
}
