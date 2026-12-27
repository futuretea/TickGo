package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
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

const serverVersion = "0.1.0"

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "create-user":
			if err := runCreateUser(os.Args[2:]); err != nil {
				log.Fatalf("create-user: %v", err)
			}
			return
		case "backup":
			if err := runBackup(os.Args[2:]); err != nil {
				log.Fatalf("backup: %v", err)
			}
			return
		}
	}

	addr := envOrDefault("TICKGO_ADDR", "127.0.0.1:8080")
	dbPath := envOrDefault("TICKGO_DB_PATH", "./tickgo-server.db")
	allowReg := envBool("TICKGO_ALLOW_REGISTRATION", true)
	trustProxy := envBool("TICKGO_TRUST_PROXY", false)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	st, err := store.Open(ctx, dbPath)
	if err != nil {
		log.Fatalf("open server store: %v", err)
	}
	defer st.Close()

	jwtSecret, err := resolveJWTSecret(ctx, st)
	if err != nil {
		log.Fatalf("resolve JWT secret: %v", err)
	}

	handler, err := api.New(st, api.Config{
		Version:           serverVersion,
		AllowRegistration: allowReg,
		TrustProxy:        trustProxy,
		JWTSecret:         jwtSecret,
	})
	if err != nil {
		log.Fatalf("initialize API server: %v", err)
	}

	httpServer := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Printf("tickgo-server v%s listening on %s (db=%s, registration=%t)", serverVersion, addr, dbPath, allowReg)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		if err != nil {
			log.Fatalf("server failed: %v", err)
		}
	case <-ctx.Done():
		log.Printf("shutting down tickgo-server...")
		handler.Close()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := httpServer.Shutdown(shutdownCtx); err != nil {
			log.Printf("graceful shutdown error: %v", err)
		}
	}
}

func runCreateUser(args []string) error {
	fs := flag.NewFlagSet("create-user", flag.ExitOnError)
	emailFlag := fs.String("email", "", "user email address")
	passwordFlag := fs.String("password", "", "user password (or set TICKGO_USER_PASSWORD)")
	dbPathFlag := fs.String("db", envOrDefault("TICKGO_DB_PATH", "./tickgo-server.db"), "server SQLite database path")
	if err := fs.Parse(args); err != nil {
		return err
	}

	email, err := auth.NormalizeEmail(*emailFlag)
	if err != nil {
		return err
	}
	password := *passwordFlag
	if password == "" {
		password = os.Getenv("TICKGO_USER_PASSWORD")
	}
	if err := auth.ValidatePassword(password); err != nil {
		return err
	}

	ctx := context.Background()
	st, err := store.Open(ctx, *dbPathFlag)
	if err != nil {
		return err
	}
	defer st.Close()

	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}
	user, err := st.CreateUser(ctx, email, hash)
	if err != nil {
		return err
	}
	fmt.Printf("created user %s (%s)\n", user.Email, user.ID)
	return nil
}

func runBackup(args []string) error {
	fs := flag.NewFlagSet("backup", flag.ExitOnError)
	dbPathFlag := fs.String("db", envOrDefault("TICKGO_DB_PATH", "./tickgo-server.db"), "source server SQLite database path")
	outFlag := fs.String("out", "", "destination backup SQLite file path (must not exist)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *outFlag == "" {
		return errors.New("--out destination path is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	st, err := store.Open(ctx, *dbPathFlag)
	if err != nil {
		return err
	}
	defer st.Close()

	if err := st.BackupTo(ctx, *outFlag); err != nil {
		return err
	}
	fmt.Printf("wrote consistent SQLite backup to %s\n", *outFlag)
	return nil
}

func resolveJWTSecret(ctx context.Context, st *store.Store) ([]byte, error) {
	if raw := os.Getenv("TICKGO_JWT_SECRET"); raw != "" {
		if len(raw) < 32 {
			return nil, errors.New("TICKGO_JWT_SECRET must be at least 32 characters")
		}
		return []byte(raw), nil
	}
	return st.EnsureJWTSecret(ctx)
}

func envOrDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func envBool(key string, fallback bool) bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	switch v {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return fallback
	}
}
