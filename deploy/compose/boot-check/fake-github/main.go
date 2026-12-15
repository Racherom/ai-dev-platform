// Command fake-github is the boot check's stand in for the GitHub REST API (spec 0003, AC-3).
// It serves GET requests from static JSON files under -www, and a scenario file lets a check
// script make it answer the way a bad token, a missing repo, an outage or a rate limit would.
//
// The scenario file holds one line; a missing or empty file means "ok":
//
//	ok              every answer from the static files
//	unauthorized    GET /user answers 401
//	other-login     GET /user names the login "someone-else"
//	no-repo         GET /repos/ci/boot answers 404
//	no-push         GET /repos/ci/boot shows no push permission
//	outage N        the first N calls to GET /user answer 503
//	ratelimit S     the first call to GET /user answers 403 with x-ratelimit-remaining 0 and a
//	                reset S seconds after the fake first read this scenario
//
// A changed scenario starts its counters again. Tests only; never on a real host.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	userPath = "/user"
	repoPath = "/repos/ci/boot"
)

func main() {
	addr := flag.String("addr", ":8080", "listen address")
	www := flag.String("www", "/www", "folder with the static answers")
	scenario := flag.String("scenario", "/scenario/name", "file naming the scenario")
	flag.Parse()

	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	f := &fake{www: *www, scenarioFile: *scenario, log: log}
	srv := &http.Server{Addr: *addr, Handler: f, ReadHeaderTimeout: 5 * time.Second}
	log.Info("fake github listening", slog.String("addr", *addr))
	if err := srv.ListenAndServe(); err != nil {
		log.Error("fake github stopped", slog.Any("error", err))
		os.Exit(1)
	}
}

type fake struct {
	www          string
	scenarioFile string
	log          *slog.Logger

	mu        sync.Mutex
	scenario  string
	userCalls int
	resetAt   time.Time
}

// current reads the scenario file and starts the counters again when it changed.
func (f *fake) current() (name string, arg, calls int, resetAt time.Time) {
	raw, _ := os.ReadFile(f.scenarioFile)
	line := strings.TrimSpace(string(raw))
	if line == "" {
		line = "ok"
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if line != f.scenario {
		f.scenario, f.userCalls, f.resetAt = line, 0, time.Time{}
	}
	fields := strings.Fields(line)
	name = fields[0]
	if len(fields) > 1 {
		arg, _ = strconv.Atoi(fields[1])
	}
	if name == "ratelimit" && f.resetAt.IsZero() {
		f.resetAt = time.Now().Add(time.Duration(arg) * time.Second)
	}
	return name, arg, f.userCalls, f.resetAt
}

func (f *fake) countUserCall() {
	f.mu.Lock()
	f.userCalls++
	f.mu.Unlock()
}

func (f *fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	name, arg, calls, resetAt := f.current()
	f.log.Info("request", slog.String("method", r.Method), slog.String("path", r.URL.Path), slog.String("scenario", name))
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"message": "method not allowed"})
		return
	}
	if r.URL.Path == userPath {
		f.countUserCall()
		switch {
		case name == "unauthorized":
			writeJSON(w, http.StatusUnauthorized, map[string]string{"message": "Bad credentials"})
			return
		case name == "outage" && calls < arg:
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"message": "unavailable"})
			return
		case name == "ratelimit" && calls == 0:
			w.Header().Set("X-RateLimit-Limit", "5000")
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.Header().Set("X-RateLimit-Used", "5000")
			w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(resetAt.Unix(), 10))
			writeJSON(w, http.StatusForbidden, map[string]string{"message": "API rate limit exceeded"})
			return
		}
	}
	if r.URL.Path == repoPath && name == "no-repo" {
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "Not Found"})
		return
	}

	body, err := os.ReadFile(filepath.Join(f.www, filepath.Clean("/"+r.URL.Path)))
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "Not Found"})
		return
	}
	switch {
	case r.URL.Path == userPath && name == "other-login":
		body = rewrite(body, func(m map[string]any) { m["login"] = "someone-else" })
	case r.URL.Path == repoPath && name == "no-push":
		body = rewrite(body, func(m map[string]any) {
			if p, ok := m["permissions"].(map[string]any); ok {
				p["push"], p["admin"], p["maintain"] = false, false, false
			}
		})
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-RateLimit-Remaining", "4999")
	_, _ = w.Write(body)
}

// rewrite decodes a JSON object, changes it and encodes it again; it keeps body on a decode error.
func rewrite(body []byte, change func(map[string]any)) []byte {
	var m map[string]any
	if err := json.NewDecoder(bytes.NewReader(body)).Decode(&m); err != nil {
		return body
	}
	change(m)
	out, err := json.Marshal(m)
	if err != nil {
		return body
	}
	return out
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
