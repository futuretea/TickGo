package store

import (
	"context"
	"path/filepath"
	"sync"
	"testing"

	"github.com/futuretea/tickgo/internal/domain"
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

func TestDualConnectionWALAndDataVersionDetection(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "tickgo.db")

	st1, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("st1 Open failed: %v", err)
	}
	defer st1.Close()

	st2, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("st2 Open failed: %v", err)
	}
	defer st2.Close()

	v0, err := st1.DataVersion(ctx)
	if err != nil || v0 <= 0 {
		t.Fatalf("initial DataVersion = (%d, %v), want > 0", v0, err)
	}

	// Own-connection writes must not bump own PRAGMA data_version.
	if _, err := st1.CreateTask(ctx, "Own write"); err != nil {
		t.Fatalf("st1 CreateTask failed: %v", err)
	}
	vAfterOwn, err := st1.DataVersion(ctx)
	if err != nil {
		t.Fatalf("DataVersion after own write failed: %v", err)
	}
	if vAfterOwn != v0 {
		t.Fatalf("own write changed DataVersion: %d -> %d", v0, vAfterOwn)
	}

	// External connection writes must bump st1's PRAGMA data_version.
	if _, err := st2.CreateTask(ctx, "External write"); err != nil {
		t.Fatalf("st2 CreateTask failed: %v", err)
	}
	vAfterExt, err := st1.DataVersion(ctx)
	if err != nil {
		t.Fatalf("DataVersion after external write failed: %v", err)
	}
	if vAfterExt == vAfterOwn {
		t.Fatalf("expected external write to change DataVersion, stayed %d", vAfterExt)
	}

	// Concurrent dual-connection WAL writes under -race must succeed without SQLITE_BUSY.
	var wg sync.WaitGroup
	errCh := make(chan error, 16)
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			if _, err := st1.CreateTask(ctx, "Concurrent st1"); err != nil {
				errCh <- err
			}
		}()
		go func() {
			defer wg.Done()
			if _, err := st2.CreateTask(ctx, "Concurrent st2"); err != nil {
				errCh <- err
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for wErr := range errCh {
		t.Fatalf("concurrent WAL write failed: %v", wErr)
	}
}

func TestOpenReadOnlyZeroSideEffectsAndLegacyV2(t *testing.T) {
	ctx := context.Background()
	missingPath := filepath.Join(t.TempDir(), "nonexistent", "tickgo.db")
	if _, err := OpenReadOnly(ctx, missingPath); err == nil {
		t.Fatal("expected OpenReadOnly on missing file to fail")
	}

	// Create a legacy v2 DB (without ai_action_batches) by opening normally and dropping ai_action_batches + v3 migration row.
	legacyPath := filepath.Join(t.TempDir(), "legacy-v2.db")
	rw, err := Open(ctx, legacyPath)
	if err != nil {
		t.Fatalf("Open legacyPath failed: %v", err)
	}
	if _, err := rw.CreateTask(ctx, "Legacy task"); err != nil {
		t.Fatalf("CreateTask failed: %v", err)
	}
	if _, err := rw.db.Execute(ctx, "DROP TABLE IF EXISTS ai_action_batches"); err != nil {
		t.Fatalf("drop ai_action_batches failed: %v", err)
	}
	if _, err := rw.db.Execute(ctx, "DELETE FROM schema_migrations WHERE version >= 3"); err != nil {
		t.Fatalf("delete v3 migration row failed: %v", err)
	}
	if err := rw.Close(); err != nil {
		t.Fatalf("close rw failed: %v", err)
	}

	ro, err := OpenReadOnly(ctx, legacyPath)
	if err != nil {
		t.Fatalf("OpenReadOnly on legacy v2 DB failed: %v", err)
	}
	defer ro.Close()

	ver, err := ro.SchemaVersion(ctx)
	if err != nil || ver != 2 {
		t.Fatalf("legacy SchemaVersion = (%d, %v), want 2", ver, err)
	}
	batches, err := ro.ListActionBatches(ctx, 5)
	if err != nil {
		t.Fatalf("ListActionBatches on legacy v2 ReadOnly DB failed: %v", err)
	}
	if len(batches) != 0 {
		t.Fatalf("expected empty batches on legacy v2 DB, got %+v", batches)
	}
	tasks, err := ro.QueryTasks(ctx, TaskFilter{View: domain.ViewAll, Timezone: "UTC"})
	if err != nil || len(tasks) != 1 {
		t.Fatalf("expected 1 task on legacy v2 ReadOnly DB, got (%d, %v)", len(tasks), err)
	}
}
