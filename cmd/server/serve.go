package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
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

	logger := log.New(stderr, "", log.LstdFlags)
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

	handler, err := api.New(st, api.Config{
		Version:           version,
		AllowRegistration: cfg.AllowRegistration,
		TrustProxy:        cfg.TrustProxy,
		JWTSecret:         jwtSecret,
	})
	if err != nil {
		return fmt.Errorf("initialize API server: %w", err)
	}

	if cfg.AllowRegistration && isWildcardAddr(cfg.Addr) {
		logger.Printf("WARNING: open registration is enabled while listening on %s; set TICKGO_ALLOW_REGISTRATION=false after creating your account", cfg.Addr)
	}

	return serveHTTP(ctx, cfg, handler, logger, stdout)
}

func serveHTTP(ctx context.Context, cfg serveConfig, handler *api.Server, logger *log.Logger, _ io.Writer) error {
	httpServer := &http.Server{
		Addr:              cfg.Addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Printf(
			"tickgo-server v%s listening on %s (db=%s, registration=%t, trust_proxy=%t)",
			version, cfg.Addr, cfg.DBPath, cfg.AllowRegistration, cfg.TrustProxy,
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
		logger.Printf("shutting down tickgo-server...")
		handler.Close()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := httpServer.Shutdown(shutdownCtx); err != nil {
			logger.Printf("graceful shutdown error: %v", err)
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

func ensureBootstrapUser(ctx context.Context, st *store.Store, cfg serveConfig, logger *log.Logger) error {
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
		logger.Printf("bootstrap user %s already exists (unchanged)", email)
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
		logger.Printf("bootstrap user %s already exists (unchanged)", email)
		return nil
	}
	if err != nil {
		return err
	}
	logger.Printf("created bootstrap user %s (%s)", user.Email, user.ID)
	return nil
}
