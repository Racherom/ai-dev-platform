package sandbox

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

// ListRuns asks the engine for every adp.managed container, stopped ones included, and maps each
// Docker state to a run state.
func TestListRuns(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/containers/json" {
			t.Errorf("unexpected call %s %s", r.Method, r.URL.Path)
		}
		if r.URL.Query().Get("all") != "true" || r.URL.Query().Get("filters") != `{"label":["adp.managed=true"]}` {
			t.Errorf("unexpected query %s", r.URL.RawQuery)
		}
		_, _ = io.WriteString(w, `[
			{"State":"created","Labels":{"adp.managed":"true","adp.run":"r1"}},
			{"State":"running","Labels":{"adp.managed":"true","adp.run":"r2"}},
			{"State":"exited","Labels":{"adp.managed":"true","adp.run":"r3"}},
			{"State":"dead","Labels":{"adp.managed":"true","adp.run":"r4"}}]`)
	}))
	t.Cleanup(srv.Close)
	host, _ := url.Parse(srv.URL)
	e, err := NewEngine(host, srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	runs, err := e.ListRuns(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []Run{{"r1", StateStarting}, {"r2", StateRunning}, {"r3", StateExited}, {"r4", StateExited}}
	if len(runs) != len(want) {
		t.Fatalf("got %v, want %v", runs, want)
	}
	for i := range want {
		if runs[i] != want[i] {
			t.Errorf("run %d: got %v, want %v", i, runs[i], want[i])
		}
	}
}

type listerFunc func(ctx context.Context) ([]Run, error)

func (f listerFunc) ListRuns(ctx context.Context) ([]Run, error) { return f(ctx) }

// GET /v1/runs answers the list, 503 when the engine is unreachable, and nothing else is routed.
func TestRoutes(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	ok := Routes(listerFunc(func(context.Context) ([]Run, error) { return []Run{{"r1", StateRunning}}, nil }), log)
	down := Routes(listerFunc(func(context.Context) ([]Run, error) { return nil, errors.New("proxy down") }), log)

	rec := httptest.NewRecorder()
	ok.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/runs", nil))
	var body struct {
		Runs []Run `json:"runs"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || rec.Code != http.StatusOK || len(body.Runs) != 1 {
		t.Errorf("GET /v1/runs: %d %s", rec.Code, rec.Body)
	}
	cases := []struct {
		h            http.Handler
		method, path string
		want         int
	}{
		{down, http.MethodGet, "/v1/runs", http.StatusServiceUnavailable},
		{ok, http.MethodPost, "/v1/runs", http.StatusMethodNotAllowed},
		{ok, http.MethodGet, "/v1/binding-check", http.StatusNotFound},
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		c.h.ServeHTTP(rec, httptest.NewRequest(c.method, c.path, nil))
		if rec.Code != c.want {
			t.Errorf("%s %s: got %d, want %d", c.method, c.path, rec.Code, c.want)
		}
	}
}

// ListRuns returns an error, never an empty list, when the engine fails, so control never mistakes
// an engine problem for "no run is live" and empties a workspace a run still uses (R-5).
func TestListRunsEngineFailures(t *testing.T) {
	cases := map[string]http.HandlerFunc{
		"engine error status": func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "proxy says no", http.StatusForbidden)
		},
		"broken json": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `[{"State":`)
		},
	}
	for name, handler := range cases {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(handler)
			t.Cleanup(srv.Close)
			host, _ := url.Parse(srv.URL)
			e, err := NewEngine(host, srv.Client())
			if err != nil {
				t.Fatal(err)
			}
			runs, err := e.ListRuns(context.Background())
			if err == nil {
				t.Errorf("got runs %v and no error", runs)
			}
		})
	}
	t.Run("engine unreachable", func(t *testing.T) {
		srv := httptest.NewServer(http.NotFoundHandler())
		host, _ := url.Parse(srv.URL)
		srv.Close()
		e, err := NewEngine(host, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.ListRuns(context.Background()); err == nil {
			t.Error("no error from a closed engine")
		}
	})
}
