package store

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/futuretea/tickgo/internal/domain"
	serverstore "github.com/futuretea/tickgo/internal/server/store"
	"github.com/futuretea/tickgo/internal/syncproto"
)

func TestTimeBlockValidationAndLifecycle(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer st.Close()

	// Reject duration without startAtMs.
	if _, err := st.CreateTaskWithInput(ctx, TaskCreateInput{Title: "Invalid", DurationMin: 30}); err == nil {
		t.Fatal("expected durationMin without startAtMs to fail")
	}

	// Reject out-of-range duration.
	startMs := time.Date(2026, 12, 28, 9, 30, 0, 0, time.UTC).UnixMilli()
	if _, err := st.CreateTaskWithInput(ctx, TaskCreateInput{Title: "Too short", StartAtMs: &startMs, DurationMin: 10}); err == nil {
		t.Fatal("expected durationMin < 15 to fail")
	}
	if _, err := st.CreateTaskWithInput(ctx, TaskCreateInput{Title: "Too long", StartAtMs: &startMs, DurationMin: 800}); err == nil {
		t.Fatal("expected durationMin > 720 to fail")
	}

	// Creating with startAtMs auto-derives default duration (60m) and dueAtMs = end of block.
	created, err := st.CreateTaskWithInput(ctx, TaskCreateInput{
		Title:     "Deep work block",
		StartAtMs: &startMs,
	})
	if err != nil {
		t.Fatalf("CreateTaskWithInput failed: %v", err)
	}
	wantEnd := startMs + 60*60_000
	if created.StartAtMs == nil || *created.StartAtMs != startMs || created.DurationMin != 60 {
		t.Fatalf("unexpected time block on create: start=%v dur=%d", created.StartAtMs, created.DurationMin)
	}
	if created.DueAtMs == nil || *created.DueAtMs != wantEnd || created.DueAllDay {
		t.Fatalf("unexpected derived due on create: due=%v allDay=%v", created.DueAtMs, created.DueAllDay)
	}

	// Updating duration recalculates dueAtMs.
	dur90 := 90
	updated, err := st.UpdateTask(ctx, created.ID, TaskUpdateInput{DurationMin: &dur90})
	if err != nil {
		t.Fatalf("UpdateTask duration failed: %v", err)
	}
	if updated.DurationMin != 90 || updated.DueAtMs == nil || *updated.DueAtMs != startMs+90*60_000 {
		t.Fatalf("unexpected updated time block: %+v", updated)
	}

	// Switching to all-day clears time block while preserving date.
	allDay := true
	dueEnd := time.Date(2026, 12, 28, 23, 59, 59, 999, time.UTC).UnixMilli()
	demoted, err := st.UpdateTask(ctx, created.ID, TaskUpdateInput{DueAtMs: &dueEnd, DueAllDay: &allDay})
	if err != nil {
		t.Fatalf("UpdateTask to all-day failed: %v", err)
	}
	if demoted.StartAtMs != nil || demoted.DurationMin != 0 || !demoted.DueAllDay {
		t.Fatalf("expected all-day task with cleared time block, got %+v", demoted)
	}

	// Re-applying time block then ClearDue clears both due and time block.
	if _, err := st.UpdateTask(ctx, created.ID, TaskUpdateInput{StartAtMs: &startMs, DurationMin: &dur90}); err != nil {
		t.Fatalf("re-schedule time block failed: %v", err)
	}
	cleared, err := st.UpdateTask(ctx, created.ID, TaskUpdateInput{ClearDue: true})
	if err != nil {
		t.Fatalf("ClearDue failed: %v", err)
	}
	if cleared.DueAtMs != nil || cleared.StartAtMs != nil || cleared.DurationMin != 0 {
		t.Fatalf("expected ClearDue to clear both due and time block, got %+v", cleared)
	}

	// Midnight-ending block (23:00 + 60m UTC) caps DueAtMs at 23:59:59.999 so ViewToday includes it.
	lateStart := time.Date(2026, 12, 28, 23, 0, 0, 0, time.UTC).UnixMilli()
	lateTask, err := st.CreateTaskWithInput(ctx, TaskCreateInput{
		Title:       "Late night block",
		DueTZ:       "UTC",
		StartAtMs:   &lateStart,
		DurationMin: 60,
	})
	if err != nil {
		t.Fatalf("CreateTask late block failed: %v", err)
	}
	wantDayEnd := time.Date(2026, 12, 28, 23, 59, 59, 999_000_000, time.UTC).UnixMilli()
	if lateTask.DueAtMs == nil || *lateTask.DueAtMs != wantDayEnd {
		t.Fatalf("expected midnight-ending block DueAtMs capped at %d, got %v", wantDayEnd, lateTask.DueAtMs)
	}
	todayViews, err := st.QueryTasks(ctx, TaskFilter{
		View:     domain.ViewToday,
		NowMs:    time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC).UnixMilli(),
		Timezone: "UTC",
	})
	if err != nil || len(todayViews) != 1 || todayViews[0].ID != lateTask.ID {
		t.Fatalf("expected ViewToday to include midnight-ending block, got (%+v, %v)", todayViews, err)
	}

	// Updating an all-day task with StartAtMs + DueAtMs (and even DueAllDay=true) MUST force DueAllDay=false.
	allDayTask, err := st.CreateTaskWithInput(ctx, TaskCreateInput{Title: "All day", DueAtMs: &dueEnd, DueAllDay: true})
	if err != nil {
		t.Fatalf("create allDayTask failed: %v", err)
	}
	explicitDue := startMs + 60*60_000
	promoted, err := st.UpdateTask(ctx, allDayTask.ID, TaskUpdateInput{StartAtMs: &startMs, DueAtMs: &explicitDue, DueAllDay: &allDay})
	if err != nil || promoted.DueAllDay || promoted.StartAtMs == nil {
		t.Fatalf("expected StartAtMs update to force DueAllDay=false, got (%+v, %v)", promoted, err)
	}

	// Rescheduling DueAtMs alone (non-all-day) clears stale StartAtMs/DurationMin in UpdateTask and batch update_task.
	nextDayDue := time.Date(2026, 12, 29, 15, 0, 0, 0, time.UTC).UnixMilli()
	dueOnly, err := st.UpdateTask(ctx, promoted.ID, TaskUpdateInput{DueAtMs: &nextDayDue})
	if err != nil || dueOnly.StartAtMs != nil || dueOnly.DurationMin != 0 {
		t.Fatalf("expected due-only UpdateTask to clear stale time block, got (%+v, %v)", dueOnly, err)
	}
	if _, err := st.UpdateTask(ctx, promoted.ID, TaskUpdateInput{StartAtMs: &startMs}); err != nil {
		t.Fatalf("re-apply time block failed: %v", err)
	}
	batchDue := "2026-12-30 16:00"
	if _, err := st.ApplyActionBatch(ctx, ActionBatchInput{
		Summary:  "Reschedule due",
		Timezone: "UTC",
		Ops:      []ActionOp{{Op: OpUpdateTask, TaskID: promoted.ID, DueDate: &batchDue}},
	}); err != nil {
		t.Fatalf("batch update_task due failed: %v", err)
	}
	afterBatch, err := st.GetTaskDetail(ctx, promoted.ID)
	if err != nil || afterBatch.StartAtMs != nil || afterBatch.DurationMin != 0 {
		t.Fatalf("expected batch non-all-day due reschedule to clear stale time block, got (%+v, %v)", afterBatch, err)
	}
}

func TestTimeBlockQuickAddAndRecurrence(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer st.Close()

	slotStart := time.Date(2026, 12, 29, 14, 0, 0, 0, time.UTC).UnixMilli()
	qa, err := st.QuickAddTask(ctx, QuickAddInput{
		RawText:            "Design review !高 #eng",
		NowMs:              time.Date(2026, 12, 28, 8, 0, 0, 0, time.UTC).UnixMilli(),
		Timezone:           "UTC",
		DefaultStartAtMs:   &slotStart,
		DefaultDurationMin: 45,
	})
	if err != nil {
		t.Fatalf("QuickAddTask with default slot failed: %v", err)
	}
	if qa.StartAtMs == nil || *qa.StartAtMs != slotStart || qa.DurationMin != 45 || qa.DueAllDay {
		t.Fatalf("unexpected quickadd time block: %+v", qa)
	}

	// Inline date token overrides default time-block slot cleanly.
	qaInline, err := st.QuickAddTask(ctx, QuickAddInput{
		RawText:            "明天 提交周报",
		NowMs:              time.Date(2026, 12, 28, 8, 0, 0, 0, time.UTC).UnixMilli(),
		Timezone:           "UTC",
		DefaultStartAtMs:   &slotStart,
		DefaultDurationMin: 45,
	})
	if err != nil {
		t.Fatalf("QuickAddTask with inline override failed: %v", err)
	}
	if qaInline.StartAtMs != nil || qaInline.DurationMin != 0 || !qaInline.DueAllDay {
		t.Fatalf("expected inline date to override default slot, got %+v", qaInline)
	}

	// Recurring time-blocked task shifts StartAtMs and preserves DurationMin on completion.
	ruleStr, _ := (&domain.Recurrence{Freq: domain.FreqDaily, Interval: 1}).Encode()
	if _, err := st.UpdateTask(ctx, qa.ID, TaskUpdateInput{RecurrenceRule: &ruleStr}); err != nil {
		t.Fatalf("set recurrence failed: %v", err)
	}
	res, err := st.ToggleTaskComplete(ctx, qa.ID, "UTC")
	if err != nil || res.SpawnedTask == nil {
		t.Fatalf("ToggleTaskComplete recurring failed: (%+v, %v)", res, err)
	}
	wantNextStart := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC).UnixMilli()
	if res.SpawnedTask.StartAtMs == nil || *res.SpawnedTask.StartAtMs != wantNextStart || res.SpawnedTask.DurationMin != 45 {
		t.Fatalf("spawned time block = (start=%v, dur=%d), want (%d, 45)", res.SpawnedTask.StartAtMs, res.SpawnedTask.DurationMin, wantNextStart)
	}
}

func TestTimeBlockSyncBidirectionalCompatibilityAndLegacyV3Migration(t *testing.T) {
	ctx := context.Background()

	// 1. Bidirectional sync round-trip through server store + legacy payload without startAtMs/durationMin.
	srv, err := serverstore.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("server Open failed: %v", err)
	}
	defer srv.Close()
	user, err := srv.CreateUser(ctx, "tb@example.com", "hash")
	if err != nil {
		t.Fatalf("server CreateUser failed: %v", err)
	}

	clientA, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("clientA Open failed: %v", err)
	}
	defer clientA.Close()

	clientB, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("clientB Open failed: %v", err)
	}
	defer clientB.Close()

	startMs := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC).UnixMilli()
	created, err := clientA.CreateTaskWithInput(ctx, TaskCreateInput{
		Title:       "Synced time block",
		StartAtMs:   &startMs,
		DurationMin: 90,
	})
	if err != nil {
		t.Fatalf("clientA CreateTask failed: %v", err)
	}
	outbox, err := clientA.ReadOutbox(ctx, 10)
	if err != nil || len(outbox) != 1 {
		t.Fatalf("ReadOutbox = (%d, %v), want 1", len(outbox), err)
	}
	if _, err := srv.ApplyPush(ctx, user.ID, outbox); err != nil {
		t.Fatalf("server ApplyPush failed: %v", err)
	}

	// Simulate an older client pushing a task JSON payload without startAtMs/durationMin.
	legacyPayload := json.RawMessage(`{"id":"legacy-task-1","title":"From old client","status":"todo","priority":1,"dueAllDay":true,"sortOrder":1,"createdAtMs":1000,"updatedAtMs":2000,"updatedByDevice":"old-dev"}`)
	if _, err := srv.ApplyPush(ctx, user.ID, []syncproto.ChangeRecord{{
		EntityType:      syncproto.EntityTask,
		EntityID:        "legacy-task-1",
		UpdatedAtMs:     2000,
		UpdatedByDevice: "old-dev",
		Payload:         legacyPayload,
	}}); err != nil {
		t.Fatalf("server ApplyPush legacy payload failed: %v", err)
	}

	pull, err := srv.PullChanges(ctx, user.ID, 0, 50, true)
	if err != nil || len(pull.Changes) != 2 {
		t.Fatalf("PullChanges = (%d, %v), want 2", len(pull.Changes), err)
	}
	if _, err := clientB.ApplyRemoteChanges(ctx, pull.Changes, pull.NextSeq, 3000, true); err != nil {
		t.Fatalf("clientB ApplyRemoteChanges failed: %v", err)
	}

	tbDetail, err := clientB.GetTaskDetail(ctx, created.ID)
	if err != nil {
		t.Fatalf("GetTaskDetail synced time block failed: %v", err)
	}
	if tbDetail.StartAtMs == nil || *tbDetail.StartAtMs != startMs || tbDetail.DurationMin != 90 {
		t.Fatalf("synced time block mismatch: %+v", tbDetail)
	}

	legacyDetail, err := clientB.GetTaskDetail(ctx, "legacy-task-1")
	if err != nil {
		t.Fatalf("GetTaskDetail legacy task failed: %v", err)
	}
	if legacyDetail.StartAtMs != nil || legacyDetail.DurationMin != 0 || legacyDetail.Title != "From old client" {
		t.Fatalf("unexpected legacy task decode: %+v", legacyDetail)
	}

	// Remote payloads with non-positive startAtMs clear time block; valid startAtMs with missing dueAtMs normalizes due.
	badRemote := []syncproto.ChangeRecord{
		{
			EntityType: syncproto.EntityTask, EntityID: "remote-neg-tb", UpdatedAtMs: 2500, UpdatedByDevice: "other",
			Payload: json.RawMessage(`{"id":"remote-neg-tb","title":"NegStart","status":"todo","priority":0,"startAtMs":-5,"durationMin":60,"dueAllDay":true,"sortOrder":1,"createdAtMs":1000}`),
		},
		{
			EntityType: syncproto.EntityTask, EntityID: "remote-nodue-tb", UpdatedAtMs: 2500, UpdatedByDevice: "other",
			Payload: json.RawMessage(`{"id":"remote-nodue-tb","title":"NoDueTB","status":"todo","priority":0,"startAtMs":1798452000000,"durationMin":60,"dueAllDay":true,"dueTz":"UTC","sortOrder":1,"createdAtMs":1000}`),
		},
	}
	if _, err := clientB.ApplyRemoteChanges(ctx, badRemote, pull.NextSeq+1, 3500, false); err != nil {
		t.Fatalf("ApplyRemoteChanges normalization test failed: %v", err)
	}
	negDetail, err := clientB.GetTaskDetail(ctx, "remote-neg-tb")
	if err != nil || negDetail.StartAtMs != nil || negDetail.DurationMin != 0 {
		t.Fatalf("expected non-positive remote startAtMs cleared, got (%+v, %v)", negDetail, err)
	}
	noDueDetail, err := clientB.GetTaskDetail(ctx, "remote-nodue-tb")
	if err != nil || noDueDetail.DueAllDay || noDueDetail.DueAtMs == nil {
		t.Fatalf("expected remote time block to normalize dueAllDay=false & dueAtMs, got (%+v, %v)", noDueDetail, err)
	}

	// 2. Smooth v3 -> v4 schema migration + ReadOnly compatibility on unmigrated v3 DB.
	dbPath := filepath.Join(t.TempDir(), "legacy-v3.db")
	stV3, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open v3 prep failed: %v", err)
	}
	if _, err := stV3.CreateTask(ctx, "Pre-v4 task"); err != nil {
		t.Fatalf("CreateTask failed: %v", err)
	}
	// Roll back migration 4 to simulate an existing v3 user database on disk.
	if _, err := stV3.db.Execute(ctx, "DROP INDEX IF EXISTS idx_tasks_start"); err != nil {
		t.Fatalf("drop index failed: %v", err)
	}
	if _, err := stV3.db.Execute(ctx, "ALTER TABLE tasks DROP COLUMN start_at_ms"); err != nil {
		t.Fatalf("drop start_at_ms failed: %v", err)
	}
	if _, err := stV3.db.Execute(ctx, "ALTER TABLE tasks DROP COLUMN duration_min"); err != nil {
		t.Fatalf("drop duration_min failed: %v", err)
	}
	if _, err := stV3.db.Execute(ctx, "DELETE FROM schema_migrations WHERE version >= 4"); err != nil {
		t.Fatalf("delete migration 4 failed: %v", err)
	}
	_ = stV3.Close()

	// ReadOnly open on unmigrated v3 DB succeeds cleanly without adding columns.
	ro, err := OpenReadOnly(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenReadOnly v3 failed: %v", err)
	}
	roTasks, err := ro.QueryTasks(ctx, TaskFilter{View: domain.ViewAll})
	if err != nil || len(roTasks) != 1 || roTasks[0].StartAtMs != nil {
		t.Fatalf("ReadOnly v3 QueryTasks = (%+v, %v)", roTasks, err)
	}
	if _, err := ro.GetTaskDetail(ctx, roTasks[0].ID); err != nil {
		t.Fatalf("ReadOnly v3 GetTaskDetail failed: %v", err)
	}
	_ = ro.Close()

	// Reopening read-write applies migration 4 smoothly and supports writing time blocks.
	migrated, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("reopen to migrate v3 -> v4 failed: %v", err)
	}
	defer migrated.Close()
	ver, err := migrated.SchemaVersion(ctx)
	if err != nil || ver != CurrentSchemaVersion {
		t.Fatalf("migrated SchemaVersion = (%d, %v), want %d", ver, err, CurrentSchemaVersion)
	}
	if _, err := migrated.UpdateTask(ctx, roTasks[0].ID, TaskUpdateInput{StartAtMs: &startMs}); err != nil {
		t.Fatalf("updating time block after v3->v4 migration failed: %v", err)
	}
}

func TestBatchDateOnlyReschedulePreservesTimeBlockAndUndo(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer st.Close()

	origStart := time.Date(2026, 12, 28, 9, 30, 0, 0, time.UTC).UnixMilli()
	created, err := st.CreateTaskWithInput(ctx, TaskCreateInput{
		Title:       "Morning deep work",
		DueTZ:       "UTC",
		StartAtMs:   &origStart,
		DurationMin: 90,
	})
	if err != nil {
		t.Fatalf("CreateTaskWithInput failed: %v", err)
	}

	// Date-only batch update (dueAllDay omitted) MUST shift time block to target date preserving clock & duration.
	dateOnly := "2026-12-30"
	batchRes, err := st.ApplyActionBatch(ctx, ActionBatchInput{
		Summary:  "Shift task to Dec 30",
		Timezone: "UTC",
		Ops:      []ActionOp{{Op: OpUpdateTask, TaskID: created.ID, DueDate: &dateOnly}},
	})
	if err != nil {
		t.Fatalf("date-only batch update failed: %v", err)
	}
	shifted, err := st.GetTaskDetail(ctx, created.ID)
	if err != nil {
		t.Fatalf("GetTaskDetail failed: %v", err)
	}
	wantShiftedStart := time.Date(2026, 12, 30, 9, 30, 0, 0, time.UTC).UnixMilli()
	wantShiftedDue := wantShiftedStart + 90*60_000
	if shifted.StartAtMs == nil || *shifted.StartAtMs != wantShiftedStart || shifted.DurationMin != 90 || shifted.DueAllDay {
		t.Fatalf("expected date-only batch update to shift time block to %d (90m), got start=%v dur=%d allDay=%v",
			wantShiftedStart, shifted.StartAtMs, shifted.DurationMin, shifted.DueAllDay)
	}
	if shifted.DueAtMs == nil || *shifted.DueAtMs != wantShiftedDue {
		t.Fatalf("expected shifted DueAtMs=%d, got %v", wantShiftedDue, shifted.DueAtMs)
	}

	// Undo MUST restore original startAtMs and durationMin cleanly.
	if _, err := st.UndoActionBatch(ctx, batchRes.BatchID, false); err != nil {
		t.Fatalf("UndoActionBatch failed: %v", err)
	}
	restored, err := st.GetTaskDetail(ctx, created.ID)
	if err != nil {
		t.Fatalf("GetTaskDetail after undo failed: %v", err)
	}
	if restored.StartAtMs == nil || *restored.StartAtMs != origStart || restored.DurationMin != 90 || restored.DueAllDay {
		t.Fatalf("expected undo to restore original time block, got %+v", restored)
	}

	// Explicit dueAllDay=true with date-only MUST demote and clear time block.
	allDayTrue := true
	if _, err := st.ApplyActionBatch(ctx, ActionBatchInput{
		Summary:  "Demote to all-day",
		Timezone: "UTC",
		Ops:      []ActionOp{{Op: OpUpdateTask, TaskID: created.ID, DueDate: &dateOnly, DueAllDay: &allDayTrue}},
	}); err != nil {
		t.Fatalf("explicit all-day batch update failed: %v", err)
	}
	demoted, err := st.GetTaskDetail(ctx, created.ID)
	if err != nil {
		t.Fatalf("GetTaskDetail after demote failed: %v", err)
	}
	if demoted.StartAtMs != nil || demoted.DurationMin != 0 || !demoted.DueAllDay {
		t.Fatalf("expected explicit dueAllDay=true to clear time block, got %+v", demoted)
	}
}
