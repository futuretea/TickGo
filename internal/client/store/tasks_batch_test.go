package store

import (
	"context"
	"testing"
	"time"

	"github.com/futuretea/tickgo/internal/domain"
	"github.com/futuretea/tickgo/internal/syncproto"
)

func TestBatchUpdateTasksAtomicAndSkipNonTodo(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer st.Close()

	yesterday := time.Date(2026, 6, 14, 23, 59, 59, 0, time.UTC).UnixMilli()
	today := time.Date(2026, 6, 15, 23, 59, 59, 0, time.UTC).UnixMilli()

	t1, err := st.CreateTaskWithInput(ctx, TaskCreateInput{
		Title: "逾期任务一", DueAtMs: &yesterday, DueAllDay: true,
	})
	if err != nil {
		t.Fatalf("create t1: %v", err)
	}
	t2, err := st.CreateTaskWithInput(ctx, TaskCreateInput{
		Title: "逾期任务二", DueAtMs: &yesterday, DueAllDay: true,
	})
	if err != nil {
		t.Fatalf("create t2: %v", err)
	}
	t3, err := st.CreateTaskWithInput(ctx, TaskCreateInput{
		Title: "已被软删任务", DueAtMs: &yesterday, DueAllDay: true,
	})
	if err != nil {
		t.Fatalf("create t3: %v", err)
	}

	// Simulate concurrent completion on t2 and soft-deletion on t3.
	if _, err := st.ToggleTaskComplete(ctx, t2.ID, "UTC"); err != nil {
		t.Fatalf("complete t2: %v", err)
	}
	if err := st.DeleteTask(ctx, t3.ID); err != nil {
		t.Fatalf("delete t3: %v", err)
	}

	allDay := true
	newTitle := "顺延后的任务一"
	res, err := st.BatchUpdateTasks(ctx, []BatchTaskPatch{
		{ID: t1.ID, RequireTodo: true, Patch: TaskUpdateInput{Title: &newTitle, DueAtMs: &today, DueAllDay: &allDay}},
		{ID: t2.ID, RequireTodo: true, Patch: TaskUpdateInput{DueAtMs: &today, DueAllDay: &allDay}},
		{ID: t3.ID, RequireTodo: true, Patch: TaskUpdateInput{DueAtMs: &today, DueAllDay: &allDay}},
	})
	if err != nil {
		t.Fatalf("BatchUpdateTasks failed: %v", err)
	}
	if len(res.Updated) != 1 || res.Updated[0].ID != t1.ID {
		t.Fatalf("expected only t1 updated, got %+v", res.Updated)
	}
	if res.Updated[0].DueAtMs == nil || *res.Updated[0].DueAtMs != today {
		t.Fatalf("expected t1 due=%d, got %+v", today, res.Updated[0].DueAtMs)
	}
	if res.Updated[0].UpdatedAtMs <= t1.UpdatedAtMs {
		t.Fatalf("expected monotonic updatedAtMs > %d, got %d", t1.UpdatedAtMs, res.Updated[0].UpdatedAtMs)
	}
	if len(res.SkippedIDs) != 2 || res.SkippedIDs[0] != t2.ID || res.SkippedIDs[1] != t3.ID {
		t.Fatalf("expected skipped [t2, t3], got %+v", res.SkippedIDs)
	}

	// Done task t2 must remain done and untouched.
	d2, err := st.GetTaskDetail(ctx, t2.ID)
	if err != nil {
		t.Fatalf("GetTaskDetail t2: %v", err)
	}
	if d2.Status != domain.StatusDone || d2.DueAtMs == nil || *d2.DueAtMs != yesterday {
		t.Fatalf("expected t2 to stay done with old due, got %+v", d2)
	}

	// FTS must be updated for t1.
	matches, err := st.QueryTasks(ctx, TaskFilter{View: domain.ViewAll, SearchQuery: "顺延后的任务一"})
	if err != nil || len(matches) != 1 || matches[0].ID != t1.ID {
		t.Fatalf("expected FTS match for updated t1, got (%+v, %v)", matches, err)
	}

	// Outbox must contain updated t1, and ai_action_batches must remain empty.
	outbox, err := st.ReadOutbox(ctx, 100)
	if err != nil {
		t.Fatalf("ReadOutbox: %v", err)
	}
	foundOutbox := false
	for _, entry := range outbox {
		if entry.EntityType == syncproto.EntityTask && entry.EntityID == t1.ID && entry.UpdatedAtMs == res.Updated[0].UpdatedAtMs {
			foundOutbox = true
			break
		}
	}
	if !foundOutbox {
		t.Fatalf("expected outbox entry for updated t1 at %d", res.Updated[0].UpdatedAtMs)
	}
	batches, err := st.ListActionBatches(ctx, 10)
	if err != nil {
		t.Fatalf("ListActionBatches: %v", err)
	}
	if len(batches) != 0 {
		t.Fatalf("expected UI batch update not to pollute ai_action_batches, got %d", len(batches))
	}

	// Validation error on second patch must roll back the entire batch (zero partial writes).
	badDuration := 5 // below min 15m
	startMs := time.Date(2026, 6, 16, 10, 0, 0, 0, time.UTC).UnixMilli()
	nextDay := time.Date(2026, 6, 16, 23, 59, 59, 0, time.UTC).UnixMilli()
	t4, err := st.CreateTaskWithInput(ctx, TaskCreateInput{Title: "第二条待回滚", DueAtMs: &yesterday, DueAllDay: true})
	if err != nil {
		t.Fatalf("create t4: %v", err)
	}
	if _, err := st.BatchUpdateTasks(ctx, []BatchTaskPatch{
		{ID: t1.ID, RequireTodo: true, Patch: TaskUpdateInput{DueAtMs: &nextDay, DueAllDay: &allDay}},
		{ID: t4.ID, RequireTodo: true, Patch: TaskUpdateInput{StartAtMs: &startMs, DurationMin: &badDuration}},
	}); err == nil {
		t.Fatalf("expected invalid time block patch to fail batch")
	}
	d1After, err := st.GetTaskDetail(ctx, t1.ID)
	if err != nil {
		t.Fatalf("GetTaskDetail t1 after rollback: %v", err)
	}
	if d1After.DueAtMs == nil || *d1After.DueAtMs != today {
		t.Fatalf("expected t1 due to stay rolled back at %d, got %+v", today, d1After.DueAtMs)
	}
}

func TestBatchUpdateTasksVersionConflictSkipsModified(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer st.Close()

	yesterday := time.Date(2026, 6, 14, 23, 59, 59, 0, time.UTC).UnixMilli()
	today := time.Date(2026, 6, 15, 23, 59, 59, 0, time.UTC).UnixMilli()
	allDay := true

	t1, err := st.CreateTaskWithInput(ctx, TaskCreateInput{Title: "任务一", DueAtMs: &yesterday, DueAllDay: true})
	if err != nil {
		t.Fatalf("create t1: %v", err)
	}
	t2, err := st.CreateTaskWithInput(ctx, TaskCreateInput{Title: "任务二", DueAtMs: &yesterday, DueAllDay: true})
	if err != nil {
		t.Fatalf("create t2: %v", err)
	}

	postponed, err := st.BatchUpdateTasks(ctx, []BatchTaskPatch{
		{ID: t1.ID, RequireTodo: true, Patch: TaskUpdateInput{DueAtMs: &today, DueAllDay: &allDay}},
		{ID: t2.ID, RequireTodo: true, Patch: TaskUpdateInput{DueAtMs: &today, DueAllDay: &allDay}},
	})
	if err != nil || len(postponed.Updated) != 2 {
		t.Fatalf("postpone batch failed: %+v, %v", postponed, err)
	}

	// User manually edits t2 after postpone, advancing updatedAtMs.
	editedTitle := "用户已改标题"
	if _, err := st.UpdateTask(ctx, t2.ID, TaskUpdateInput{Title: &editedTitle}); err != nil {
		t.Fatalf("manual edit t2: %v", err)
	}

	// Undo carries ExpectedUpdatedAtMs from postpone result: t1 reverts, t2 skips safely.
	stamp1 := postponed.Updated[0].UpdatedAtMs
	stamp2 := postponed.Updated[1].UpdatedAtMs
	undone, err := st.BatchUpdateTasks(ctx, []BatchTaskPatch{
		{ID: t1.ID, ExpectedUpdatedAtMs: &stamp1, Patch: TaskUpdateInput{DueAtMs: &yesterday, DueAllDay: &allDay}},
		{ID: t2.ID, ExpectedUpdatedAtMs: &stamp2, Patch: TaskUpdateInput{DueAtMs: &yesterday, DueAllDay: &allDay}},
	})
	if err != nil {
		t.Fatalf("undo batch failed: %v", err)
	}
	if len(undone.Updated) != 1 || undone.Updated[0].ID != t1.ID {
		t.Fatalf("expected only t1 reverted, got %+v", undone.Updated)
	}
	if len(undone.SkippedIDs) != 1 || undone.SkippedIDs[0] != t2.ID {
		t.Fatalf("expected modified t2 skipped, got %+v", undone.SkippedIDs)
	}

	d1, err := st.GetTaskDetail(ctx, t1.ID)
	if err != nil || d1.DueAtMs == nil || *d1.DueAtMs != yesterday {
		t.Fatalf("expected t1 due restored to yesterday, got %+v (%v)", d1, err)
	}
	d2, err := st.GetTaskDetail(ctx, t2.ID)
	if err != nil || d2.Title != editedTitle || d2.DueAtMs == nil || *d2.DueAtMs != today {
		t.Fatalf("expected t2 manual edit preserved, got %+v (%v)", d2, err)
	}
}

func TestBatchUpdateTasksEmptySlice(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer st.Close()

	res, err := st.BatchUpdateTasks(ctx, nil)
	if err != nil {
		t.Fatalf("empty batch failed: %v", err)
	}
	if res.Updated == nil || res.SkippedIDs == nil || len(res.Updated) != 0 || len(res.SkippedIDs) != 0 {
		t.Fatalf("expected non-nil empty slices, got %+v", res)
	}
}
