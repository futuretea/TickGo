package store

import (
	"context"
	"path/filepath"
	"testing"
)

func TestClientStoreMemoryLifecycle(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open(:memory:) failed: %v", err)
	}
	defer st.Close()

	if st.DeviceID() == "" {
		t.Fatal("expected non-empty device ID")
	}
	ver, err := st.SchemaVersion(ctx)
	if err != nil || ver != CurrentSchemaVersion {
		t.Fatalf("SchemaVersion = (%d, %v), want (%d, nil)", ver, err, CurrentSchemaVersion)
	}

	if _, err := st.CreateTask(ctx, "   "); err == nil {
		t.Fatal("expected empty title to fail validation")
	}

	created, err := st.CreateTask(ctx, "Verify TickGo SQLite store")
	if err != nil {
		t.Fatalf("CreateTask failed: %v", err)
	}
	if created.Title != "Verify TickGo SQLite store" || created.UpdatedByDevice != st.DeviceID() {
		t.Fatalf("unexpected created task: %+v", created)
	}

	tasks, err := st.ListTasks(ctx)
	if err != nil {
		t.Fatalf("ListTasks failed: %v", err)
	}
	if len(tasks) != 1 || tasks[0].ID != created.ID {
		t.Fatalf("ListTasks = %+v, want 1 item with ID %s", tasks, created.ID)
	}

	stats, err := st.Stats(ctx)
	if err != nil {
		t.Fatalf("Stats failed: %v", err)
	}
	if stats.TasksCount != 1 || stats.PendingOutbox != 1 {
		t.Fatalf("Stats = %+v, want TasksCount=1 PendingOutbox=1", stats)
	}
}

func TestClientStoreFilePersistence(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "tickgo.db")

	st1, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("first Open failed: %v", err)
	}
	devID := st1.DeviceID()
	if _, err := st1.CreateTask(ctx, "Survives restart"); err != nil {
		t.Fatalf("CreateTask failed: %v", err)
	}
	if err := st1.Close(); err != nil {
		t.Fatalf("first Close failed: %v", err)
	}

	st2, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("second Open failed: %v", err)
	}
	defer st2.Close()

	if st2.DeviceID() != devID {
		t.Fatalf("DeviceID changed across reopen: %q != %q", st2.DeviceID(), devID)
	}
	tasks, err := st2.ListTasks(ctx)
	if err != nil || len(tasks) != 1 || tasks[0].Title != "Survives restart" {
		t.Fatalf("tasks after reopen = (%+v, %v)", tasks, err)
	}
}
