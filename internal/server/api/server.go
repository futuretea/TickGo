package api

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/futuretea/tickgo/internal/syncproto"
)

// HealthChecker defines the minimum persistence dependency required for liveness checks.
type HealthChecker interface {
	Ping(ctx context.Context) error
}

// Server serves the TickGo HTTP and WebSocket sync API.
type Server struct {
	store   HealthChecker
	version string
	mux     *http.ServeMux
}

// New constructs a Server with all registered routes.
func New(store HealthChecker, version string) *Server {
	s := &Server{
		store:   store,
		version: version,
		mux:     http.NewServeMux(),
	}
	s.mux.HandleFunc("GET /healthz", s.handleHealthz)
	return s
}

// ServeHTTP dispatches incoming requests to the underlying mux.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	resp := syncproto.HealthResponse{
		Status:  "ok",
		DB:      "ok",
		Version: s.version,
		TimeMs:  time.Now().UnixMilli(),
	}
	code := http.StatusOK
	if err := s.store.Ping(r.Context()); err != nil {
		resp.Status = "degraded"
		resp.DB = "error"
		code = http.StatusServiceUnavailable
	}
	writeJSON(w, code, resp)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
