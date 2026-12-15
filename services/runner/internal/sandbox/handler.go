package sandbox

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
)

// RunLister lists the runs runner knows of.
type RunLister interface {
	ListRuns(ctx context.Context) ([]Run, error)
}

// runList is the GET /v1/runs answer. #5 and #7 add the other fields of spec 0003, Run calls.
type runList struct {
	Runs []Run `json:"runs"`
}

// Routes returns runner's run calls (spec 0003, Run calls). For now only GET /v1/runs, which
// control asks first at start (AC-3); the others arrive with #5 and #7. /v1/binding-check stays
// unrouted, so task check-bindings keeps getting 404 for an accepted token.
func Routes(runs RunLister, log *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/runs", func(w http.ResponseWriter, r *http.Request) {
		list, err := runs.ListRuns(r.Context())
		if err != nil {
			log.ErrorContext(r.Context(), "list runs failed", slog.Any("error", err))
			http.Error(w, "engine unreachable", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(runList{Runs: list})
	})
	return mux
}
