package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/futuretea/tickgo/internal/syncproto"
)

type stubChecker struct {
	err error
}

func (s stubChecker) Ping(context.Context) error { return s.err }

func TestHealthzOK(t *testing.T) {
	srv := New(stubChecker{}, "0.1.0-test")
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	var got syncproto.HealthResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if got.Status != "ok" || got.DB != "ok" || got.Version != "0.1.0-test" {
		t.Fatalf("unexpected health response: %+v", got)
	}
}

func TestHealthzDBError(t *testing.T) {
	srv := New(stubChecker{err: errors.New("db down")}, "0.1.0-test")
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusServiceUnavailable)
	}
}
