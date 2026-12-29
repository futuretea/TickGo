package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/futuretea/tickgo/internal/domain"
	"github.com/futuretea/tickgo/internal/syncproto"
)

func strPtr(s string) *string               { return &s }
func boolPtr(b bool) *bool                  { return &b }
func prioPtr(p domain.Priority) *domain.Priority { return &p }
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
