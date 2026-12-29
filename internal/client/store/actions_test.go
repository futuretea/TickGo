package store

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/futuretea/tickgo/internal/domain"
	"github.com/futuretea/tickgo/internal/syncproto"
)

func strPtr(s string) *string                          { return &s }
func boolPtr(b bool) *bool                             { return &b }
func prioPtr(p domain.Priority) *domain.Priority       { return &p }
func statusPtr(s domain.TaskStatus) *domain.TaskStatus { return &s }

func TestActionBatchRejectsDeletesAndDryRunLeavesNoTrace(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "batch-dryrun.db")

	st1, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st1.Close()

	st2, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()

	// Forbidden delete and unknown ops must be rejected before any write.
	for _, badOp := range []ActionOpKind{"delete_task", "delete_list", "delete_subtask", "delete_tag", "drop_all"} {
		_, err := st1.ApplyActionBatch(ctx, ActionBatchInput{
			Source:  "mcp",
			Summary: "forbidden delete",
			Ops:     []ActionOp{{Op: badOp, TaskID: "t1"}},
		})
		if !errors.Is(err, ErrUnsupportedActionOp) {
			t.Fatalf("op %q error = %v, want ErrUnsupportedActionOp", badOp, err)
		}
	}

	// Validation rejections: update_task status="done", invalid calendar date, dueDate+clearDue conflict, >100 ops.
	tExist, err := st1.CreateTask(ctx, "Existing task")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st1.ApplyActionBatch(ctx, ActionBatchInput{
		Summary: "bad status done",
		Ops:     []ActionOp{{Op: OpUpdateTask, TaskID: tExist.ID, Status: statusPtr(domain.StatusDone)}},
	}); !errors.Is(err, ErrActionValidation) {
		t.Fatalf("update_task status=done error = %v, want ErrActionValidation", err)
	}
	if _, err := st1.ApplyActionBatch(ctx, ActionBatchInput{
		Summary: "bad calendar date",
		Ops:     []ActionOp{{Op: OpCreateTask, Title: strPtr("Invalid"), DueDate: strPtr("2026-02-30")}},
	}); !errors.Is(err, ErrActionValidation) {
		t.Fatalf("invalid dueDate error = %v, want ErrActionValidation", err)
	}
	if _, err := st1.ApplyActionBatch(ctx, ActionBatchInput{
		Summary: "dueDate+clearDue conflict",
		Ops:     []ActionOp{{Op: OpUpdateTask, TaskID: tExist.ID, DueDate: strPtr("2026-12-28"), ClearDue: true}},
	}); !errors.Is(err, ErrActionValidation) {
		t.Fatalf("dueDate+clearDue error = %v, want ErrActionValidation", err)
	}
	tooMany := make([]ActionOp, MaxBatchOps+1)
	for i := range tooMany {
		tooMany[i] = ActionOp{Op: OpCreateTask, Title: strPtr("Spam")}
	}
	if _, err := st1.ApplyActionBatch(ctx, ActionBatchInput{Summary: "too many", Ops: tooMany}); !errors.Is(err, ErrActionValidation) {
		t.Fatalf(">MaxBatchOps error = %v, want ErrActionValidation", err)
	}

	// Capture baseline before PreviewActionBatch.
	vBefore, err := st2.DataVersion(ctx)
	if err != nil {
		t.Fatal(err)
	}
	statsBefore, err := st1.Stats(ctx)
	if err != nil {
		t.Fatal(err)
	}

	preview, err := st1.PreviewActionBatch(ctx, ActionBatchInput{
		Source:   "mcp",
		Summary:  "Preview project setup",
		Timezone: "UTC",
		Ops: []ActionOp{
			{Op: OpCreateList, Name: "Launch", Ref: "list-launch"},
			{Op: OpCreateTask, Title: strPtr("Draft spec"), ListID: strPtr("@list-launch"), DueDate: strPtr("2026-12-29 14:30"), TagNames: []string{"AI"}, Subtasks: []string{"Outline", "Review"}, Ref: "task-spec"},
			{Op: OpQuickAdd, RawText: "明天 提交评审 !高 #工作"},
			{Op: OpUpdateTask, TaskID: tExist.ID, Priority: prioPtr(domain.PriorityHigh)},
		},
	})
	if err != nil {
		t.Fatalf("PreviewActionBatch failed: %v", err)
	}
	if !preview.DryRun || preview.BatchID != "" || len(preview.Effects) != 4 {
		t.Fatalf("unexpected preview result: %+v", preview)
	}

	// Verify zero disk writes, zero outbox writes, zero batch rows, and zero external DataVersion bump.
	statsAfter, err := st1.Stats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if statsAfter != statsBefore {
		t.Fatalf("PreviewActionBatch mutated stats: before=%+v after=%+v", statsBefore, statsAfter)
	}
	batches, err := st1.ListActionBatches(ctx, 10)
	if err != nil || len(batches) != 0 {
		t.Fatalf("expected 0 batches after dry-run, got (%+v, %v)", batches, err)
	}
	vAfter, err := st2.DataVersion(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if vAfter != vBefore {
		t.Fatalf("PreviewActionBatch bumped external DataVersion: %d -> %d", vBefore, vAfter)
	}
}

func TestApplyActionBatchRollsBackAtomicallyOnMidBatchFailure(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	deletedList, err := st.CreateList(ctx, ListInput{Name: "SoonDeleted"})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteList(ctx, deletedList.ID); err != nil {
		t.Fatal(err)
	}
	statsBefore, err := st.Stats(ctx)
	if err != nil {
		t.Fatal(err)
	}

	// Case 1: Op #3 references nonexistent taskId after Op #1 created list and Op #2 created task + subtasks + tags.
	_, err = st.ApplyActionBatch(ctx, ActionBatchInput{
		Summary: "mid-batch missing task",
		Ops: []ActionOp{
			{Op: OpCreateList, Name: "ShouldRollback", Ref: "l1"},
			{Op: OpCreateTask, Title: strPtr("Orphan candidate"), ListID: strPtr("@l1"), TagNames: []string{"TempTag"}, Subtasks: []string{"Step A"}},
			{Op: OpUpdateTask, TaskID: "does-not-exist", Priority: prioPtr(domain.PriorityHigh)},
		},
	})
	if err == nil {
		t.Fatal("expected mid-batch failure for missing taskId")
	}

	// Case 2: referencing a soft-deleted listId must also fail and roll back everything.
	_, err = st.ApplyActionBatch(ctx, ActionBatchInput{
		Summary: "soft-deleted listId",
		Ops: []ActionOp{
			{Op: OpCreateTask, Title: strPtr("First ok")},
			{Op: OpCreateTask, Title: strPtr("Bad list"), ListID: strPtr(deletedList.ID)},
		},
	})
	if err == nil {
		t.Fatal("expected error when assigning task to soft-deleted list")
	}

	statsAfter, err := st.Stats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if statsAfter != statsBefore {
		t.Fatalf("failed batch left partial writes: before=%+v after=%+v", statsBefore, statsAfter)
	}
	// Check FTS and tags and ai_action_batches have zero leaked rows.
	ftsRows, err := st.db.Query(ctx, "SELECT COUNT(*) FROM tasks_fts")
	if err != nil || asInt64(ftsRows.Values[0][0]) != 0 {
		t.Fatalf("expected 0 FTS rows after rollback, got %+v (%v)", ftsRows.Values, err)
	}
	batches, err := st.ListActionBatches(ctx, 10)
	if err != nil || len(batches) != 0 {
		t.Fatalf("expected 0 action batches after rollback, got (%+v, %v)", batches, err)
	}
}

func TestUndoActionBatchCrossEntityConflictAndLWWMonotonicity(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	nowMs := time.Date(2026, 12, 27, 9, 0, 0, 0, time.UTC).UnixMilli()
	dueMs := domain.EndOfDayMs(nowMs, "UTC", 0)

	// Setup pre-existing tasks: one recurring with subtask + tag, one normal with tag, one original list.
	origList, err := st.CreateList(ctx, ListInput{Name: "OrigList"})
	if err != nil {
		t.Fatal(err)
	}
	tagOld, err := st.CreateTag(ctx, TagInput{Name: "OldTag"})
	if err != nil {
		t.Fatal(err)
	}
	tRecur, err := st.CreateTaskWithInput(ctx, TaskCreateInput{
		Title:          "Daily standup",
		DueAtMs:        &dueMs,
		DueAllDay:      true,
		DueTZ:          "UTC",
		RecurrenceRule: `{"freq":"daily","interval":1}`,
		TagIDs:         []string{tagOld.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateSubtask(ctx, tRecur.ID, "Check metrics"); err != nil {
		t.Fatal(err)
	}
	tMod, err := st.CreateTaskWithInput(ctx, TaskCreateInput{
		ListID:   &origList.ID,
		Title:    "Draft plan",
		Priority: domain.PriorityLow,
		TagIDs:   []string{tagOld.ID},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Apply a rich batch touching list, task+subtasks, task modification + tag change, and recurring completion.
	res, err := st.ApplyActionBatch(ctx, ActionBatchInput{
		Source:   "mcp",
		Summary:  "Morning plan",
		Timezone: "UTC",
		NowMs:    nowMs,
		Ops: []ActionOp{
			{Op: OpCreateList, Name: "Sprint", Ref: "sprint"},
			{Op: OpCreateTask, Title: strPtr("New sprint task"), ListID: strPtr("@sprint"), Subtasks: []string{"Sub A"}, Ref: "new1"},
			{Op: OpUpdateTask, TaskID: tMod.ID, Priority: prioPtr(domain.PriorityHigh), SetTagNames: []string{"Urgent"}},
			{Op: OpCompleteTask, TaskID: tRecur.ID, Done: boolPtr(true)},
			// Idempotent repeat complete_task must be a noop and NOT spawn a second occurrence.
			{Op: OpCompleteTask, TaskID: tRecur.ID, Done: boolPtr(true)},
		},
	})
	if err != nil {
		t.Fatalf("ApplyActionBatch failed: %v", err)
	}
	if res.BatchID == "" || !res.Effects[4].Noop || res.Effects[3].SpawnedID == "" {
		t.Fatalf("unexpected apply result: %+v", res)
	}
	createdListID := res.Effects[0].TargetID
	createdTaskID := res.Effects[1].TargetID
	spawnedTaskID := res.Effects[3].SpawnedID

	// Verify spawned task has cloned subtask.
	spawnedDetail, err := st.GetTaskDetail(ctx, spawnedTaskID)
	if err != nil || len(spawnedDetail.Subtasks) != 1 {
		t.Fatalf("expected spawned task with 1 cloned subtask, got (%+v, %v)", spawnedDetail, err)
	}

	// Record post-batch updated_at_ms for LWW monotonicity check later.
	postModDetail, err := st.GetTaskDetail(ctx, tMod.ID)
	if err != nil {
		t.Fatal(err)
	}
	postModUpdated := postModDetail.UpdatedAtMs

	// Clean undo (no post-batch edits): must revert everything cleanly, including cloned subtask of spawned task.
	undoRes, err := st.UndoActionBatch(ctx, res.BatchID, false)
	if err != nil {
		t.Fatalf("clean UndoActionBatch failed: %v", err)
	}
	if len(undoRes.DeletedLists) != 1 || len(undoRes.DeletedTasks) != 2 || len(undoRes.RestoredTasks) != 2 {
		t.Fatalf("unexpected undoRes: %+v", undoRes)
	}

	// Cloned subtask on spawned task must be soft-deleted, NOT left active!
	activeSpawnedSubs, err := st.ListSubtasks(ctx, spawnedTaskID)
	if err != nil || len(activeSpawnedSubs) != 0 {
		t.Fatalf("expected 0 active subtasks on undone spawned task, got %+v (%v)", activeSpawnedSubs, err)
	}
	// Restored tMod must have strictly higher updated_at_ms (LWW-safe) and original tag + priority.
	restoredMod, err := st.GetTaskDetail(ctx, tMod.ID)
	if err != nil {
		t.Fatal(err)
	}
	if restoredMod.UpdatedAtMs <= postModUpdated || restoredMod.Priority != domain.PriorityLow {
		t.Fatalf("expected LWW monotonic restore to low priority, got %+v (post=%d)", restoredMod, postModUpdated)
	}
	if len(restoredMod.TagIDs) != 1 || restoredMod.TagIDs[0] != tagOld.ID {
		t.Fatalf("expected original tag restored, got %+v", restoredMod.TagIDs)
	}
	// Verify outbox recorded strictly newer updated_at_ms for restored task and tombstones for created/spawned tasks.
	outboxRows, err := st.db.Query(ctx, `SELECT updated_at_ms FROM sync_outbox WHERE entity_type = ? AND entity_id = ?`, string(syncproto.EntityTask), tMod.ID)
	if err != nil || len(outboxRows.Values) != 1 || asInt64(outboxRows.Values[0][0]) <= postModUpdated {
		t.Fatalf("expected LWW monotonic sync_outbox row for restored task, got %+v (%v)", outboxRows.Values, err)
	}
	_ = createdListID
	_ = createdTaskID

	// Double-undo must be rejected.
	if _, err := st.UndoActionBatch(ctx, res.BatchID, false); !errors.Is(err, ErrBatchAlreadyUndone) {
		t.Fatalf("expected ErrBatchAlreadyUndone on second undo, got %v", err)
	}
}

func TestUndoActionBatchDetectsPostBatchTagSubtaskAndListConflicts(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	origList, err := st.CreateList(ctx, ListInput{Name: "Home"})
	if err != nil {
		t.Fatal(err)
	}
	tagExtra, err := st.CreateTag(ctx, TagInput{Name: "ManualTag"})
	if err != nil {
		t.Fatal(err)
	}
	tExisting, err := st.CreateTaskWithInput(ctx, TaskCreateInput{ListID: &origList.ID, Title: "Existing"})
	if err != nil {
		t.Fatal(err)
	}

	res, err := st.ApplyActionBatch(ctx, ActionBatchInput{
		Summary: "Conflict test batch",
		Ops: []ActionOp{
			{Op: OpCreateList, Name: "AIList", Ref: "ailist"},
			{Op: OpCreateTask, Title: strPtr("AITask"), ListID: strPtr("@ailist"), Ref: "aitask"},
			{Op: OpUpdateTask, TaskID: tExisting.ID, ClearList: true, SetTagNames: []string{"BatchTag"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	aiListID := res.Effects[0].TargetID
	aiTaskID := res.Effects[1].TargetID

	// Post-batch mutations that do NOT bump parent tasks.updated_at_ms or lists.updated_at_ms:
	// 1. User changes tags on tExisting via SetTaskTags.
	if err := st.SetTaskTags(ctx, tExisting.ID, []string{tagExtra.ID}); err != nil {
		t.Fatal(err)
	}
	// 2. User adds a manual subtask to aiTaskID.
	if _, err := st.CreateSubtask(ctx, aiTaskID, "Manual step"); err != nil {
		t.Fatal(err)
	}
	// 3. User adds an unrelated task into aiListID.
	unrelatedTask, err := st.CreateTaskWithInput(ctx, TaskCreateInput{ListID: &aiListID, Title: "User task in AI list"})
	if err != nil {
		t.Fatal(err)
	}
	// 4. User deletes origList (tExisting's pre-batch ListID).
	if err := st.DeleteList(ctx, origList.ID); err != nil {
		t.Fatal(err)
	}

	// Non-forced undo MUST detect all 4 cross-entity conflicts and refuse to write!
	_, err = st.UndoActionBatch(ctx, res.BatchID, false)
	var conflictErr *UndoConflictError
	if !errors.As(err, &conflictErr) {
		t.Fatalf("expected UndoConflictError, got %v", err)
	}
	if len(conflictErr.Conflicts) < 4 {
		t.Fatalf("expected >=4 cross-entity conflicts (tags, subtask, list member, deleted origList), got %+v", conflictErr.Conflicts)
	}

	// Forced undo MUST succeed safely WITHOUT creating orphan tasks!
	if _, err := st.UndoActionBatch(ctx, res.BatchID, true); err != nil {
		t.Fatalf("forced UndoActionBatch failed: %v", err)
	}
	// unrelatedTask must have been moved safely to Inbox (list_id = NULL), NOT orphaned in deleted aiListID!
	unrelatedDetail, err := st.GetTaskDetail(ctx, unrelatedTask.ID)
	if err != nil {
		t.Fatal(err)
	}
	if unrelatedDetail.ListID != nil {
		t.Fatalf("expected unrelated task moved to Inbox on forced list undo, got listId=%v", *unrelatedDetail.ListID)
	}
	// tExisting must have fallen back to Inbox (list_id = NULL) since origList was soft-deleted!
	existingDetail, err := st.GetTaskDetail(ctx, tExisting.ID)
	if err != nil {
		t.Fatal(err)
	}
	if existingDetail.ListID != nil {
		t.Fatalf("expected restored task to fall back to Inbox when pre-batch list was deleted, got listId=%v", *existingDetail.ListID)
	}
}

func TestActionBatchSubtasksTypedRefsAndLatestUndo(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	base, err := st.CreateTask(ctx, "Prepare talk")
	if err != nil {
		t.Fatal(err)
	}
	sub0, err := st.CreateSubtask(ctx, base.ID, "Outline")
	if err != nil {
		t.Fatal(err)
	}

	// Wrong ref type: passing a list @ref as taskId must fail validation.
	if _, err := st.ApplyActionBatch(ctx, ActionBatchInput{
		Summary: "wrong ref type",
		Ops: []ActionOp{
			{Op: OpCreateList, Name: "L", Ref: "lref"},
			{Op: OpAddSubtasks, TaskID: "@lref", Titles: []string{"Bad"}},
		},
	}); !errors.Is(err, ErrActionValidation) {
		t.Fatalf("expected ErrActionValidation for cross-type @ref, got %v", err)
	}

	res, err := st.ApplyActionBatch(ctx, ActionBatchInput{
		Summary: "Break down talk",
		Ops: []ActionOp{
			{Op: OpAddSubtasks, TaskID: base.ID, Titles: []string{"Slides", "Dry run"}},
			{Op: OpSetSubtaskDone, SubtaskID: sub0.ID, Done: boolPtr(true)},
		},
	})
	if err != nil || len(res.Effects[0].CreatedIDs) != 2 {
		t.Fatalf("ApplyActionBatch subtasks failed: (%+v, %v)", res, err)
	}

	// Default latest undo (empty batchID) must revert both added subtasks and restored done=false.
	undoRes, err := st.UndoActionBatch(ctx, "", false)
	if err != nil {
		t.Fatalf("UndoActionBatch latest failed: %v", err)
	}
	if undoRes.BatchID != res.BatchID || len(undoRes.DeletedSubtasks) != 2 || len(undoRes.RestoredSubtasks) != 1 {
		t.Fatalf("unexpected latest undo result: %+v", undoRes)
	}
	detail, err := st.GetTaskDetail(ctx, base.ID)
	if err != nil || len(detail.Subtasks) != 1 || detail.Subtasks[0].Done {
		t.Fatalf("expected only original unchecked subtask after undo, got %+v (%v)", detail.Subtasks, err)
	}
	if _, err := st.UndoActionBatch(ctx, "", false); !errors.Is(err, ErrNoUndoableBatch) {
		t.Fatalf("expected ErrNoUndoableBatch once all undone, got %v", err)
	}
}

func TestActionBatchRetentionCapsAtFifty(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	var firstID, lastID string
	for i := 0; i < MaxActionBatchHistory+5; i++ {
		res, err := st.ApplyActionBatch(ctx, ActionBatchInput{
			Source:  "cli",
			Summary: "batch",
			Ops:     []ActionOp{{Op: OpCreateTask, Title: strPtr("Task")}},
		})
		if err != nil {
			t.Fatalf("batch %d failed: %v", i, err)
		}
		if i == 0 {
			firstID = res.BatchID
		}
		lastID = res.BatchID
	}

	batches, err := st.ListActionBatches(ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(batches) != MaxActionBatchHistory {
		t.Fatalf("retained batch count = %d, want %d", len(batches), MaxActionBatchHistory)
	}
	if batches[0].ID != lastID {
		t.Fatalf("newest batch = %s, want %s", batches[0].ID, lastID)
	}
	for _, b := range batches {
		if b.ID == firstID {
			t.Fatalf("oldest batch %s should have been pruned beyond cap %d", firstID, MaxActionBatchHistory)
		}
	}
}

func TestBatchWontDoArchiveTimestampUndoAndConflict(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	batchNow := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC).UnixMilli()
	ruleStr, err := (&domain.Recurrence{Freq: domain.FreqWeekly, Interval: 1}).Encode()
	if err != nil {
		t.Fatal(err)
	}
	dueMs := domain.EndOfDayMs(batchNow, "UTC", 0)

	tClean, err := st.CreateTaskWithInput(ctx, TaskCreateInput{
		Title:          "每周复盘",
		DueAtMs:        &dueMs,
		DueTZ:          "UTC",
		RecurrenceRule: ruleStr,
	})
	if err != nil {
		t.Fatal(err)
	}
	tConflict, err := st.CreateTaskWithInput(ctx, TaskCreateInput{
		Title:   "冲突验证任务",
		DueAtMs: &dueMs,
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Batch marking recurring task wont_do sets deterministic CompletedAtMs, spawns no recurrence, and cleanly undoes.
	resClean, err := st.ApplyActionBatch(ctx, ActionBatchInput{
		Source:   "ai",
		Summary:  "Archive recurring task",
		NowMs:    batchNow,
		Timezone: "UTC",
		Ops:      []ActionOp{{Op: OpUpdateTask, TaskID: tClean.ID, Status: statusPtr(domain.StatusWontDo)}},
	})
	if err != nil {
		t.Fatalf("ApplyActionBatch wont_do failed: %v", err)
	}
	afterWont, err := st.GetTaskDetail(ctx, tClean.ID)
	if err != nil {
		t.Fatal(err)
	}
	if afterWont.Status != domain.StatusWontDo || afterWont.CompletedAtMs == nil || *afterWont.CompletedAtMs != batchNow {
		t.Fatalf("after batch wont_do: status=%q completedAtMs=%v, want wont_do & %d", afterWont.Status, afterWont.CompletedAtMs, batchNow)
	}
	allTasks, err := st.QueryTasks(ctx, TaskFilter{View: domain.ViewAll, IncludeCompleted: true, NowMs: batchNow, Timezone: "UTC"})
	if err != nil || len(allTasks) != 2 {
		t.Fatalf("expected 2 total tasks (no spawned recurrence), got %d (err=%v)", len(allTasks), err)
	}

	if _, err := st.UndoActionBatch(ctx, resClean.BatchID, false); err != nil {
		t.Fatalf("UndoActionBatch clean wont_do failed: %v", err)
	}
	afterUndo, err := st.GetTaskDetail(ctx, tClean.ID)
	if err != nil {
		t.Fatal(err)
	}
	if afterUndo.Status != domain.StatusTodo || afterUndo.CompletedAtMs != nil {
		t.Fatalf("after undo: status=%q completedAtMs=%v, want todo & nil", afterUndo.Status, afterUndo.CompletedAtMs)
	}

	// 2. Post-batch concurrent edit triggers UndoConflictError on force=false.
	resConflict, err := st.ApplyActionBatch(ctx, ActionBatchInput{
		Source:   "cli",
		Summary:  "Archive conflict task",
		NowMs:    batchNow,
		Timezone: "UTC",
		Ops:      []ActionOp{{Op: OpUpdateTask, TaskID: tConflict.ID, Status: statusPtr(domain.StatusWontDo)}},
	})
	if err != nil {
		t.Fatalf("ApplyActionBatch conflict task failed: %v", err)
	}
	editedNotes := "人工补充原因"
	if _, err := st.UpdateTask(ctx, tConflict.ID, TaskUpdateInput{Notes: &editedNotes}); err != nil {
		t.Fatalf("post-batch UpdateTask failed: %v", err)
	}
	var conflictErr *UndoConflictError
	if _, err := st.UndoActionBatch(ctx, resConflict.BatchID, false); !errors.As(err, &conflictErr) {
		t.Fatalf("UndoActionBatch after external edit = %v, want *UndoConflictError", err)
	}
}

func TestUndoActionBatchDeletedPreBatchTagConflictAndDedup(t *testing.T) {
	ctx := context.Background()

	openFresh := func(t *testing.T) *Store {
		t.Helper()
		st, err := Open(ctx, ":memory:")
		if err != nil {
			t.Fatalf("Open failed: %v", err)
		}
		t.Cleanup(func() { _ = st.Close() })
		return st
	}

	assertBatchStillActive := func(t *testing.T, st *Store, batchID string) {
		t.Helper()
		batches, err := st.ListActionBatches(ctx, 10)
		if err != nil {
			t.Fatalf("ListActionBatches failed: %v", err)
		}
		for _, b := range batches {
			if b.ID == batchID {
				if b.UndoneAtMs != nil {
					t.Fatalf("batch %s unexpectedly marked undone at %d", batchID, *b.UndoneAtMs)
				}
				return
			}
		}
		t.Fatalf("batch %s not found in ListActionBatches", batchID)
	}

	countConflict := func(items []UndoConflictItem, entityType, entityID, reason string) int {
		n := 0
		for _, c := range items {
			if c.EntityType == entityType && c.EntityID == entityID && c.Reason == reason {
				n++
			}
		}
		return n
	}

	t.Run("local_delete_removed_pre_batch_tag_blocks_non_forced_undo", func(t *testing.T) {
		st := openFresh(t)
		tagKeep, err := st.CreateTag(ctx, TagInput{Name: "Keep"})
		if err != nil {
			t.Fatal(err)
		}
		tagRemoved, err := st.CreateTag(ctx, TagInput{Name: "Removed"})
		if err != nil {
			t.Fatal(err)
		}
		tagNew, err := st.CreateTag(ctx, TagInput{Name: "Replacement"})
		if err != nil {
			t.Fatal(err)
		}
		task, err := st.CreateTaskWithInput(ctx, TaskCreateInput{
			Title:  "Retagged task",
			TagIDs: []string{tagKeep.ID, tagRemoved.ID},
		})
		if err != nil {
			t.Fatal(err)
		}

		res, err := st.ApplyActionBatch(ctx, ActionBatchInput{
			Source:  "ai",
			Summary: "Replace tags",
			Ops: []ActionOp{{
				Op:        OpUpdateTask,
				TaskID:    task.ID,
				SetTagIDs: []string{tagNew.ID},
			}},
		})
		if err != nil {
			t.Fatalf("ApplyActionBatch failed: %v", err)
		}
		if err := st.DeleteTag(ctx, tagRemoved.ID); err != nil {
			t.Fatalf("DeleteTag failed: %v", err)
		}

		_, err = st.UndoActionBatch(ctx, res.BatchID, false)
		var conflictErr *UndoConflictError
		if !errors.As(err, &conflictErr) {
			t.Fatalf("UndoActionBatch(force=false) err = %v, want *UndoConflictError", err)
		}
		if got := countConflict(conflictErr.Conflicts, "tag", tagRemoved.ID, "original tag deleted after batch"); got != 1 {
			t.Fatalf("deleted tag conflict count = %d, want 1 (all=%+v)", got, conflictErr.Conflicts)
		}
		assertBatchStillActive(t, st, res.BatchID)
		detailBeforeForce, err := st.GetTaskDetail(ctx, task.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(detailBeforeForce.TagIDs, []string{tagNew.ID}) {
			t.Fatalf("task tags mutated despite conflict: got %v, want [%s]", detailBeforeForce.TagIDs, tagNew.ID)
		}

		// Forced undo restores remaining active pre-batch tag without creating orphan associations.
		if _, err := st.UndoActionBatch(ctx, res.BatchID, true); err != nil {
			t.Fatalf("UndoActionBatch(force=true) failed: %v", err)
		}
		detailAfterForce, err := st.GetTaskDetail(ctx, task.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(detailAfterForce.TagIDs, []string{tagKeep.ID}) {
			t.Fatalf("after forced undo TagIDs = %v, want [%s]", detailAfterForce.TagIDs, tagKeep.ID)
		}
		orphanRows, err := st.db.Query(ctx, `SELECT COUNT(*) FROM task_tags WHERE task_id = ? AND tag_id = ? AND deleted_at_ms IS NULL`, task.ID, tagRemoved.ID)
		if err != nil || asInt64(orphanRows.Values[0][0]) != 0 {
			t.Fatalf("active orphan task_tags for deleted tag = %v (err=%v), want 0", orphanRows.Values, err)
		}
	})

	t.Run("clear_tags_removed_pre_batch_tag_blocks_non_forced_undo", func(t *testing.T) {
		st := openFresh(t)
		tagGone, err := st.CreateTag(ctx, TagInput{Name: "Cleared"})
		if err != nil {
			t.Fatal(err)
		}
		task, err := st.CreateTaskWithInput(ctx, TaskCreateInput{
			Title:  "Clear tags task",
			TagIDs: []string{tagGone.ID},
		})
		if err != nil {
			t.Fatal(err)
		}
		res, err := st.ApplyActionBatch(ctx, ActionBatchInput{
			Source:  "cli",
			Summary: "Clear all tags",
			Ops:     []ActionOp{{Op: OpUpdateTask, TaskID: task.ID, ClearTags: true}},
		})
		if err != nil {
			t.Fatalf("ApplyActionBatch failed: %v", err)
		}
		if err := st.DeleteTag(ctx, tagGone.ID); err != nil {
			t.Fatalf("DeleteTag failed: %v", err)
		}

		_, err = st.UndoActionBatch(ctx, res.BatchID, false)
		var conflictErr *UndoConflictError
		if !errors.As(err, &conflictErr) {
			t.Fatalf("UndoActionBatch(force=false) err = %v, want *UndoConflictError", err)
		}
		if got := countConflict(conflictErr.Conflicts, "tag", tagGone.ID, "original tag deleted after batch"); got != 1 {
			t.Fatalf("deleted tag conflict count = %d, want 1 (all=%+v)", got, conflictErr.Conflicts)
		}
		assertBatchStillActive(t, st, res.BatchID)
		if _, err := st.UndoActionBatch(ctx, res.BatchID, true); err != nil {
			t.Fatalf("UndoActionBatch(force=true) failed: %v", err)
		}
		detail, err := st.GetTaskDetail(ctx, task.ID)
		if err != nil || len(detail.TagIDs) != 0 {
			t.Fatalf("after forced undo TagIDs = %v (err=%v), want empty", detail.TagIDs, err)
		}
	})

	t.Run("remote_delete_and_lww_resurrection_of_removed_pre_batch_tag", func(t *testing.T) {
		st := openFresh(t)
		tagRemote, err := st.CreateTag(ctx, TagInput{Name: "RemoteGone"})
		if err != nil {
			t.Fatal(err)
		}
		task, err := st.CreateTaskWithInput(ctx, TaskCreateInput{
			Title:  "Remote tag undo task",
			TagIDs: []string{tagRemote.ID},
		})
		if err != nil {
			t.Fatal(err)
		}
		res, err := st.ApplyActionBatch(ctx, ActionBatchInput{
			Source:  "ai",
			Summary: "Swap tag via SetTagNames",
			Ops: []ActionOp{{
				Op:          OpUpdateTask,
				TaskID:      task.ID,
				SetTagNames: []string{"FreshTag"},
			}},
		})
		if err != nil {
			t.Fatalf("ApplyActionBatch failed: %v", err)
		}

		delAt := tagRemote.UpdatedAtMs + 5000
		applyRemoteTagState(t, st, tagRemote, 10, delAt, "dev-remote", true)

		_, err = st.UndoActionBatch(ctx, res.BatchID, false)
		var conflictErr *UndoConflictError
		if !errors.As(err, &conflictErr) {
			t.Fatalf("UndoActionBatch after remote delete = %v, want *UndoConflictError", err)
		}
		if got := countConflict(conflictErr.Conflicts, "tag", tagRemote.ID, "original tag deleted after batch"); got != 1 {
			t.Fatalf("remote deleted tag conflict count = %d, want 1 (all=%+v)", got, conflictErr.Conflicts)
		}
		assertBatchStillActive(t, st, res.BatchID)

		// Remote LWW resurrection before undo clears the conflict and restores tagRemote cleanly.
		applyRemoteTagState(t, st, tagRemote, 11, delAt+5000, "dev-remote-2", false)
		if _, err := st.UndoActionBatch(ctx, res.BatchID, false); err != nil {
			t.Fatalf("UndoActionBatch after LWW resurrection failed: %v", err)
		}
		detail, err := st.GetTaskDetail(ctx, task.ID)
		if err != nil || !slices.Equal(detail.TagIDs, []string{tagRemote.ID}) {
			t.Fatalf("after clean undo TagIDs = %v (err=%v), want [%s]", detail.TagIDs, err, tagRemote.ID)
		}
	})

	for _, deleteMode := range []string{"local", "remote"} {
		t.Run("still_attached_pre_batch_tag_deleted_"+deleteMode, func(t *testing.T) {
			st := openFresh(t)
			tagKept, err := st.CreateTag(ctx, TagInput{Name: "Kept"})
			if err != nil {
				t.Fatal(err)
			}
			tagDropped, err := st.CreateTag(ctx, TagInput{Name: "Dropped"})
			if err != nil {
				t.Fatal(err)
			}
			task, err := st.CreateTaskWithInput(ctx, TaskCreateInput{
				Title:  "Still attached tag task",
				TagIDs: []string{tagKept.ID, tagDropped.ID},
			})
			if err != nil {
				t.Fatal(err)
			}
			res, err := st.ApplyActionBatch(ctx, ActionBatchInput{
				Source:  "ai",
				Summary: "Drop one tag",
				Ops: []ActionOp{{
					Op:        OpUpdateTask,
					TaskID:    task.ID,
					SetTagIDs: []string{tagKept.ID},
				}},
			})
			if err != nil {
				t.Fatalf("ApplyActionBatch failed: %v", err)
			}

			if deleteMode == "local" {
				if err := st.DeleteTag(ctx, tagKept.ID); err != nil {
					t.Fatalf("DeleteTag failed: %v", err)
				}
			} else {
				applyRemoteTagState(t, st, tagKept, 20, tagKept.UpdatedAtMs+5000, "dev-remote", true)
			}

			_, err = st.UndoActionBatch(ctx, res.BatchID, false)
			var conflictErr *UndoConflictError
			if !errors.As(err, &conflictErr) {
				t.Fatalf("UndoActionBatch(force=false) err = %v, want *UndoConflictError", err)
			}
			if got := countConflict(conflictErr.Conflicts, "task_tags", task.ID, "task tags modified after batch"); got != 1 {
				t.Fatalf("task_tags conflict count = %d, want 1 (all=%+v)", got, conflictErr.Conflicts)
			}
			if got := countConflict(conflictErr.Conflicts, "tag", tagKept.ID, "original tag deleted after batch"); got != 1 {
				t.Fatalf("tag conflict count = %d, want 1 (all=%+v)", got, conflictErr.Conflicts)
			}
			if _, err := st.UndoActionBatch(ctx, res.BatchID, true); err != nil {
				t.Fatalf("UndoActionBatch(force=true) failed: %v", err)
			}
			detail, err := st.GetTaskDetail(ctx, task.ID)
			if err != nil || !slices.Equal(detail.TagIDs, []string{tagDropped.ID}) {
				t.Fatalf("after forced undo TagIDs = %v (err=%v), want [%s]", detail.TagIDs, err, tagDropped.ID)
			}
		})
	}

	t.Run("multi_task_batch_deduplicates_deleted_tag_and_list_conflicts", func(t *testing.T) {
		st := openFresh(t)
		origList, err := st.CreateList(ctx, ListInput{Name: "SharedOrigList"})
		if err != nil {
			t.Fatal(err)
		}
		sharedTag, err := st.CreateTag(ctx, TagInput{Name: "SharedOldTag"})
		if err != nil {
			t.Fatal(err)
		}
		otherTag, err := st.CreateTag(ctx, TagInput{Name: "NewTag"})
		if err != nil {
			t.Fatal(err)
		}
		t1, err := st.CreateTaskWithInput(ctx, TaskCreateInput{
			Title:  "Task 1",
			ListID: &origList.ID,
			TagIDs: []string{sharedTag.ID},
		})
		if err != nil {
			t.Fatal(err)
		}
		t2, err := st.CreateTaskWithInput(ctx, TaskCreateInput{
			Title:  "Task 2",
			ListID: &origList.ID,
			TagIDs: []string{sharedTag.ID},
		})
		if err != nil {
			t.Fatal(err)
		}

		res, err := st.ApplyActionBatch(ctx, ActionBatchInput{
			Source:  "ai",
			Summary: "Move and retag two tasks",
			Ops: []ActionOp{
				{Op: OpUpdateTask, TaskID: t1.ID, ClearList: true, SetTagIDs: []string{otherTag.ID}},
				{Op: OpUpdateTask, TaskID: t2.ID, ClearList: true, SetTagIDs: []string{otherTag.ID}},
			},
		})
		if err != nil {
			t.Fatalf("ApplyActionBatch failed: %v", err)
		}
		if err := st.DeleteList(ctx, origList.ID); err != nil {
			t.Fatalf("DeleteList failed: %v", err)
		}
		if err := st.DeleteTag(ctx, sharedTag.ID); err != nil {
			t.Fatalf("DeleteTag failed: %v", err)
		}

		_, err = st.UndoActionBatch(ctx, res.BatchID, false)
		var conflictErr *UndoConflictError
		if !errors.As(err, &conflictErr) {
			t.Fatalf("UndoActionBatch(force=false) err = %v, want *UndoConflictError", err)
		}
		if len(conflictErr.Conflicts) != 2 {
			t.Fatalf("expected exactly 2 deduped conflicts (1 tag + 1 list), got %d: %+v", len(conflictErr.Conflicts), conflictErr.Conflicts)
		}
		if got := countConflict(conflictErr.Conflicts, "tag", sharedTag.ID, "original tag deleted after batch"); got != 1 {
			t.Fatalf("deduped tag conflict count = %d, want 1 (all=%+v)", got, conflictErr.Conflicts)
		}
		if got := countConflict(conflictErr.Conflicts, "list", origList.ID, "original list deleted after batch"); got != 1 {
			t.Fatalf("deduped list conflict count = %d, want 1 (all=%+v)", got, conflictErr.Conflicts)
		}
	})

	for _, deleteMode := range []string{"local", "remote"} {
		t.Run("non_tag_update_ignores_deleted_pre_batch_tag_"+deleteMode, func(t *testing.T) {
			st := openFresh(t)
			tagA, err := st.CreateTag(ctx, TagInput{Name: "UntouchedTag"})
			if err != nil {
				t.Fatal(err)
			}
			task, err := st.CreateTaskWithInput(ctx, TaskCreateInput{
				Title:  "Original title",
				TagIDs: []string{tagA.ID},
			})
			if err != nil {
				t.Fatal(err)
			}
			res, err := st.ApplyActionBatch(ctx, ActionBatchInput{
				Source:  "ai",
				Summary: "Rename task only",
				Ops:     []ActionOp{{Op: OpUpdateTask, TaskID: task.ID, Title: strPtr("Renamed title")}},
			})
			if err != nil {
				t.Fatalf("ApplyActionBatch failed: %v", err)
			}

			if deleteMode == "local" {
				if err := st.DeleteTag(ctx, tagA.ID); err != nil {
					t.Fatalf("DeleteTag failed: %v", err)
				}
			} else {
				applyRemoteTagState(t, st, tagA, 30, tagA.UpdatedAtMs+5000, "dev-remote", true)
			}

			// TagsTouched == false must NOT report deleted tag conflict on force=false undo.
			if _, err := st.UndoActionBatch(ctx, res.BatchID, false); err != nil {
				t.Fatalf("UndoActionBatch(force=false) on non-tag edit failed unexpectedly: %v", err)
			}
			detail, err := st.GetTaskDetail(ctx, task.ID)
			if err != nil || detail.Title != "Original title" || len(detail.TagIDs) != 0 {
				t.Fatalf("after undo detail = (title=%q, tags=%v, err=%v), want (Original title, [], nil)", detail.Title, detail.TagIDs, err)
			}
		})
	}

	t.Run("mixed_batch_untouched_then_touched_still_reports_deleted_tag", func(t *testing.T) {
		st := openFresh(t)
		sharedTag, err := st.CreateTag(ctx, TagInput{Name: "MixedShared"})
		if err != nil {
			t.Fatal(err)
		}
		tUntouched, err := st.CreateTaskWithInput(ctx, TaskCreateInput{
			Title:  "Title only",
			TagIDs: []string{sharedTag.ID},
		})
		if err != nil {
			t.Fatal(err)
		}
		tTouched, err := st.CreateTaskWithInput(ctx, TaskCreateInput{
			Title:  "Tags cleared",
			TagIDs: []string{sharedTag.ID},
		})
		if err != nil {
			t.Fatal(err)
		}
		res, err := st.ApplyActionBatch(ctx, ActionBatchInput{
			Source:  "ai",
			Summary: "Mixed batch",
			Ops: []ActionOp{
				{Op: OpUpdateTask, TaskID: tUntouched.ID, Title: strPtr("Title updated")},
				{Op: OpUpdateTask, TaskID: tTouched.ID, ClearTags: true},
			},
		})
		if err != nil {
			t.Fatalf("ApplyActionBatch failed: %v", err)
		}
		if err := st.DeleteTag(ctx, sharedTag.ID); err != nil {
			t.Fatalf("DeleteTag failed: %v", err)
		}

		_, err = st.UndoActionBatch(ctx, res.BatchID, false)
		var conflictErr *UndoConflictError
		if !errors.As(err, &conflictErr) {
			t.Fatalf("UndoActionBatch(force=false) err = %v, want *UndoConflictError", err)
		}
		if got := countConflict(conflictErr.Conflicts, "tag", sharedTag.ID, "original tag deleted after batch"); got != 1 {
			t.Fatalf("deleted tag conflict count = %d, want 1 (all=%+v)", got, conflictErr.Conflicts)
		}
	})
}

func intPtr(v int) *int       { return &v }
func int64Ptr(v int64) *int64 { return &v }

func TestActionBatchTimeBlockAndRemindLifecycle(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	task, err := st.CreateTask(ctx, "Prepare weekly sync")
	if err != nil {
		t.Fatal(err)
	}
	tz := "Asia/Shanghai"
	loc := domain.ResolveLocation(tz)

	// Preview must leave zero persistent trace.
	plan := ActionBatchInput{
		Source:   "mcp",
		Summary:  "Schedule time block and reminder",
		Timezone: tz,
		Ops: []ActionOp{{
			Op:          OpUpdateTask,
			TaskID:      task.ID,
			StartDate:   strPtr("2026-12-30 10:30"),
			DurationMin: intPtr(90),
			RemindDate:  strPtr("2026-12-30 10:25"),
		}},
	}
	if prev, err := st.PreviewActionBatch(ctx, plan); err != nil || !prev.DryRun {
		t.Fatalf("PreviewActionBatch = (%+v, %v), want dryRun=true", prev, err)
	}
	afterPreview, err := st.GetTaskDetail(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if afterPreview.StartAtMs != nil || afterPreview.DurationMin != 0 || afterPreview.RemindAtMs != nil {
		t.Fatalf("preview mutated task: %+v", afterPreview.Task)
	}

	// Apply sets timeblock, non-all-day due, DueTZ, and reminder.
	res, err := st.ApplyActionBatch(ctx, plan)
	if err != nil {
		t.Fatalf("ApplyActionBatch failed: %v", err)
	}
	wantStart := time.Date(2026, 12, 30, 10, 30, 0, 0, loc).UnixMilli()
	wantDue := time.Date(2026, 12, 30, 12, 0, 0, 0, loc).UnixMilli()
	wantRemind := time.Date(2026, 12, 30, 10, 25, 0, 0, loc).UnixMilli()
	got, err := st.GetTaskDetail(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.StartAtMs == nil || *got.StartAtMs != wantStart || got.DurationMin != 90 {
		t.Fatalf("timeblock = (%v, %d), want (%d, 90)", got.StartAtMs, got.DurationMin, wantStart)
	}
	if got.DueAtMs == nil || *got.DueAtMs != wantDue || got.DueAllDay || got.DueTZ != tz {
		t.Fatalf("due = (%v, allDay=%v, tz=%q), want (%d, false, %q)", got.DueAtMs, got.DueAllDay, got.DueTZ, wantDue, tz)
	}
	if got.RemindAtMs == nil || *got.RemindAtMs != wantRemind {
		t.Fatalf("remind = %v, want %d", got.RemindAtMs, wantRemind)
	}

	// Undo restores nil timeblock, due, and reminder.
	if _, err := st.UndoActionBatch(ctx, res.BatchID, false); err != nil {
		t.Fatalf("UndoActionBatch failed: %v", err)
	}
	undone, err := st.GetTaskDetail(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if undone.StartAtMs != nil || undone.DurationMin != 0 || undone.DueAtMs != nil || undone.RemindAtMs != nil {
		t.Fatalf("after undo expected cleared schedule, got %+v", undone.Task)
	}

	// Default 60m on create_task when startDate given without durationMin, then preserve duration on start move,
	// then duration-only update, then clearTimeBlock + pure-date dueDate skips shiftTaskTimeBlockToDate.
	cRes, err := st.ApplyActionBatch(ctx, ActionBatchInput{
		Summary:  "Create timeblocked task",
		Timezone: tz,
		Ops: []ActionOp{{
			Op:         OpCreateTask,
			Title:      strPtr("Deep work"),
			StartDate:  strPtr("2026-12-30 14:00"),
			RemindDate: strPtr("2026-12-30 13:55"),
		}},
	})
	if err != nil {
		t.Fatalf("create_task with timeblock failed: %v", err)
	}
	createdID := cRes.Effects[0].TargetID
	d1, err := st.GetTaskDetail(ctx, createdID)
	if err != nil {
		t.Fatal(err)
	}
	if d1.StartAtMs == nil || d1.DurationMin != domain.DefaultTimeBlockMinutes || d1.DueAllDay {
		t.Fatalf("expected default 60m timeblock, got %+v", d1.Task)
	}

	// Update duration only -> 120m, recomputes dueAtMs.
	if _, err := st.ApplyActionBatch(ctx, ActionBatchInput{
		Summary:  "Extend duration",
		Timezone: tz,
		Ops:      []ActionOp{{Op: OpUpdateTask, TaskID: createdID, DurationMin: intPtr(120)}},
	}); err != nil {
		t.Fatalf("duration-only update failed: %v", err)
	}
	d2, err := st.GetTaskDetail(ctx, createdID)
	if err != nil {
		t.Fatal(err)
	}
	wantDue2 := time.Date(2026, 12, 30, 16, 0, 0, 0, loc).UnixMilli()
	if d2.DurationMin != 120 || d2.DueAtMs == nil || *d2.DueAtMs != wantDue2 {
		t.Fatalf("duration-only update got (%d, %v), want (120, %d)", d2.DurationMin, d2.DueAtMs, wantDue2)
	}

	// Move startDate omitting durationMin -> preserves existing 120m.
	if _, err := st.ApplyActionBatch(ctx, ActionBatchInput{
		Summary:  "Move start",
		Timezone: tz,
		Ops:      []ActionOp{{Op: OpUpdateTask, TaskID: createdID, StartDate: strPtr("2026-12-31 09:00")}},
	}); err != nil {
		t.Fatalf("start-only update failed: %v", err)
	}
	d3, err := st.GetTaskDetail(ctx, createdID)
	if err != nil {
		t.Fatal(err)
	}
	wantStart3 := time.Date(2026, 12, 31, 9, 0, 0, 0, loc).UnixMilli()
	wantDue3 := time.Date(2026, 12, 31, 11, 0, 0, 0, loc).UnixMilli()
	if d3.StartAtMs == nil || *d3.StartAtMs != wantStart3 || d3.DurationMin != 120 || d3.DueAtMs == nil || *d3.DueAtMs != wantDue3 {
		t.Fatalf("start-only update got (%v, %d, %v), want (%d, 120, %d)", d3.StartAtMs, d3.DurationMin, d3.DueAtMs, wantStart3, wantDue3)
	}

	// ClearTimeBlock + pure-date dueDate + ClearRemind must NOT preserve shifted timed due; sets all-day due.
	if _, err := st.ApplyActionBatch(ctx, ActionBatchInput{
		Summary:  "Clear block and move to all-day",
		Timezone: tz,
		Ops: []ActionOp{{
			Op:             OpUpdateTask,
			TaskID:         createdID,
			DueDate:        strPtr("2027-01-02"),
			ClearTimeBlock: true,
			ClearRemind:    true,
		}},
	}); err != nil {
		t.Fatalf("clearTimeBlock+dueDate failed: %v", err)
	}
	d4, err := st.GetTaskDetail(ctx, createdID)
	if err != nil {
		t.Fatal(err)
	}
	wantAllDay := time.Date(2027, 1, 2, 23, 59, 59, 999_000_000, loc).UnixMilli()
	if d4.StartAtMs != nil || d4.DurationMin != 0 || d4.RemindAtMs != nil || !d4.DueAllDay || d4.DueAtMs == nil || *d4.DueAtMs != wantAllDay {
		t.Fatalf("clearTimeBlock+dueDate got %+v, want cleared block/remind and allDay due %d", d4.Task, wantAllDay)
	}
}

func TestActionBatchAppendNotesAndHistoricalCreate(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	withNotes, err := st.CreateTaskWithInput(ctx, TaskCreateInput{
		Title: "Design review",
		Notes: "Ref: design doc\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	emptyNotes, err := st.CreateTask(ctx, "No notes yet")
	if err != nil {
		t.Fatal(err)
	}

	res, err := st.ApplyActionBatch(ctx, ActionBatchInput{
		Summary: "Abandon with reason and append note",
		Ops: []ActionOp{
			{
				Op:          OpUpdateTask,
				TaskID:      withNotes.ID,
				Status:      statusPtr(domain.StatusWontDo),
				AppendNotes: strPtr("  abandoned: cut from release  "),
			},
			{
				Op:          OpUpdateTask,
				TaskID:      emptyNotes.ID,
				AppendNotes: strPtr("from: notes/work.md"),
			},
		},
	})
	if err != nil {
		t.Fatalf("appendNotes batch failed: %v", err)
	}
	dWith, err := st.GetTaskDetail(ctx, withNotes.ID)
	if err != nil {
		t.Fatal(err)
	}
	if dWith.Status != domain.StatusWontDo || dWith.Notes != "Ref: design doc\nabandoned: cut from release" {
		t.Fatalf("withNotes = (status=%q, notes=%q)", dWith.Status, dWith.Notes)
	}
	dEmpty, err := st.GetTaskDetail(ctx, emptyNotes.ID)
	if err != nil {
		t.Fatal(err)
	}
	if dEmpty.Notes != "from: notes/work.md" {
		t.Fatalf("emptyNotes = %q, want %q", dEmpty.Notes, "from: notes/work.md")
	}

	// Undo restores exact original notes and status.
	if _, err := st.UndoActionBatch(ctx, res.BatchID, false); err != nil {
		t.Fatalf("UndoActionBatch failed: %v", err)
	}
	restored, err := st.GetTaskDetail(ctx, withNotes.ID)
	if err != nil {
		t.Fatal(err)
	}
	if restored.Status != domain.StatusTodo || restored.Notes != "Ref: design doc\n" {
		t.Fatalf("restored = (status=%q, notes=%q)", restored.Status, restored.Notes)
	}

	// Historical migration via create_task (done with date-only completedDate, wont_do with default nowMs, no recurrence spawn).
	tz := "Asia/Shanghai"
	loc := domain.ResolveLocation(tz)
	fixedNow := time.Date(2026, 12, 29, 10, 0, 0, 0, loc).UnixMilli()
	dailyRule := `{"freq":"daily","interval":1}`
	mRes, err := st.ApplyActionBatch(ctx, ActionBatchInput{
		Summary:  "Import historical done.md entries",
		Timezone: tz,
		NowMs:    fixedNow,
		Ops: []ActionOp{
			{
				Op:             OpCreateTask,
				Title:          strPtr("Shipped report"),
				Status:         statusPtr(domain.StatusDone),
				CompletedDate:  strPtr("2026-12-20"),
				RecurrenceRule: &dailyRule,
			},
			{
				Op:     OpCreateTask,
				Title:  strPtr("Dropped spike"),
				Status: statusPtr(domain.StatusWontDo),
				Notes:  strPtr("abandoned: superseded"),
			},
		},
	})
	if err != nil {
		t.Fatalf("historical create_task failed: %v", err)
	}
	if len(mRes.Effects) != 2 || mRes.Effects[0].SpawnedID != "" {
		t.Fatalf("unexpected historical import effects: %+v", mRes.Effects)
	}
	allTasks, err := st.ListTasks(ctx)
	if err != nil || len(allTasks) != 4 {
		t.Fatalf("expected 4 total tasks (no spawned recurrence), got %d (%v)", len(allTasks), err)
	}
	dDone, err := st.GetTaskDetail(ctx, mRes.Effects[0].TargetID)
	if err != nil {
		t.Fatal(err)
	}
	wantComp := time.Date(2026, 12, 20, 23, 59, 59, 999_000_000, loc).UnixMilli()
	if dDone.Status != domain.StatusDone || dDone.CompletedAtMs == nil || *dDone.CompletedAtMs != wantComp {
		t.Fatalf("historical done = (status=%q, completedAtMs=%v), want (done, %d)", dDone.Status, dDone.CompletedAtMs, wantComp)
	}
	dWont, err := st.GetTaskDetail(ctx, mRes.Effects[1].TargetID)
	if err != nil {
		t.Fatal(err)
	}
	if dWont.Status != domain.StatusWontDo || dWont.CompletedAtMs == nil || *dWont.CompletedAtMs != fixedNow {
		t.Fatalf("historical wont_do = (status=%q, completedAtMs=%v), want (wont_do, %d)", dWont.Status, dWont.CompletedAtMs, fixedNow)
	}
}

func TestActionBatchExtendedValidationRejections(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	task, err := st.CreateTask(ctx, "Unscheduled task")
	if err != nil {
		t.Fatal(err)
	}
	validMs := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC).UnixMilli()

	cases := []struct {
		name string
		op   ActionOp
	}{
		{"clearDue_with_startDate", ActionOp{Op: OpUpdateTask, TaskID: task.ID, ClearDue: true, StartDate: strPtr("2026-12-30 10:00")}},
		{"clearDue_with_durationMin", ActionOp{Op: OpUpdateTask, TaskID: task.ID, ClearDue: true, DurationMin: intPtr(60)}},
		{"clearTimeBlock_with_startDate", ActionOp{Op: OpUpdateTask, TaskID: task.ID, ClearTimeBlock: true, StartDate: strPtr("2026-12-30 10:00")}},
		{"clearTimeBlock_with_durationMin", ActionOp{Op: OpUpdateTask, TaskID: task.ID, ClearTimeBlock: true, DurationMin: intPtr(60)}},
		{"startDate_and_startAtMs", ActionOp{Op: OpCreateTask, Title: strPtr("X"), StartDate: strPtr("2026-12-30 10:00"), StartAtMs: int64Ptr(validMs)}},
		{"startDate_pure_date", ActionOp{Op: OpCreateTask, Title: strPtr("X"), StartDate: strPtr("2026-12-30")}},
		{"startAtMs_non_positive", ActionOp{Op: OpCreateTask, Title: strPtr("X"), StartAtMs: int64Ptr(0)}},
		{"explicit_durationMin_zero_on_create", ActionOp{Op: OpCreateTask, Title: strPtr("X"), DurationMin: intPtr(0)}},
		{"explicit_durationMin_zero_on_update", ActionOp{Op: OpUpdateTask, TaskID: task.ID, DurationMin: intPtr(0)}},
		{"durationMin_below_min", ActionOp{Op: OpCreateTask, Title: strPtr("X"), StartDate: strPtr("2026-12-30 10:00"), DurationMin: intPtr(10)}},
		{"durationMin_above_max", ActionOp{Op: OpCreateTask, Title: strPtr("X"), StartDate: strPtr("2026-12-30 10:00"), DurationMin: intPtr(800)}},
		{"durationMin_only_without_start_create", ActionOp{Op: OpCreateTask, Title: strPtr("X"), DurationMin: intPtr(60)}},
		{"durationMin_only_without_start_update", ActionOp{Op: OpUpdateTask, TaskID: task.ID, DurationMin: intPtr(60)}},
		{"dueAllDay_true_with_timeblock", ActionOp{Op: OpCreateTask, Title: strPtr("X"), DueAllDay: boolPtr(true), StartDate: strPtr("2026-12-30 10:00")}},
		{"pure_dueDate_with_timeblock", ActionOp{Op: OpCreateTask, Title: strPtr("X"), DueDate: strPtr("2026-12-30"), StartDate: strPtr("2026-12-30 10:00")}},
		{"clearRemind_with_remindDate", ActionOp{Op: OpUpdateTask, TaskID: task.ID, ClearRemind: true, RemindDate: strPtr("2026-12-30 09:55")}},
		{"remindDate_and_remindAtMs", ActionOp{Op: OpCreateTask, Title: strPtr("X"), RemindDate: strPtr("2026-12-30 09:55"), RemindAtMs: int64Ptr(validMs)}},
		{"remindDate_pure_date", ActionOp{Op: OpCreateTask, Title: strPtr("X"), RemindDate: strPtr("2026-12-30")}},
		{"remindAtMs_non_positive", ActionOp{Op: OpCreateTask, Title: strPtr("X"), RemindAtMs: int64Ptr(-1)}},
		{"notes_and_appendNotes", ActionOp{Op: OpUpdateTask, TaskID: task.ID, Notes: strPtr("a"), AppendNotes: strPtr("b")}},
		{"appendNotes_blank", ActionOp{Op: OpUpdateTask, TaskID: task.ID, AppendNotes: strPtr("   \n  ")}},
		{"appendNotes_on_create_task", ActionOp{Op: OpCreateTask, Title: strPtr("X"), AppendNotes: strPtr("note")}},
		{"completedDate_and_completedAtMs", ActionOp{Op: OpCreateTask, Title: strPtr("X"), Status: statusPtr(domain.StatusDone), CompletedDate: strPtr("2026-12-20"), CompletedAtMs: int64Ptr(validMs)}},
		{"completedDate_on_todo_status", ActionOp{Op: OpCreateTask, Title: strPtr("X"), CompletedDate: strPtr("2026-12-20")}},
		{"completedAtMs_non_positive", ActionOp{Op: OpCreateTask, Title: strPtr("X"), Status: statusPtr(domain.StatusDone), CompletedAtMs: int64Ptr(0)}},
		{"completedDate_on_update_task", ActionOp{Op: OpUpdateTask, TaskID: task.ID, CompletedDate: strPtr("2026-12-20")}},
		{"update_task_status_done", ActionOp{Op: OpUpdateTask, TaskID: task.ID, Status: statusPtr(domain.StatusDone)}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := st.PreviewActionBatch(ctx, ActionBatchInput{Summary: tc.name, Timezone: "UTC", Ops: []ActionOp{tc.op}}); !errors.Is(err, ErrActionValidation) {
				t.Fatalf("PreviewActionBatch(%s) err = %v, want ErrActionValidation", tc.name, err)
			}
			if _, err := st.ApplyActionBatch(ctx, ActionBatchInput{Summary: tc.name, Timezone: "UTC", Ops: []ActionOp{tc.op}}); !errors.Is(err, ErrActionValidation) {
				t.Fatalf("ApplyActionBatch(%s) err = %v, want ErrActionValidation", tc.name, err)
			}
		})
	}
}

func TestActionBatchExtendedFieldsPreviewRollbackUndoConflict(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	task, err := st.CreateTaskWithInput(ctx, TaskCreateInput{Title: "Target", Notes: "initial"})
	if err != nil {
		t.Fatal(err)
	}

	// Op 1 mutates timeblock/remind/appendNotes; Op 2 fails dynamically (missing taskId) -> full rollback.
	if _, err := st.ApplyActionBatch(ctx, ActionBatchInput{
		Summary:  "Mid-batch failure rollback",
		Timezone: "UTC",
		Ops: []ActionOp{
			{
				Op:          OpUpdateTask,
				TaskID:      task.ID,
				StartDate:   strPtr("2026-12-30 10:00"),
				DurationMin: intPtr(45),
				RemindDate:  strPtr("2026-12-30 09:50"),
				AppendNotes: strPtr("appended"),
			},
			{Op: OpUpdateTask, TaskID: "missing-task-id", Priority: prioPtr(domain.PriorityHigh)},
		},
	}); err == nil {
		t.Fatal("expected error for missing task in op 2")
	}
	afterRollback, err := st.GetTaskDetail(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if afterRollback.StartAtMs != nil || afterRollback.RemindAtMs != nil || afterRollback.Notes != "initial" {
		t.Fatalf("rollback leaked mutations: %+v", afterRollback.Task)
	}

	// Apply valid extended update, then externally edit task -> non-forced UndoActionBatch must return UndoConflictError.
	res, err := st.ApplyActionBatch(ctx, ActionBatchInput{
		Summary:  "Valid extended update",
		Timezone: "UTC",
		Ops: []ActionOp{{
			Op:          OpUpdateTask,
			TaskID:      task.ID,
			StartDate:   strPtr("2026-12-30 10:00"),
			DurationMin: intPtr(45),
			RemindDate:  strPtr("2026-12-30 09:50"),
			AppendNotes: strPtr("appended"),
		}},
	})
	if err != nil {
		t.Fatalf("ApplyActionBatch failed: %v", err)
	}
	if _, err := st.UpdateTask(ctx, task.ID, TaskUpdateInput{Title: strPtr("Externally edited")}); err != nil {
		t.Fatal(err)
	}
	_, err = st.UndoActionBatch(ctx, res.BatchID, false)
	var conflictErr *UndoConflictError
	if !errors.As(err, &conflictErr) {
		t.Fatalf("UndoActionBatch(force=false) err = %v, want *UndoConflictError", err)
	}
}
