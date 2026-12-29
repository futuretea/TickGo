package store

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
	"github.com/futuretea/tickgo/internal/domain"
	"github.com/futuretea/tickgo/internal/syncproto"
)

func mustMarshalRawJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	return b
}

func applyRemoteListState(t *testing.T, st *Store, l domain.List, seq, ts int64, dev string, deleted bool) {
	t.Helper()
	l.UpdatedAtMs = ts
	l.UpdatedByDevice = dev
	if deleted {
		l.DeletedAtMs = &ts
	} else {
		l.DeletedAtMs = nil
	}
	if _, err := st.ApplyRemoteChanges(context.Background(), []syncproto.ChangeRecord{{
		ServerSeq: seq, EntityType: syncproto.EntityList, EntityID: l.ID,
		UpdatedAtMs: ts, UpdatedByDevice: dev, DeletedAtMs: l.DeletedAtMs,
		Payload: mustMarshalRawJSON(t, l),
	}}, seq, ts, false); err != nil {
		t.Fatalf("ApplyRemoteChanges(list deleted=%v) failed: %v", deleted, err)
	}
}

func applyRemoteTagState(t *testing.T, st *Store, tg domain.Tag, seq, ts int64, dev string, deleted bool) {
	t.Helper()
	tg.UpdatedAtMs = ts
	tg.UpdatedByDevice = dev
	if deleted {
		tg.DeletedAtMs = &ts
	} else {
		tg.DeletedAtMs = nil
	}
	if _, err := st.ApplyRemoteChanges(context.Background(), []syncproto.ChangeRecord{{
		ServerSeq: seq, EntityType: syncproto.EntityTag, EntityID: tg.ID,
		UpdatedAtMs: ts, UpdatedByDevice: dev, DeletedAtMs: tg.DeletedAtMs,
		Payload: mustMarshalRawJSON(t, tg),
	}}, seq, ts, false); err != nil {
		t.Fatalf("ApplyRemoteChanges(tag deleted=%v) failed: %v", deleted, err)
	}
}

func assertProjectedListIDs(t *testing.T, label string, tasks []domain.Task, want map[string]string) {
	t.Helper()
	if len(tasks) != len(want) {
		t.Fatalf("%s returned %d tasks, want %d (%+v)", label, len(tasks), len(want), tasks)
	}
	seen := make(map[string]bool, len(tasks))
	for _, task := range tasks {
		wantListID, ok := want[task.ID]
		if !ok {
			t.Fatalf("%s returned unexpected task %s", label, task.ID)
		}
		seen[task.ID] = true
		if wantListID == "" {
			if task.ListID != nil {
				t.Fatalf("%s task %s leaked deleted ListID = %q", label, task.ID, *task.ListID)
			}
		} else if task.ListID == nil || *task.ListID != wantListID {
			t.Fatalf("%s task %s ListID = %v, want %q", label, task.ID, task.ListID, wantListID)
		}
	}
	if len(seen) != len(want) {
		t.Fatalf("%s missing expected task IDs: seen=%v want=%v", label, seen, want)
	}
}

func TestSoftDeleteReferentialListProjectionAndResurrection(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer st.Close()

	activeList, err := st.CreateList(ctx, ListInput{Name: "Active"})
	if err != nil {
		t.Fatalf("CreateList(active) failed: %v", err)
	}
	remoteList, err := st.CreateList(ctx, ListInput{Name: "RemoteDeleted"})
	if err != nil {
		t.Fatalf("CreateList(remote) failed: %v", err)
	}
	activeTask, err := st.CreateTaskWithInput(ctx, TaskCreateInput{Title: "Stays in active list", ListID: &activeList.ID})
	if err != nil {
		t.Fatalf("CreateTaskWithInput(activeTask) failed: %v", err)
	}
	orphanTodo, err := st.CreateTaskWithInput(ctx, TaskCreateInput{Title: "Orphaned todo task", ListID: &remoteList.ID})
	if err != nil {
		t.Fatalf("CreateTaskWithInput(orphanTodo) failed: %v", err)
	}
	orphanDone, err := st.CreateTaskWithInput(ctx, TaskCreateInput{Title: "Orphaned done task", ListID: &remoteList.ID})
	if err != nil {
		t.Fatalf("CreateTaskWithInput(orphanDone) failed: %v", err)
	}
	if _, err := st.ToggleTaskComplete(ctx, orphanDone.ID, "UTC"); err != nil {
		t.Fatalf("ToggleTaskComplete failed: %v", err)
	}

	delAt := remoteList.UpdatedAtMs + 5000
	applyRemoteListState(t, st, remoteList, 10, delAt, "remote-dev", true)

	t.Run("QueryAndSidebarProjection", func(t *testing.T) {
		inbox, err := st.QueryTasks(ctx, TaskFilter{View: domain.ViewInbox, Timezone: "UTC"})
		if err != nil {
			t.Fatalf("QueryTasks(ViewInbox) failed: %v", err)
		}
		if len(inbox) != 1 || inbox[0].ID != orphanTodo.ID || inbox[0].ListID != nil {
			t.Fatalf("QueryTasks(ViewInbox) = %+v, want [orphanTodo with ListID=nil]", inbox)
		}
		for _, view := range []domain.SmartView{domain.ViewList, domain.ViewAll} {
			got, err := st.QueryTasks(ctx, TaskFilter{View: view, ListID: remoteList.ID, Timezone: "UTC"})
			if err != nil {
				t.Fatalf("QueryTasks(%s, deleted list) failed: %v", view, err)
			}
			if len(got) != 0 {
				t.Fatalf("QueryTasks(%s, deleted list) returned %d tasks, want 0", view, len(got))
			}
		}
		counts, err := st.SidebarCounts(ctx, delAt, "UTC")
		if err != nil {
			t.Fatalf("SidebarCounts failed: %v", err)
		}
		if counts.Inbox != 1 || counts.All != 2 || counts.ByList[activeList.ID] != 1 {
			t.Fatalf("unexpected SidebarCounts: %+v", counts)
		}
		if _, hasDeleted := counts.ByList[remoteList.ID]; hasDeleted {
			t.Fatalf("SidebarCounts.ByList leaked deleted list %q: %+v", remoteList.ID, counts.ByList)
		}
	})

	t.Run("ReadAndExportProjection", func(t *testing.T) {
		allTasks, err := st.ListTasks(ctx)
		if err != nil {
			t.Fatalf("ListTasks failed: %v", err)
		}
		assertProjectedListIDs(t, "ListTasks", allTasks, map[string]string{
			activeTask.ID: activeList.ID,
			orphanTodo.ID: "",
			orphanDone.ID: "",
		})

		activeTodos, err := st.ListActiveTodoTasks(ctx)
		if err != nil {
			t.Fatalf("ListActiveTodoTasks failed: %v", err)
		}
		assertProjectedListIDs(t, "ListActiveTodoTasks", activeTodos, map[string]string{
			activeTask.ID: activeList.ID,
			orphanTodo.ID: "",
		})

		completedSince, err := st.ListCompletedTasksSince(ctx, 0, 50)
		if err != nil {
			t.Fatalf("ListCompletedTasksSince failed: %v", err)
		}
		assertProjectedListIDs(t, "ListCompletedTasksSince", completedSince, map[string]string{
			orphanDone.ID: "",
		})

		detail, err := st.GetTaskDetail(ctx, orphanTodo.ID)
		if err != nil || detail.ListID != nil {
			t.Fatalf("GetTaskDetail = (%+v, %v), want ListID=nil", detail.ListID, err)
		}

		exported, err := st.ExportSnapshot(ctx, "test")
		if err != nil {
			t.Fatalf("ExportSnapshot failed: %v", err)
		}
		snap, err := ParseAndValidateSnapshot([]byte(exported.JSON))
		if err != nil {
			t.Fatalf("ParseAndValidateSnapshot failed: %v", err)
		}
		assertProjectedListIDs(t, "ExportSnapshot", snap.Tasks, map[string]string{
			activeTask.ID: activeList.ID,
			orphanTodo.ID: "",
			orphanDone.ID: "",
		})
	})

	t.Run("LWWResurrectionRestoresList", func(t *testing.T) {
		resurrectAt := delAt + 5000
		applyRemoteListState(t, st, remoteList, 11, resurrectAt, "remote-dev-2", false)

		inRestored, err := st.QueryTasks(ctx, TaskFilter{View: domain.ViewList, ListID: remoteList.ID, Timezone: "UTC"})
		if err != nil {
			t.Fatalf("QueryTasks(ViewList after resurrection) failed: %v", err)
		}
		if len(inRestored) != 1 || inRestored[0].ID != orphanTodo.ID || inRestored[0].ListID == nil || *inRestored[0].ListID != remoteList.ID {
			t.Fatalf("after list resurrection got %+v, want [orphanTodo in remoteList]", inRestored)
		}
		countsAfter, err := st.SidebarCounts(ctx, resurrectAt, "UTC")
		if err != nil {
			t.Fatalf("SidebarCounts after resurrection failed: %v", err)
		}
		if countsAfter.Inbox != 0 || countsAfter.ByList[remoteList.ID] != 1 {
			t.Fatalf("SidebarCounts after resurrection = %+v, want Inbox=0 ByList[remote]=1", countsAfter)
		}
	})
}

func TestSoftDeleteReferentialTagProjectionAndResurrection(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer st.Close()

	activeTag, err := st.CreateTag(ctx, TagInput{Name: "active"})
	if err != nil {
		t.Fatalf("CreateTag(active) failed: %v", err)
	}
	remoteTag, err := st.CreateTag(ctx, TagInput{Name: "remote-deleted"})
	if err != nil {
		t.Fatalf("CreateTag(remote) failed: %v", err)
	}

	dueMs := time.Date(2026, 6, 15, 23, 59, 0, 0, time.UTC).UnixMilli()
	task, err := st.CreateTaskWithInput(ctx, TaskCreateInput{
		Title:          "Daily standup",
		DueAtMs:        &dueMs,
		DueAllDay:      true,
		DueTZ:          "UTC",
		RecurrenceRule: `{"freq":"daily","interval":1}`,
		TagIDs:         []string{activeTag.ID, remoteTag.ID},
	})
	if err != nil {
		t.Fatalf("CreateTaskWithInput failed: %v", err)
	}

	delAt := remoteTag.UpdatedAtMs + 5000
	applyRemoteTagState(t, st, remoteTag, 20, delAt, "remote-dev", true)

	t.Run("QuerySidebarAndDetailFilterDeletedTag", func(t *testing.T) {
		for _, view := range []domain.SmartView{domain.ViewTag, domain.ViewAll} {
			got, err := st.QueryTasks(ctx, TaskFilter{View: view, TagID: remoteTag.ID, Timezone: "UTC"})
			if err != nil {
				t.Fatalf("QueryTasks(%s, deleted tag) failed: %v", view, err)
			}
			if len(got) != 0 {
				t.Fatalf("QueryTasks(%s, deleted tag) returned %d tasks, want 0", view, len(got))
			}
		}
		counts, err := st.SidebarCounts(ctx, delAt, "UTC")
		if err != nil {
			t.Fatalf("SidebarCounts failed: %v", err)
		}
		if counts.ByTag[activeTag.ID] != 1 {
			t.Fatalf("SidebarCounts.ByTag[activeTag] = %d, want 1", counts.ByTag[activeTag.ID])
		}
		if _, leaked := counts.ByTag[remoteTag.ID]; leaked {
			t.Fatalf("SidebarCounts.ByTag leaked deleted tag %q: %+v", remoteTag.ID, counts.ByTag)
		}
		detail, err := st.GetTaskDetail(ctx, task.ID)
		if err != nil || !slices.Equal(detail.TagIDs, []string{activeTag.ID}) {
			t.Fatalf("GetTaskDetail.TagIDs = %v (err=%v), want [%s]", detail.TagIDs, err, activeTag.ID)
		}
	})

	t.Run("RecurringCompletionClonesOnlyActiveTags", func(t *testing.T) {
		toggleRes, err := st.ToggleTaskComplete(ctx, task.ID, "UTC")
		if err != nil {
			t.Fatalf("ToggleTaskComplete on recurring task with deleted tag failed: %v", err)
		}
		if toggleRes.SpawnedTask == nil {
			t.Fatal("expected spawned next occurrence")
		}
		spawnedDetail, err := st.GetTaskDetail(ctx, toggleRes.SpawnedTask.ID)
		if err != nil || !slices.Equal(spawnedDetail.TagIDs, []string{activeTag.ID}) {
			t.Fatalf("spawnedDetail.TagIDs = %v (err=%v), want [%s]", spawnedDetail.TagIDs, err, activeTag.ID)
		}
	})

	t.Run("LWWResurrectionRestoresOriginalTaskTag", func(t *testing.T) {
		resurrectAt := delAt + 5000
		applyRemoteTagState(t, st, remoteTag, 21, resurrectAt, "remote-dev-2", false)

		afterResurrect, err := st.GetTaskDetail(ctx, task.ID)
		if err != nil {
			t.Fatalf("GetTaskDetail after tag resurrection failed: %v", err)
		}
		wantBoth := []string{activeTag.ID, remoteTag.ID}
		slices.Sort(wantBoth)
		if !slices.Equal(afterResurrect.TagIDs, wantBoth) {
			t.Fatalf("after tag resurrection TagIDs = %v, want %v", afterResurrect.TagIDs, wantBoth)
		}
	})
}

func TestSoftDeleteReferentialActionBatchTagSnapshotsAndConflicts(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer st.Close()

	keepTag, err := st.CreateTag(ctx, TagInput{Name: "keep"})
	if err != nil {
		t.Fatalf("CreateTag(keep) failed: %v", err)
	}
	ghostTag, err := st.CreateTag(ctx, TagInput{Name: "ghost"})
	if err != nil {
		t.Fatalf("CreateTag(ghost) failed: %v", err)
	}
	extraTag, err := st.CreateTag(ctx, TagInput{Name: "extra"})
	if err != nil {
		t.Fatalf("CreateTag(extra) failed: %v", err)
	}

	t.Run("PreTagIDsExcludesPreBatchDeletedTagEvenIfResurrectedBeforeUndo", func(t *testing.T) {
		ghostList, err := st.CreateList(ctx, ListInput{Name: "GhostList"})
		if err != nil {
			t.Fatalf("CreateList(ghost) failed: %v", err)
		}
		task, err := st.CreateTaskWithInput(ctx, TaskCreateInput{
			Title:  "Batch preTagIds check",
			ListID: &ghostList.ID,
			TagIDs: []string{keepTag.ID, ghostTag.ID},
		})
		if err != nil {
			t.Fatalf("CreateTaskWithInput failed: %v", err)
		}
		delAt := task.UpdatedAtMs + 5000
		applyRemoteListState(t, st, ghostList, 39, delAt, "remote-del", true)
		applyRemoteTagState(t, st, ghostTag, 40, delAt, "remote-del", true)

		newTitle := "Batch updated title"
		batchRes, err := st.ApplyActionBatch(ctx, ActionBatchInput{
			Source:  "cli",
			Summary: "Retag task with pre-existing ghost list and tag",
			Ops: []ActionOp{{
				Op:        OpUpdateTask,
				TaskID:    task.ID,
				Title:     &newTitle,
				SetTagIDs: []string{extraTag.ID},
			}},
		})
		if err != nil {
			t.Fatalf("ApplyActionBatch failed: %v", err)
		}

		// Verify persisted undo_json preTagIds does not contain ghostTag.ID and PreTask.ListID is nil.
		rows, err := st.db.Query(ctx, `SELECT undo_json FROM ai_action_batches WHERE id = ?`, batchRes.BatchID)
		if err != nil || len(rows.Values) != 1 {
			t.Fatalf("query undo_json failed: rows=%d err=%v", len(rows.Values), err)
		}
		var payload undoPayload
		if err := json.Unmarshal([]byte(asString(rows.Values[0][0])), &payload); err != nil {
			t.Fatalf("unmarshal undo_json failed: %v", err)
		}
		if len(payload.ModifiedTasks) != 1 || payload.ModifiedTasks[0].PreTask.ListID != nil || !slices.Equal(payload.ModifiedTasks[0].PreTagIDs, []string{keepTag.ID}) {
			t.Fatalf("undo_json ModifiedTasks = %+v, want ListID=nil PreTagIDs=[%s]", payload.ModifiedTasks, keepTag.ID)
		}

		// Resurrect ghostTag BEFORE undo: UndoActionBatch(force=false) must succeed without false list conflict and must NOT re-attach ghostTag.
		applyRemoteTagState(t, st, ghostTag, 41, delAt+5000, "remote-resurrect", false)
		if _, err := st.UndoActionBatch(ctx, batchRes.BatchID, false); err != nil {
			t.Fatalf("UndoActionBatch failed: %v", err)
		}
		afterUndo, err := st.GetTaskDetail(ctx, task.ID)
		if err != nil || afterUndo.Title != "Batch preTagIds check" || afterUndo.ListID != nil || !slices.Equal(afterUndo.TagIDs, []string{keepTag.ID}) {
			t.Fatalf("after undo got %+v (err=%v), want original title, ListID=nil, TagIDs=[%s]", afterUndo, err, keepTag.ID)
		}
	})

	t.Run("PostBatchRemoteTagDeleteTriggersUndoConflict", func(t *testing.T) {
		conflictTag, err := st.CreateTag(ctx, TagInput{Name: "conflict-tag"})
		if err != nil {
			t.Fatalf("CreateTag(conflict-tag) failed: %v", err)
		}
		title := "Created with active tag"
		batchRes, err := st.ApplyActionBatch(ctx, ActionBatchInput{
			Source:  "cli",
			Summary: "Create task with tag",
			Ops: []ActionOp{{
				Op:     OpCreateTask,
				Title:  &title,
				TagIDs: []string{conflictTag.ID},
			}},
		})
		if err != nil {
			t.Fatalf("ApplyActionBatch(OpCreateTask) failed: %v", err)
		}

		// Remotely soft-delete conflictTag (leaving task_tags.deleted_at_ms IS NULL for LWW convergence).
		delAt := time.Now().UnixMilli() + 20_000
		applyRemoteTagState(t, st, conflictTag, 50, delAt, "remote-del", true)

		_, undoErr := st.UndoActionBatch(ctx, batchRes.BatchID, false)
		var conflictErr *UndoConflictError
		if !errors.As(undoErr, &conflictErr) {
			t.Fatalf("UndoActionBatch(force=false) err = %v, want *UndoConflictError", undoErr)
		}
		foundTagConflict := false
		for _, c := range conflictErr.Conflicts {
			if c.EntityType == "task_tags" && c.EntityID == batchRes.Effects[0].TargetID {
				foundTagConflict = true
			}
		}
		if !foundTagConflict {
			t.Fatalf("expected task_tags conflict for %s, got %+v", batchRes.Effects[0].TargetID, conflictErr.Conflicts)
		}
		// Force undo must still succeed cleanly.
		if _, err := st.UndoActionBatch(ctx, batchRes.BatchID, true); err != nil {
			t.Fatalf("UndoActionBatch(force=true) failed: %v", err)
		}
	})
}

func TestSoftDeleteReferentialWriteBoundariesAndOrphanHealing(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer st.Close()

	deletedList, err := st.CreateList(ctx, ListInput{Name: "GoneList"})
	if err != nil {
		t.Fatalf("CreateList failed: %v", err)
	}
	if err := st.DeleteList(ctx, deletedList.ID); err != nil {
		t.Fatalf("DeleteList failed: %v", err)
	}
	deletedTag, err := st.CreateTag(ctx, TagInput{Name: "gonetag"})
	if err != nil {
		t.Fatalf("CreateTag failed: %v", err)
	}
	if err := st.DeleteTag(ctx, deletedTag.ID); err != nil {
		t.Fatalf("DeleteTag failed: %v", err)
	}
	keepTag, err := st.CreateTag(ctx, TagInput{Name: "keeptag"})
	if err != nil {
		t.Fatalf("CreateTag(keep) failed: %v", err)
	}

	t.Run("RejectDeletedAndMissingParentsAtomically", func(t *testing.T) {
		missingID := "nonexistent-id"
		if _, err := st.CreateTaskWithInput(ctx, TaskCreateInput{Title: "bad list", ListID: &deletedList.ID}); err == nil || !strings.Contains(err.Error(), "not found") {
			t.Fatalf("CreateTaskWithInput(deleted list) err = %v, want not found", err)
		}
		if _, err := st.CreateTaskWithInput(ctx, TaskCreateInput{Title: "missing list", ListID: &missingID}); err == nil || !strings.Contains(err.Error(), "not found") {
			t.Fatalf("CreateTaskWithInput(missing list) err = %v, want not found", err)
		}
		if _, err := st.CreateTaskWithInput(ctx, TaskCreateInput{Title: "bad tag", TagIDs: []string{deletedTag.ID}}); err == nil || !strings.Contains(err.Error(), "not found") {
			t.Fatalf("CreateTaskWithInput(deleted tag) err = %v, want not found", err)
		}
		if _, err := st.CreateTaskWithInput(ctx, TaskCreateInput{Title: "missing tag", TagIDs: []string{missingID}}); err == nil || !strings.Contains(err.Error(), "not found") {
			t.Fatalf("CreateTaskWithInput(missing tag) err = %v, want not found", err)
		}
		tasksAfterBadCreate, err := st.ListTasks(ctx)
		if err != nil || len(tasksAfterBadCreate) != 0 {
			t.Fatalf("expected 0 tasks after rejected creates, got %d (err=%v)", len(tasksAfterBadCreate), err)
		}

		if _, err := st.QuickAddTask(ctx, QuickAddInput{
			RawText:       "Quick bad list #shouldnotexist",
			Timezone:      "UTC",
			DefaultListID: &deletedList.ID,
		}); err == nil || !strings.Contains(err.Error(), "not found") {
			t.Fatalf("QuickAddTask(deleted DefaultListID) err = %v, want not found", err)
		}
		if _, err := st.QuickAddTask(ctx, QuickAddInput{
			RawText:       "Quick bad tag #shouldnotexist2",
			Timezone:      "UTC",
			DefaultTagIDs: []string{deletedTag.ID},
		}); err == nil || !strings.Contains(err.Error(), "not found") {
			t.Fatalf("QuickAddTask(deleted DefaultTagIDs) err = %v, want not found", err)
		}
		tagsAfterBadQuickAdd, err := st.ListTags(ctx)
		if err != nil || len(tagsAfterBadQuickAdd) != 1 || tagsAfterBadQuickAdd[0].ID != keepTag.ID {
			t.Fatalf("QuickAddTask rollback leaked inline tags: %+v (err=%v)", tagsAfterBadQuickAdd, err)
		}

		emptyStr := ""
		baseTask, err := st.CreateTaskWithInput(ctx, TaskCreateInput{Title: "Valid task", ListID: &emptyStr, TagIDs: []string{keepTag.ID, ""}})
		if err != nil || baseTask.ListID != nil {
			t.Fatalf("CreateTaskWithInput(valid) = (%+v, %v), want nil ListID", baseTask, err)
		}
		qaBlank, err := st.QuickAddTask(ctx, QuickAddInput{RawText: "Quick inbox", Timezone: "UTC", DefaultListID: &emptyStr, DefaultTagIDs: []string{keepTag.ID, ""}})
		if err != nil || qaBlank.ListID != nil {
			t.Fatalf("QuickAddTask(blank defaults) = (%+v, %v), want nil ListID", qaBlank, err)
		}
		if _, err := st.UpdateTask(ctx, baseTask.ID, TaskUpdateInput{ListID: &deletedList.ID}); err == nil || !strings.Contains(err.Error(), "not found") {
			t.Fatalf("UpdateTask(deleted list) err = %v, want not found", err)
		}
		if err := st.SetTaskTags(ctx, baseTask.ID, []string{keepTag.ID, deletedTag.ID}); err == nil || !strings.Contains(err.Error(), "not found") {
			t.Fatalf("SetTaskTags(deleted tag) err = %v, want not found", err)
		}
	})

	t.Run("LegacyOrphanTaskEditsHealCleanly", func(t *testing.T) {
		orphanList, err := st.CreateList(ctx, ListInput{Name: "OrphanList"})
		if err != nil {
			t.Fatalf("CreateList(orphan) failed: %v", err)
		}
		orphanTag, err := st.CreateTag(ctx, TagInput{Name: "orphantag"})
		if err != nil {
			t.Fatalf("CreateTag(orphan) failed: %v", err)
		}
		orphanTask, err := st.CreateTaskWithInput(ctx, TaskCreateInput{
			Title:  "Original orphan title",
			ListID: &orphanList.ID,
			TagIDs: []string{keepTag.ID, orphanTag.ID},
		})
		if err != nil {
			t.Fatalf("CreateTaskWithInput(orphan) failed: %v", err)
		}
		delAt := orphanTask.UpdatedAtMs + 5000
		applyRemoteListState(t, st, orphanList, 30, delAt, "remote", true)
		applyRemoteTagState(t, st, orphanTag, 31, delAt, "remote", true)

		rawBefore, err := st.db.Query(ctx, `SELECT list_id FROM tasks WHERE id = ?`, orphanTask.ID)
		if err != nil || len(rawBefore.Values) != 1 || asString(rawBefore.Values[0][0]) != orphanList.ID {
			t.Fatalf("expected raw tasks.list_id=%q before UpdateTask, got %+v (err=%v)", orphanList.ID, rawBefore.Values, err)
		}
		renamed := "Edited orphan title"
		updated, err := st.UpdateTask(ctx, orphanTask.ID, TaskUpdateInput{Title: &renamed})
		if err != nil || updated.Title != renamed || updated.ListID != nil {
			t.Fatalf("UpdateTask(orphan) = (%+v, %v), want Title=%q ListID=nil", updated, err, renamed)
		}
		rawAfter, err := st.db.Query(ctx, `SELECT list_id FROM tasks WHERE id = ?`, orphanTask.ID)
		if err != nil || len(rawAfter.Values) != 1 || rawAfter.Values[0][0] != nil {
			t.Fatalf("expected raw tasks.list_id to heal to NULL after UpdateTask, got %+v (err=%v)", rawAfter.Values, err)
		}

		if err := st.SetTaskTags(ctx, orphanTask.ID, []string{keepTag.ID}); err != nil {
			t.Fatalf("SetTaskTags(keepTag on orphaned task) failed: %v", err)
		}
		staleTagRow, err := st.db.Query(ctx, `SELECT deleted_at_ms FROM task_tags WHERE task_id = ? AND tag_id = ?`, orphanTask.ID, orphanTag.ID)
		if err != nil || len(staleTagRow.Values) != 1 || staleTagRow.Values[0][0] == nil {
			t.Fatalf("expected SetTaskTags to tombstone stale orphanTag association, got %+v (err=%v)", staleTagRow.Values, err)
		}
	})
}

func TestSoftDeleteReferentialExportFocusAndV3ReadOnlyCompat(t *testing.T) {
	ctx := context.Background()

	t.Run("FocusSessionPreservationAndExportProjection", func(t *testing.T) {
		st, err := Open(ctx, ":memory:")
		if err != nil {
			t.Fatalf("Open failed: %v", err)
		}
		defer st.Close()

		activeTask, err := st.CreateTask(ctx, "Active focus task")
		if err != nil {
			t.Fatalf("CreateTask(active) failed: %v", err)
		}
		deletedTask, err := st.CreateTask(ctx, "Deleted focus task")
		if err != nil {
			t.Fatalf("CreateTask(deleted) failed: %v", err)
		}
		nowMs := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC).UnixMilli()
		if _, err := st.SaveFocusSession(ctx, domain.FocusSession{
			TaskID: &activeTask.ID, Mode: domain.FocusModePomodoro,
			PlannedSec: 1500, ActualSec: 1500, StartedAtMs: nowMs - 1500_000, EndedAtMs: nowMs,
			Status: domain.FocusStatusCompleted,
		}); err != nil {
			t.Fatalf("SaveFocusSession(active) failed: %v", err)
		}
		if err := st.DeleteTask(ctx, deletedTask.ID); err != nil {
			t.Fatalf("DeleteTask failed: %v", err)
		}
		if _, err := st.SaveFocusSession(ctx, domain.FocusSession{
			TaskID: &deletedTask.ID, Mode: domain.FocusModePomodoro,
			PlannedSec: 1500, ActualSec: 1500, StartedAtMs: nowMs, EndedAtMs: nowMs + 1500_000,
			Status: domain.FocusStatusCompleted,
		}); err != nil {
			t.Fatalf("SaveFocusSession(deleted task) failed: %v", err)
		}

		focusRows, err := st.ListFocusSessionsWithTitleSince(ctx, nowMs-2000_000)
		if err != nil || len(focusRows) != 2 {
			t.Fatalf("ListFocusSessionsWithTitleSince = (%+v, %v), want 2 rows", focusRows, err)
		}
		foundDeletedTitle := false
		for _, r := range focusRows {
			if r.TaskID != nil && *r.TaskID == deletedTask.ID && r.TaskTitle == "Deleted focus task" {
				foundDeletedTitle = true
			}
		}
		if !foundDeletedTitle {
			t.Fatalf("expected historical focus title preserved, got %+v", focusRows)
		}

		exported, err := st.ExportSnapshot(ctx, "test")
		if err != nil {
			t.Fatalf("ExportSnapshot failed: %v", err)
		}
		snap, err := ParseAndValidateSnapshot([]byte(exported.JSON))
		if err != nil {
			t.Fatalf("ParseAndValidateSnapshot failed: %v", err)
		}
		if len(snap.FocusSessions) != 2 {
			t.Fatalf("exported focus count = %d, want 2", len(snap.FocusSessions))
		}
		if snap.FocusSessions[0].TaskID == nil || *snap.FocusSessions[0].TaskID != activeTask.ID {
			t.Fatalf("active focus session TaskID = %v, want %s", snap.FocusSessions[0].TaskID, activeTask.ID)
		}
		if snap.FocusSessions[1].TaskID != nil {
			t.Fatalf("exported focus session leaked deleted TaskID = %q", *snap.FocusSessions[1].TaskID)
		}

		importedStore, err := Open(ctx, ":memory:")
		if err != nil {
			t.Fatalf("Open(importedStore) failed: %v", err)
		}
		defer importedStore.Close()
		impRes, err := importedStore.ImportSnapshot(ctx, []byte(exported.JSON), ImportConflictSkip)
		if err != nil || impRes.TasksImported != 1 || impRes.FocusImported != 2 {
			t.Fatalf("ImportSnapshot = (%+v, %v), want 1 task and 2 focus sessions", impRes, err)
		}

		// Verify TaskListID projects active list and maps soft-deleted lists to nil.
		activeList, err := st.CreateList(ctx, ListInput{Name: "FocusList"})
		if err != nil {
			t.Fatal(err)
		}
		deletedList, err := st.CreateList(ctx, ListInput{Name: "DeletedFocusList"})
		if err != nil {
			t.Fatal(err)
		}
		listTask, err := st.CreateTaskWithInput(ctx, TaskCreateInput{Title: "Active list focus", ListID: &activeList.ID})
		if err != nil {
			t.Fatal(err)
		}
		delListTask, err := st.CreateTaskWithInput(ctx, TaskCreateInput{Title: "Deleted list focus", ListID: &deletedList.ID})
		if err != nil {
			t.Fatal(err)
		}
		if err := st.DeleteList(ctx, deletedList.ID); err != nil {
			t.Fatal(err)
		}
		for _, tid := range []string{listTask.ID, delListTask.ID} {
			id := tid
			if _, err := st.SaveFocusSession(ctx, domain.FocusSession{
				TaskID: &id, Mode: domain.FocusModePomodoro,
				PlannedSec: 600, ActualSec: 600, StartedAtMs: nowMs, EndedAtMs: nowMs + 600_000,
				Status: domain.FocusStatusCompleted,
			}); err != nil {
				t.Fatal(err)
			}
		}
		focusWithLists, err := st.ListFocusSessionsWithTitleSince(ctx, nowMs-2000_000)
		if err != nil {
			t.Fatal(err)
		}
		sawActiveList, sawNilDeletedList := false, false
		for _, r := range focusWithLists {
			if r.TaskID != nil && *r.TaskID == listTask.ID && r.TaskListID != nil && *r.TaskListID == activeList.ID {
				sawActiveList = true
			}
			if r.TaskID != nil && *r.TaskID == delListTask.ID && r.TaskListID == nil {
				sawNilDeletedList = true
			}
		}
		if !sawActiveList || !sawNilDeletedList {
			t.Fatalf("TaskListID projection failed: sawActiveList=%v sawNilDeletedList=%v rows=%+v", sawActiveList, sawNilDeletedList, focusWithLists)
		}
	})

	t.Run("V3OpenReadOnlyProjectsActiveList", func(t *testing.T) {
		v3Path := filepath.Join(t.TempDir(), "v3.db")
		rawDB, err := sqlite.Open(ctx, v3Path, sqlite.OpenOptions{})
		if err != nil {
			t.Fatalf("sqlite.Open v3 failed: %v", err)
		}
		for _, m := range migrations[:3] {
			for _, stmt := range m.statements {
				if _, err := rawDB.Execute(ctx, stmt); err != nil {
					t.Fatalf("apply v%d stmt failed: %v", m.version, err)
				}
			}
		}
		if _, err := rawDB.Execute(ctx, `INSERT INTO lists (id, name, color, icon, sort_order, archived, updated_at_ms, updated_by_device, deleted_at_ms, server_seq) VALUES ('l-del', 'Old', '#000', '', 1, 0, 100, 'dev', 200, 1)`); err != nil {
			t.Fatalf("insert v3 deleted list failed: %v", err)
		}
		if _, err := rawDB.Execute(ctx, `INSERT INTO tasks (id, list_id, title, notes, status, priority, due_at_ms, due_all_day, due_tz, remind_at_ms, recurrence_rule, completed_at_ms, sort_order, created_at_ms, updated_at_ms, updated_by_device, deleted_at_ms, server_seq) VALUES ('t-v3', 'l-del', 'Legacy V3', '', 'todo', 0, NULL, 0, '', NULL, '', NULL, 1, 100, 100, 'dev', NULL, 1)`); err != nil {
			t.Fatalf("insert v3 task failed: %v", err)
		}
		if err := rawDB.Close(); err != nil {
			t.Fatalf("close v3 db failed: %v", err)
		}

		ro, err := OpenReadOnly(ctx, v3Path)
		if err != nil {
			t.Fatalf("OpenReadOnly(v3) failed: %v", err)
		}
		defer ro.Close()
		roTasks, err := ro.ListTasks(ctx)
		if err != nil {
			t.Fatalf("v3 OpenReadOnly ListTasks failed: %v", err)
		}
		assertProjectedListIDs(t, "v3 ListTasks", roTasks, map[string]string{"t-v3": ""})
		roDetail, err := ro.GetTaskDetail(ctx, "t-v3")
		if err != nil || roDetail.ListID != nil {
			t.Fatalf("v3 OpenReadOnly GetTaskDetail = (%+v, %v), want ListID=nil", roDetail, err)
		}
		roInbox, err := ro.QueryTasks(ctx, TaskFilter{View: domain.ViewInbox, Timezone: "UTC"})
		if err != nil || len(roInbox) != 1 || roInbox[0].ID != "t-v3" || roInbox[0].ListID != nil {
			t.Fatalf("v3 OpenReadOnly QueryTasks(ViewInbox) = (%+v, %v), want [t-v3 with ListID=nil]", roInbox, err)
		}
		roExport, err := ro.ExportSnapshot(ctx, "test")
		if err != nil {
			t.Fatalf("v3 OpenReadOnly ExportSnapshot failed: %v", err)
		}
		roSnap, err := ParseAndValidateSnapshot([]byte(roExport.JSON))
		if err != nil {
			t.Fatalf("ParseAndValidateSnapshot(v3) failed: %v", err)
		}
		assertProjectedListIDs(t, "v3 ExportSnapshot", roSnap.Tasks, map[string]string{"t-v3": ""})
	})
}
