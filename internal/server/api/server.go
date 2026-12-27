package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/futuretea/tickgo/internal/server/auth"
	"github.com/futuretea/tickgo/internal/server/hub"
	"github.com/futuretea/tickgo/internal/server/store"
	"github.com/futuretea/tickgo/internal/syncproto"
)

// Store defines the persistence contract required by the HTTP/WS API server.
type Store interface {
	Ping(ctx context.Context) error
	CreateUser(ctx context.Context, email, passwordHash string) (store.User, error)
	GetUserByEmail(ctx context.Context, email string) (store.User, error)
	GetUserByID(ctx context.Context, id string) (store.User, error)
	CreateSession(ctx context.Context, userID, deviceID, refreshHash string, expiresAtMs int64) (store.Session, error)
	RotateSession(ctx context.Context, oldHash, newHash, deviceID string, nowMs, newExpiresAtMs int64) (store.Session, error)
	RevokeSessionByHash(ctx context.Context, refreshHash string) (userID, deviceID string, err error)
	ApplyPush(ctx context.Context, userID string, changes []syncproto.ChangeRecord) (syncproto.PushResponse, error)
	PullChanges(ctx context.Context, userID string, afterSeq int64, limit int, fullSnapshot bool) (syncproto.PullResponse, error)
}

// Config configures authentication and security policies on the sync server.
type Config struct {
	Version           string
	AllowRegistration bool
	TrustProxy        bool
	JWTSecret         []byte
	DisableRateLimit  bool
}

// Server serves the TickGo HTTP and WebSocket sync API.
type Server struct {
	store          Store
	cfg            Config
	tokens         *auth.TokenManager
	hub            *hub.Hub
	limiter        *auth.RateLimiter
	mux            *http.ServeMux
	shutdownCtx    context.Context
	shutdownCancel context.CancelFunc
}

// New constructs a Server with health, auth, sync, and WebSocket wakeup routes.
func New(st Store, cfg Config) (*Server, error) {
	if cfg.Version == "" {
		cfg.Version = "0.1.0"
	}
	tm, err := auth.NewTokenManager(cfg.JWTSecret, nil)
	if err != nil {
		return nil, err
	}
	shutdownCtx, shutdownCancel := context.WithCancel(context.Background())
	s := &Server{
		store:          st,
		cfg:            cfg,
		tokens:         tm,
		hub:            hub.New(),
		limiter:        auth.NewRateLimiter(20, 12, nil),
		mux:            http.NewServeMux(),
		shutdownCtx:    shutdownCtx,
		shutdownCancel: shutdownCancel,
	}
	s.mux.HandleFunc("GET /healthz", s.handleHealthz)
	s.mux.HandleFunc("POST /api/v1/auth/register", s.handleRegister)
	s.mux.HandleFunc("POST /api/v1/auth/login", s.handleLogin)
	s.mux.HandleFunc("POST /api/v1/auth/refresh", s.handleRefresh)
	s.mux.HandleFunc("POST /api/v1/auth/logout", s.handleLogout)
	s.mux.HandleFunc("POST /api/v1/sync/push", s.handleSyncPush)
	s.mux.HandleFunc("GET /api/v1/sync/pull", s.handleSyncPull)
	s.mux.HandleFunc("GET /api/v1/sync/ws", s.handleSyncWS)
	return s, nil
}

// Close terminates active WebSocket connections for graceful server shutdown.
func (s *Server) Close() {
	s.shutdownCancel()
	s.hub.CloseAll()
}

// ServeHTTP dispatches incoming requests to the underlying mux.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	resp := syncproto.HealthResponse{
		Status:  "ok",
		DB:      "ok",
		Version: s.cfg.Version,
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

func (s *Server) allowRate(r *http.Request) bool {
	if s.cfg.DisableRateLimit {
		return true
	}
	return s.limiter.Allow(clientIP(r, s.cfg.TrustProxy))
}

func clientIP(r *http.Request, trustProxy bool) string {
	if trustProxy {
		// Scan all X-Forwarded-For header lines right-to-left (RFC 9110 §5.3) so both
		// comma-folded and multi-header proxies yield the proxy-appended peer IP.
		xffHeaders := r.Header.Values("X-Forwarded-For")
		for i := len(xffHeaders) - 1; i >= 0; i-- {
			parts := strings.Split(xffHeaders[i], ",")
			for j := len(parts) - 1; j >= 0; j-- {
				if ip := strings.TrimSpace(parts[j]); ip != "" {
					return ip
				}
			}
		}
		if realIP := strings.TrimSpace(r.Header.Get("X-Real-IP")); realIP != "" {
			return realIP
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil && host != "" {
		return host
	}
	return r.RemoteAddr
}

func decodeJSONBody(w http.ResponseWriter, r *http.Request, maxBytes int64, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return errors.New("invalid JSON request body")
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("unexpected trailing JSON data")
	}
	return nil
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, syncproto.APIError{Code: code, Message: message})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
