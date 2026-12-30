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
	"strconv"
	"strings"
	"time"

	"github.com/futuretea/tickgo/internal/server/auth"
	"github.com/futuretea/tickgo/internal/server/hub"
	"github.com/futuretea/tickgo/internal/server/store"
	"github.com/futuretea/tickgo/internal/syncproto"
)

const (
	defaultMaxPasswordConcurrency = 3
	defaultMaxWSPerUser           = 16
	defaultMaxWSTotal             = 256
	defaultAuthTimeout            = 15 * time.Second
	defaultSyncTimeout            = 30 * time.Second
	rateLimitRetryAfterSeconds    = 5
	kdfBusyRetryAfterSeconds      = 1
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
	Version                string
	AllowRegistration      bool
	TrustProxy             bool
	TrustedProxies         []string
	JWTSecret              []byte
	DisableRateLimit       bool
	MaxPasswordConcurrency int
	MaxWSPerUser           int
	MaxWSTotal             int
	AuthTimeout            time.Duration
	SyncTimeout            time.Duration
	Logger                 *slog.Logger
}

// Server serves the TickGo HTTP and WebSocket sync API.
type Server struct {
	store             Store
	cfg               Config
	logger            *slog.Logger
	tokens            *auth.TokenManager
	hub               *hub.Hub
	proxies           trustedProxyMatcher
	authIPLimiter     *auth.RateLimiter
	loginEmailLimiter *auth.RateLimiter
	syncIPLimiter     *auth.RateLimiter
	syncUserLimiter   *auth.RateLimiter
	healthLimiter     *auth.RateLimiter
	kdfSem            chan struct{}
	mux               *http.ServeMux
	shutdownCtx       context.Context
	shutdownCancel    context.CancelFunc
	hashPasswordFn    func(string) (string, error)
	verifyPasswordFn  func(string, string) bool
}

// New constructs a Server with health, auth, sync, and WebSocket wakeup routes.
func New(st Store, cfg Config) (*Server, error) {
	cfg = applyConfigDefaults(cfg)
	proxies, err := newTrustedProxyMatcher(cfg.TrustProxy, cfg.TrustedProxies)
	if err != nil {
		return nil, err
	}
	tm, err := auth.NewTokenManager(cfg.JWTSecret, nil)
	if err != nil {
		return nil, err
	}
	shutdownCtx, shutdownCancel := context.WithCancel(context.Background())
	s := &Server{
		store:             st,
		cfg:               cfg,
		logger:            cfg.Logger,
		tokens:            tm,
		hub:               hub.NewWithLimits(cfg.MaxWSPerUser, cfg.MaxWSTotal),
		proxies:           proxies,
		authIPLimiter:     auth.NewRateLimiter(20, 12, nil),
		loginEmailLimiter: auth.NewRateLimiter(10, 6, nil),
		syncIPLimiter:     auth.NewRateLimiter(600, 240, nil),
		syncUserLimiter:   auth.NewRateLimiter(300, 200, nil),
		healthLimiter:     auth.NewRateLimiter(120, 60, nil),
		kdfSem:            make(chan struct{}, cfg.MaxPasswordConcurrency),
		mux:               http.NewServeMux(),
		shutdownCtx:       shutdownCtx,
		shutdownCancel:    shutdownCancel,
		hashPasswordFn:    auth.HashPassword,
		verifyPasswordFn:  auth.VerifyPassword,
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

func applyConfigDefaults(cfg Config) Config {
	if cfg.Version == "" {
		cfg.Version = "0.1.0"
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.DiscardHandler)
	}
	if cfg.MaxPasswordConcurrency <= 0 {
		cfg.MaxPasswordConcurrency = defaultMaxPasswordConcurrency
	}
	if cfg.MaxWSPerUser <= 0 {
		cfg.MaxWSPerUser = defaultMaxWSPerUser
	}
	if cfg.MaxWSTotal <= 0 {
		cfg.MaxWSTotal = defaultMaxWSTotal
	}
	if cfg.AuthTimeout <= 0 {
		cfg.AuthTimeout = defaultAuthTimeout
	}
	if cfg.SyncTimeout <= 0 {
		cfg.SyncTimeout = defaultSyncTimeout
	}
	return cfg
}

// Close terminates active WebSocket connections for graceful server shutdown.
func (s *Server) Close() {
	s.shutdownCancel()
	s.hub.CloseAll()
}

// ServeHTTP dispatches incoming requests to the underlying mux with per-request deadlines and structured logging.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	s.applyRequestDeadlines(w, r)
	if strings.HasPrefix(r.URL.Path, "/api/v1/auth/") {
		w.Header().Set("Cache-Control", "no-store")
	}
	sw := &statusResponseWriter{ResponseWriter: w, status: http.StatusOK}
	s.mux.ServeHTTP(sw, r)
	s.logRequest(r, sw.status, time.Since(start))
}

func (s *Server) applyRequestDeadlines(w http.ResponseWriter, r *http.Request) {
	timeout := s.cfg.AuthTimeout
	if r.URL.Path == "/api/v1/sync/push" || r.URL.Path == "/api/v1/sync/pull" {
		timeout = s.cfg.SyncTimeout
	}
	rc := http.NewResponseController(w)
	deadline := time.Now().Add(timeout)
	_ = rc.SetReadDeadline(deadline)
	_ = rc.SetWriteDeadline(deadline)
}

func (s *Server) logRequest(r *http.Request, status int, dur time.Duration) {
	path := r.URL.Path
	level := slog.LevelInfo
	switch {
	case status >= http.StatusInternalServerError:
		level = slog.LevelError
	case status == http.StatusTooManyRequests:
		level = slog.LevelWarn
	case path == "/healthz" && status < http.StatusInternalServerError:
		level = slog.LevelDebug
	}
	s.logger.Log(
		r.Context(),
		level,
		"http request",
		"method", r.Method,
		"path", path,
		"status", status,
		"duration_ms", dur.Milliseconds(),
		"client_ip", s.clientIP(r),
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
	if !s.allowHealthRate(r) {
		writeRateLimited(w, rateLimitRetryAfterSeconds, "too many healthcheck requests")
		return
	}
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

func (s *Server) clientIP(r *http.Request) string {
	return s.proxies.clientIP(r)
}

func (s *Server) allowAuthIPRate(r *http.Request) bool {
	if s.cfg.DisableRateLimit {
		return true
	}
	return s.authIPLimiter.Allow(s.clientIP(r))
}

func (s *Server) allowLoginEmailRate(email string) bool {
	if s.cfg.DisableRateLimit {
		return true
	}
	return s.loginEmailLimiter.Allow(email)
}

func (s *Server) allowSyncIPRate(r *http.Request) bool {
	if s.cfg.DisableRateLimit {
		return true
	}
	return s.syncIPLimiter.Allow(s.clientIP(r))
}

func (s *Server) allowSyncUserRate(userID string) bool {
	if s.cfg.DisableRateLimit {
		return true
	}
	return s.syncUserLimiter.Allow(userID)
}

func (s *Server) allowHealthRate(r *http.Request) bool {
	if s.cfg.DisableRateLimit {
		return true
	}
	return s.healthLimiter.Allow(s.clientIP(r))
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
		"client_ip", s.clientIP(r),
		"err", err,
	)
	writeError(w, http.StatusInternalServerError, "INTERNAL", message)
}

func writeRateLimited(w http.ResponseWriter, retryAfterSec int, message string) {
	if retryAfterSec > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(retryAfterSec))
	}
	writeError(w, http.StatusTooManyRequests, syncproto.CodeRateLimited, message)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, syncproto.APIError{Code: code, Message: message})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
