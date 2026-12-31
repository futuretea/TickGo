package store

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/futuretea/tickgo/internal/domain"
	"github.com/futuretea/tickgo/internal/syncproto"
)

func TestUndoTaskCompleteRecurringAtomicCascade(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer st.Close()

	tag, err := st.CreateTag(ctx, TagInput{Name: "例会"})
	if err != nil {
		t.Fatalf("CreateTag failed: %v", err)
	}
	dueMs := time.Date(2026, 6, 15, 18, 0, 0, 0, time.UTC).UnixMilli()
	weeklyRule, err := (&domain.Recurrence{Freq: domain.FreqWeekly, Interval: 1}).Encode()
	if err != nil {
		t.Fatalf("Encode recurrence failed: %v", err)
	}
	orig, err := st.CreateTaskWithInput(ctx, TaskCreateInput{
		Title:          "每周复盘",
		Priority:       domain.PriorityMedium,
		DueAtMs:        &dueMs,
		DueTZ:          "UTC",
		RecurrenceRule: weeklyRule,
		TagIDs:         []string{tag.ID},
	})
	if err != nil {
		t.Fatalf("CreateTaskWithInput failed: %v", err)
	}
	if _, err := st.CreateSubtask(ctx, orig.ID, "整理本周进展"); err != nil {
		t.Fatalf("CreateSubtask failed: %v", err)
	}

	completed, err := st.ToggleTaskComplete(ctx, orig.ID, "UTC")
	if err != nil {
		t.Fatalf("ToggleTaskComplete failed: %v", err)
	}
	if completed.Task.Status != domain.StatusDone || completed.SpawnedTask == nil {
		t.Fatalf("expected done task and spawned occurrence, got %+v", completed)
	}
	spawnedID := completed.SpawnedTask.ID

	undoRes, err := st.UndoTaskComplete(ctx, orig.ID, spawnedID, completed.SpawnedTask.UpdatedAtMs, domain.StatusTodo)
	if err != nil {
		t.Fatalf("UndoTaskComplete failed: %v", err)
	}
	if undoRes.Task.Status != domain.StatusTodo || undoRes.Task.CompletedAtMs != nil {
		t.Fatalf("expected restored todo task, got %+v", undoRes.Task)
	}
	if undoRes.Task.UpdatedAtMs <= completed.Task.UpdatedAtMs {
		t.Fatalf("expected monotonic updatedAtMs > %d, got %d", completed.Task.UpdatedAtMs, undoRes.Task.UpdatedAtMs)
	}
	if !undoRes.SpawnedDeleted || undoRes.SpawnedRetained {
		t.Fatalf("expected spawned task deleted, got %+v", undoRes)
	}

	// Spawned task should no longer be active or present in FTS.
	if _, err := st.GetTaskDetail(ctx, spawnedID); err == nil {
		t.Fatalf("expected spawned task %s to be soft-deleted", spawnedID)
	}
	searchMatches, err := st.QueryTasks(ctx, TaskFilter{View: domain.ViewAll, SearchQuery: "每周复盘"})
	if err != nil || len(searchMatches) != 1 || searchMatches[0].ID != orig.ID {
		t.Fatalf("expected only original task in FTS search after undo, got (%+v, %v)", searchMatches, err)
	}

	// Restored original task plus spawned task/subtask/task_tag tombstones must be in sync_outbox.
	outbox, err := st.ReadOutbox(ctx, 100)
	if err != nil {
		t.Fatalf("ReadOutbox failed: %v", err)
	}
	var foundRestoredOrig, foundSpawnedTombstone, foundSubtaskTombstone, foundTaskTagTombstone bool
	for _, entry := range outbox {
		if entry.EntityType == syncproto.EntityTask && entry.EntityID == orig.ID && entry.DeletedAtMs == nil && entry.UpdatedAtMs == undoRes.Task.UpdatedAtMs {
			foundRestoredOrig = true
		}
		if entry.EntityType == syncproto.EntityTask && entry.EntityID == spawnedID && entry.DeletedAtMs != nil {
			foundSpawnedTombstone = true
		}
		if entry.EntityType == syncproto.EntitySubtask && entry.DeletedAtMs != nil {
			foundSubtaskTombstone = true
		}
		if entry.EntityType == syncproto.EntityTaskTag && entry.EntityID == taskTagKey(spawnedID, tag.ID) && entry.DeletedAtMs != nil {
			foundTaskTagTombstone = true
		}
	}
	if !foundRestoredOrig || !foundSpawnedTombstone || !foundSubtaskTombstone || !foundTaskTagTombstone {
		t.Fatalf(
			"outbox incomplete: restoredOrig=%v spawned=%v sub=%v taskTag=%v",
			foundRestoredOrig, foundSpawnedTombstone, foundSubtaskTombstone, foundTaskTagTombstone,
		)
	}
}

func TestUndoTaskCompleteRetainsModifiedSpawnedTask(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer st.Close()

	tagA, err := st.CreateTag(ctx, TagInput{Name: "站会"})
	if err != nil {
		t.Fatal(err)
	}
	tagB, err := st.CreateTag(ctx, TagInput{Name: "加急"})
	if err != nil {
		t.Fatal(err)
	}
	dueMs := time.Date(2026, 6, 15, 18, 0, 0, 0, time.UTC).UnixMilli()
	dailyRule, err := (&domain.Recurrence{Freq: domain.FreqDaily, Interval: 1}).Encode()
	if err != nil {
		t.Fatalf("Encode recurrence failed: %v", err)
	}
	orig, err := st.CreateTaskWithInput(ctx, TaskCreateInput{
		Title:          "每日站会",
		DueAtMs:        &dueMs,
		DueTZ:          "UTC",
		RecurrenceRule: dailyRule,
		TagIDs:         []string{tagA.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateSubtask(ctx, orig.ID, "同步阻塞项"); err != nil {
		t.Fatal(err)
	}

	spawnAndMutate := func(name string, mutate func(spawnedID string)) {
		t.Helper()
		completed, err := st.ToggleTaskComplete(ctx, orig.ID, "UTC")
		if err != nil || completed.SpawnedTask == nil {
			t.Fatalf("%s: ToggleTaskComplete = (%+v, %v)", name, completed, err)
		}
		spawnedID := completed.SpawnedTask.ID
		mutate(spawnedID)
		res, err := st.UndoTaskComplete(ctx, orig.ID, spawnedID, completed.SpawnedTask.UpdatedAtMs, domain.StatusTodo)
		if err != nil {
			t.Fatalf("%s: UndoTaskComplete failed: %v", name, err)
		}
		if res.Task.Status != domain.StatusTodo || res.SpawnedDeleted || !res.SpawnedRetained {
			t.Fatalf("%s: expected spawned retained, got %+v", name, res)
		}
		if _, err := st.GetTaskDetail(ctx, spawnedID); err != nil {
			t.Fatalf("%s: retained spawned task should stay active: %v", name, err)
		}
	}

	spawnAndMutate("title-edit", func(spawnedID string) {
		editedTitle := "每日站会（已调整议题）"
		if _, err := st.UpdateTask(ctx, spawnedID, TaskUpdateInput{Title: &editedTitle}); err != nil {
			t.Fatal(err)
		}
	})
	spawnAndMutate("subtask-added", func(spawnedID string) {
		if _, err := st.CreateSubtask(ctx, spawnedID, "补充新议题"); err != nil {
			t.Fatal(err)
		}
	})
	spawnAndMutate("subtask-renamed", func(spawnedID string) {
		detail, err := st.GetTaskDetail(ctx, spawnedID)
		if err != nil || len(detail.Subtasks) != 1 {
			t.Fatalf("expected cloned subtask, got (%+v, %v)", detail, err)
		}
		if _, err := st.UpdateSubtaskTitle(ctx, detail.Subtasks[0].ID, "改名后的子任务"); err != nil {
			t.Fatal(err)
		}
	})
	spawnAndMutate("subtask-toggled-and-untoggled", func(spawnedID string) {
		detail, err := st.GetTaskDetail(ctx, spawnedID)
		if err != nil || len(detail.Subtasks) != 1 {
			t.Fatalf("expected cloned subtask, got (%+v, %v)", detail, err)
		}
		if _, err := st.ToggleSubtask(ctx, detail.Subtasks[0].ID); err != nil {
			t.Fatal(err)
		}
		if _, err := st.ToggleSubtask(ctx, detail.Subtasks[0].ID); err != nil {
			t.Fatal(err)
		}
	})
	spawnAndMutate("subtask-deleted", func(spawnedID string) {
		detail, err := st.GetTaskDetail(ctx, spawnedID)
		if err != nil || len(detail.Subtasks) != 1 {
			t.Fatalf("expected cloned subtask, got (%+v, %v)", detail, err)
		}
		if err := st.DeleteSubtask(ctx, detail.Subtasks[0].ID); err != nil {
			t.Fatal(err)
		}
	})
	spawnAndMutate("tag-modified", func(spawnedID string) {
		if err := st.SetTaskTags(ctx, spawnedID, []string{tagA.ID, tagB.ID}); err != nil {
			t.Fatal(err)
		}
	})
	spawnAndMutate("focus-session-recorded", func(spawnedID string) {
		if _, err := st.SaveFocusSession(ctx, domain.FocusSession{
			TaskID:     &spawnedID,
			PlannedSec: 1500,
			ActualSec:  300,
		}); err != nil {
			t.Fatal(err)
		}
	})
}

func TestUndoTaskCompleteValidatesPriorStatusAndIdempotency(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer st.Close()

	orig, err := st.CreateTaskWithInput(ctx, TaskCreateInput{Title: "测试任务"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.UndoTaskComplete(ctx, orig.ID, "", 0, domain.StatusDone); err == nil || !strings.Contains(err.Error(), "invalid prior status") {
		t.Fatalf("expected invalid prior status error, got %v", err)
	}
	res, err := st.UndoTaskComplete(ctx, orig.ID, "nonexistent-spawned-id", 123, domain.StatusWontDo)
	if err != nil {
		t.Fatalf("UndoTaskComplete wont_do failed: %v", err)
	}
	if res.Task.Status != domain.StatusWontDo || res.Task.CompletedAtMs == nil || res.SpawnedDeleted || res.SpawnedRetained {
		t.Fatalf("unexpected wont_do restore result: %+v", res)
	}
}
