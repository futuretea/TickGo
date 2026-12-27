package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/futuretea/tickgo/internal/server/api"
	"github.com/futuretea/tickgo/internal/server/store"
)

const serverVersion = "0.1.0"

func main() {
	addr := envOrDefault("TICKGO_ADDR", "127.0.0.1:8080")
	dbPath := envOrDefault("TICKGO_DB_PATH", "./tickgo-server.db")

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	st, err := store.Open(ctx, dbPath)
	if err != nil {
		log.Fatalf("open server store: %v", err)
	}
	defer st.Close()

	httpServer := &http.Server{
		Addr:              addr,
		Handler:           api.New(st, serverVersion),
		ReadHeaderTimeout: 10 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Printf("tickgo-server v%s listening on %s (db=%s)", serverVersion, addr, dbPath)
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
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := httpServer.Shutdown(shutdownCtx); err != nil {
			log.Printf("graceful shutdown error: %v", err)
		}
	}
}

func envOrDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
