package health

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
)

// Checker reports readiness of a downstream dependency.
type Checker func(ctx context.Context) error

// Server exposes /healthz, /readyz, and an optional /metrics mount point.
type Server struct {
	mu       sync.RWMutex
	ready    map[string]Checker
	metrics  http.Handler
	liveness func() bool
}

// New creates a probe server. liveness defaults to always-true.
func New() *Server {
	return &Server{
		ready:    make(map[string]Checker),
		liveness: func() bool { return true },
	}
}

// SetLiveness overrides the liveness predicate (e.g. shutting down => false).
func (s *Server) SetLiveness(fn func() bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.liveness = fn
}

// RegisterReady adds a named readiness checker (db, redis, rpc, ...).
func (s *Server) RegisterReady(name string, c Checker) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ready[name] = c
}

// SetMetricsHandler mounts Prometheus handler at /metrics.
func (s *Server) SetMetricsHandler(h http.Handler) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.metrics = h
}

// Handler returns the mux with probes.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", s.handleLive)
	mux.HandleFunc("/readyz", s.handleReady)
	mux.HandleFunc("/metrics", func(w http.ResponseWriter, r *http.Request) {
		s.mu.RLock()
		h := s.metrics
		s.mu.RUnlock()
		if h == nil {
			http.NotFound(w, r)
			return
		}
		h.ServeHTTP(w, r)
	})
	return mux
}

func (s *Server) handleLive(w http.ResponseWriter, _ *http.Request) {
	s.mu.RLock()
	ok := s.liveness()
	s.mu.RUnlock()
	if !ok {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"status": "stopping"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

func (s *Server) handleReady(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	checks := make(map[string]Checker, len(s.ready))
	for k, v := range s.ready {
		checks[k] = v
	}
	s.mu.RUnlock()

	results := map[string]string{}
	ok := true
	for name, c := range checks {
		if err := c(r.Context()); err != nil {
			ok = false
			results[name] = err.Error()
		} else {
			results[name] = "ok"
		}
	}
	status := http.StatusOK
	state := "ready"
	if !ok {
		status = http.StatusServiceUnavailable
		state = "not_ready"
	}
	writeJSON(w, status, map[string]any{"status": state, "checks": results})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
