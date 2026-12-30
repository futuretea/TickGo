package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/futuretea/tickgo/internal/server/api"
	"github.com/futuretea/tickgo/internal/server/auth"
	"github.com/futuretea/tickgo/internal/server/store"
)

func runServe(args []string, stdout, stderr io.Writer) error {
	cfg, showedHelp, err := parseServeConfig(args, stderr)
	if err != nil {
		return err
	}
	if showedHelp {
		return nil
	}
	if cfg.Addr == "" {
		return errors.New("listen address (--addr / TICKGO_ADDR) cannot be empty")
	}
	if cfg.DBPath == "" {
		return errors.New("database path (--db / TICKGO_DB_PATH) cannot be empty")
	}

	logger := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	st, err := store.Open(ctx, cfg.DBPath)
	if err != nil {
		return fmt.Errorf("open server store: %w", err)
	}
	defer st.Close()

	jwtSecret, err := resolveJWTSecret(ctx, st, cfg)
	if err != nil {
		return fmt.Errorf("resolve JWT secret: %w", err)
	}

	if err := ensureBootstrapUser(ctx, st, cfg, logger); err != nil {
		return fmt.Errorf("bootstrap admin user: %w", err)
	}

	handler, err := buildAPIServer(st, cfg, jwtSecret, logger)
	if err != nil {
		return fmt.Errorf("initialize API server: %w", err)
	}

	logServeWarnings(logger, cfg)

	return serveHTTP(ctx, cfg, handler, logger, stdout)
}

func buildAPIServer(st *store.Store, cfg serveConfig, jwtSecret []byte, logger *slog.Logger) (*api.Server, error) {
	return api.New(st, api.Config{
		Version:           version,
		AllowRegistration: cfg.AllowRegistration,
		TrustProxy:        cfg.TrustProxy,
		TrustedProxies:    cfg.TrustedProxies,
		JWTSecret:         jwtSecret,
		Logger:            logger,
	})
}

func trustedProxiesPolicy(cfg serveConfig) string {
	if !cfg.TrustProxy {
		return "disabled"
	}
	if len(cfg.TrustedProxies) == 0 {
		return "default_private"
	}
	prefixes, err := api.ParseTrustedProxies(cfg.TrustedProxies)
	if err != nil || len(prefixes) == 0 {
		return strings.Join(cfg.TrustedProxies, ",")
	}
	formatted := make([]string, 0, len(prefixes))
	for _, p := range prefixes {
		formatted = append(formatted, p.String())
	}
	return strings.Join(formatted, ",")
}

func logServeWarnings(logger *slog.Logger, cfg serveConfig) {
	if cfg.AllowRegistration && isWildcardAddr(cfg.Addr) {
		logger.Warn("open registration is enabled while listening on wildcard address; set TICKGO_ALLOW_REGISTRATION=false after creating your account", "addr", cfg.Addr)
	}
	if !cfg.TrustProxy && len(cfg.TrustedProxies) > 0 {
		logger.Warn("TICKGO_TRUSTED_PROXIES is configured while TICKGO_TRUST_PROXY=false; forwarded proxy headers will be ignored")
	}
}

func buildHTTPServer(addr string, handler http.Handler, logger *slog.Logger) *http.Server {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelError),
	}
}

func serveHTTP(ctx context.Context, cfg serveConfig, handler *api.Server, logger *slog.Logger, _ io.Writer) error {
	httpServer := buildHTTPServer(cfg.Addr, handler, logger)

	errCh := make(chan error, 1)
	go func() {
		logger.Info(
			"tickgo-server listening",
			"version", version,
			"addr", cfg.Addr,
			"db", cfg.DBPath,
			"registration", cfg.AllowRegistration,
			"trust_proxy", cfg.TrustProxy,
			"trusted_proxies", trustedProxiesPolicy(cfg),
		)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		logger.Info("shutting down tickgo-server")
		handler.Close()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := httpServer.Shutdown(shutdownCtx); err != nil {
			logger.Error("graceful shutdown error", "err", err)
		}
		return nil
	}
}

func resolveJWTSecret(ctx context.Context, st *store.Store, cfg serveConfig) ([]byte, error) {
	raw, err := readSecretValue(cfg.JWTSecret, cfg.JWTSecretFile, "TICKGO_JWT_SECRET")
	if err != nil {
		return nil, err
	}
	if cfg.JWTSecretFile != "" && raw == "" {
		return nil, errors.New("TICKGO_JWT_SECRET_FILE is empty")
	}
	if raw != "" {
		if len(raw) < 32 {
			return nil, errors.New("TICKGO_JWT_SECRET must be at least 32 characters")
		}
		return []byte(raw), nil
	}
	return st.EnsureJWTSecret(ctx)
}

func ensureBootstrapUser(ctx context.Context, st *store.Store, cfg serveConfig, logger *slog.Logger) error {
	password, err := readSecretValue(cfg.AdminPassword, cfg.AdminPasswordFile, "TICKGO_ADMIN_PASSWORD")
	if err != nil {
		return err
	}
	hasEmail := cfg.AdminEmail != ""
	hasPassword := password != ""
	if !hasEmail && !hasPassword {
		return nil
	}
	if !hasEmail || !hasPassword {
		return errors.New("TICKGO_ADMIN_EMAIL and TICKGO_ADMIN_PASSWORD (or TICKGO_ADMIN_PASSWORD_FILE) must both be set")
	}

	email, err := auth.NormalizeEmail(cfg.AdminEmail)
	if err != nil {
		return err
	}
	if err := auth.ValidatePassword(password); err != nil {
		return err
	}

	if _, err := st.GetUserByEmail(ctx, email); err == nil {
		logger.Info("bootstrap user already exists", "email", email)
		return nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return err
	}

	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}
	user, err := st.CreateUser(ctx, email, hash)
	if errors.Is(err, store.ErrUserExists) {
		logger.Info("bootstrap user already exists", "email", email)
		return nil
	}
	if err != nil {
		return err
	}
	logger.Info("created bootstrap user", "email", user.Email, "user_id", user.ID)
	return nil
}
