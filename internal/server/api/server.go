package api

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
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
	Logger            *slog.Logger
}

// Server serves the TickGo HTTP and WebSocket sync API.
type Server struct {
	store          Store
	cfg            Config
	logger         *slog.Logger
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
	logger := cfg.Logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	tm, err := auth.NewTokenManager(cfg.JWTSecret, nil)
	if err != nil {
		return nil, err
	}
	shutdownCtx, shutdownCancel := context.WithCancel(context.Background())
	s := &Server{
		store:          st,
		cfg:            cfg,
		logger:         logger,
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

// ServeHTTP dispatches incoming requests to the underlying mux with structured request logging.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	sw := &statusResponseWriter{ResponseWriter: w, status: http.StatusOK}
	s.mux.ServeHTTP(sw, r)
	s.logRequest(r, sw.status, time.Since(start))
}

func (s *Server) logRequest(r *http.Request, status int, dur time.Duration) {
	path := r.URL.Path
	level := slog.LevelInfo
	switch {
	case path == "/healthz" && status < http.StatusInternalServerError:
		level = slog.LevelDebug
	case status >= http.StatusInternalServerError:
		level = slog.LevelError
	case status == http.StatusTooManyRequests:
		level = slog.LevelWarn
	}
	s.logger.Log(
		r.Context(),
		level,
		"http request",
		"method", r.Method,
		"path", path,
		"status", status,
		"duration_ms", dur.Milliseconds(),
		"client_ip", clientIP(r, s.cfg.TrustProxy),
	)
}

type statusResponseWriter struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
}

func (w *statusResponseWriter) WriteHeader(code int) {
	if !w.wroteHeader {
		w.status = code
		w.wroteHeader = true
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusResponseWriter) Write(b []byte) (int, error) {
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(b)
}

func (w *statusResponseWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func (w *statusResponseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	h, ok := w.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, errors.New("response writer does not support hijacking")
	}
	conn, brw, err := h.Hijack()
	if err == nil && !w.wroteHeader {
		w.status = http.StatusSwitchingProtocols
		w.wroteHeader = true
	}
	return conn, brw, err
}

func (w *statusResponseWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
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
		s.logger.Error("healthz database ping failed", "path", r.URL.Path, "err", err)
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

func (s *Server) writeInternalError(w http.ResponseWriter, r *http.Request, op, message string, err error) {
	s.logger.Error(
		"internal server error",
		"op", op,
		"method", r.Method,
		"path", r.URL.Path,
		"client_ip", clientIP(r, s.cfg.TrustProxy),
		"err", err,
	)
	writeError(w, http.StatusInternalServerError, "INTERNAL", message)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, syncproto.APIError{Code: code, Message: message})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
