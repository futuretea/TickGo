package service

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/futuretea/tickgo/internal/client/store"
	"github.com/futuretea/tickgo/internal/server/api"
	serverstore "github.com/futuretea/tickgo/internal/server/store"
)

func TestAppServiceInfoTasksAndServerHealth(t *testing.T) {
	ctx := context.Background()
	clientStore, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open client store: %v", err)
	}
	defer clientStore.Close()

	srvStore, err := serverstore.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open server store: %v", err)
	}
	defer srvStore.Close()

	httpSrv := httptest.NewServer(api.New(srvStore, "0.1.0-test"))
	defer httpSrv.Close()

	svc := NewAppService(clientStore, "0.1.0-test")

	if _, err := svc.CreateSmokeTask(ctx, "First smoke task"); err != nil {
		t.Fatalf("CreateSmokeTask failed: %v", err)
	}
	info, err := svc.Info(ctx)
	if err != nil {
		t.Fatalf("Info failed: %v", err)
	}
	if info.Stats.TasksCount != 1 || info.Stats.PendingOutbox != 1 || info.SchemaVersion != 1 {
		t.Fatalf("unexpected Info: %+v", info)
	}

	health, err := svc.CheckServerHealth(ctx, httpSrv.URL)
	if err != nil {
		t.Fatalf("CheckServerHealth failed: %v", err)
	}
	if health.Status != "ok" || health.DB != "ok" {
		t.Fatalf("unexpected health: %+v", health)
	}

	if _, err := svc.CheckServerHealth(ctx, "ftp://example.com"); err == nil {
		t.Fatal("expected non-http(s) URL to fail")
	}
}
