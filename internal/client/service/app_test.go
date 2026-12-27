package service

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/futuretea/tickgo/internal/client/store"
	"github.com/futuretea/tickgo/internal/domain"
	"github.com/futuretea/tickgo/internal/server/api"
	serverstore "github.com/futuretea/tickgo/internal/server/store"
)

func TestAppAndDomainServicesEndToEnd(t *testing.T) {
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

	secret, err := srvStore.EnsureJWTSecret(ctx)
	if err != nil {
		t.Fatalf("EnsureJWTSecret: %v", err)
	}
	handler, err := api.New(srvStore, api.Config{
		Version:           "0.1.0-test",
		AllowRegistration: true,
		JWTSecret:         secret,
		DisableRateLimit:  true,
	})
	if err != nil {
		t.Fatalf("api.New: %v", err)
	}
	httpSrv := httptest.NewServer(handler)
	defer httpSrv.Close()

	appSvc := NewAppService(clientStore, "0.1.0-test")
	listSvc := NewListService(clientStore, nil)
	tagSvc := NewTagService(clientStore, nil)
	taskSvc := NewTaskService(clientStore, nil, nil)

	list, err := listSvc.Create(ctx, store.ListInput{Name: "Personal"})
	if err != nil {
		t.Fatalf("ListService.Create failed: %v", err)
	}
	tag, err := tagSvc.Create(ctx, store.TagInput{Name: "Focus"})
	if err != nil {
		t.Fatalf("TagService.Create failed: %v", err)
	}
	task, err := taskSvc.Create(ctx, store.TaskCreateInput{
		ListID:   &list.ID,
		Title:    "Ship Slice 1",
		Priority: domain.PriorityHigh,
		TagIDs:   []string{tag.ID},
	})
	if err != nil {
		t.Fatalf("TaskService.Create failed: %v", err)
	}
	if _, err := taskSvc.CreateSubtask(ctx, task.ID, "Write tests"); err != nil {
		t.Fatalf("TaskService.CreateSubtask failed: %v", err)
	}

	detail, err := taskSvc.GetDetail(ctx, task.ID)
	if err != nil || len(detail.Subtasks) != 1 || len(detail.TagIDs) != 1 {
		t.Fatalf("TaskService.GetDetail = (%+v, %v)", detail, err)
	}

	info, err := appSvc.Info(ctx)
	if err != nil {
		t.Fatalf("Info failed: %v", err)
	}
	if info.Stats.ListsCount != 1 || info.Stats.TasksCount != 1 {
		t.Fatalf("unexpected Info stats: %+v", info.Stats)
	}

	health, err := appSvc.CheckServerHealth(ctx, httpSrv.URL)
	if err != nil || health.Status != "ok" || health.DB != "ok" {
		t.Fatalf("CheckServerHealth = (%+v, %v)", health, err)
	}
	if _, err := appSvc.CheckServerHealth(ctx, "ftp://example.com"); err == nil {
		t.Fatal("expected non-http(s) URL to fail")
	}
}
