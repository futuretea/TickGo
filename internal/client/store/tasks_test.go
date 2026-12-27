package store

import (
	"context"
	"testing"
	"time"

	"github.com/futuretea/tickgo/internal/domain"
)

func TestListsTagsSubtasksAndSmartViews(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer st.Close()

	workList, err := st.CreateList(ctx, ListInput{Name: "Work", Color: "#ef4444"})
	if err != nil {
		t.Fatalf("CreateList failed: %v", err)
	}
	tagUrgent, err := st.CreateTag(ctx, TagInput{Name: "#Urgent"})
	if err != nil {
		t.Fatalf("CreateTag failed: %v", err)
	}
	// Duplicate normalized tag returns existing tag instead of failing.
	tagDup, err := st.CreateTag(ctx, TagInput{Name: "urgent"})
	if err != nil || tagDup.ID != tagUrgent.ID {
		t.Fatalf("expected deduplicated tag ID %s, got (%+v, %v)", tagUrgent.ID, tagDup, err)
	}

	now := time.Date(2026, 6, 15, 10, 0, 0, 0, time.UTC)
	yesterdayMs := now.AddDate(0, 0, -1).UnixMilli()
	in3DaysMs := now.AddDate(0, 0, 3).UnixMilli()
	in10DaysMs := now.AddDate(0, 0, 10).UnixMilli()

	// Inbox task (overdue)
	tInbox, err := st.CreateTaskWithInput(ctx, TaskCreateInput{
		Title:    "去超市买牛奶",
		Priority: domain.PriorityHigh,
		DueAtMs:  &yesterdayMs,
		TagIDs:   []string{tagUrgent.ID},
	})
	if err != nil {
		t.Fatalf("CreateTaskWithInput inbox failed: %v", err)
	}

	// Work list task due in 3 days
	tWork, err := st.CreateTaskWithInput(ctx, TaskCreateInput{
		ListID:   &workList.ID,
		Title:    "Prepare C++ benchmark report",
		Notes:    "Include latency P99 numbers",
		Priority: domain.PriorityMedium,
		DueAtMs:  &in3DaysMs,
	})
	if err != nil {
		t.Fatalf("CreateTaskWithInput work failed: %v", err)
	}

	// Work list task due in 10 days
	if _, err := st.CreateTaskWithInput(ctx, TaskCreateInput{
		ListID:   &workList.ID,
		Title:    "Quarterly roadmap",
		Priority: domain.PriorityLow,
		DueAtMs:  &in10DaysMs,
	}); err != nil {
		t.Fatalf("CreateTaskWithInput far future failed: %v", err)
	}

	// Subtasks on tInbox
	s1, err := st.CreateSubtask(ctx, tInbox.ID, "全脂牛奶")
	if err != nil {
		t.Fatalf("CreateSubtask 1 failed: %v", err)
	}
	if _, err := st.CreateSubtask(ctx, tInbox.ID, "燕麦奶"); err != nil {
		t.Fatalf("CreateSubtask 2 failed: %v", err)
	}
	if _, err := st.ToggleSubtask(ctx, s1.ID); err != nil {
		t.Fatalf("ToggleSubtask failed: %v", err)
	}

	// Smart views
	todayViews, err := st.QueryTasks(ctx, TaskFilter{View: domain.ViewToday, NowMs: now.UnixMilli(), Timezone: "UTC"})
	if err != nil || len(todayViews) != 1 || todayViews[0].ID != tInbox.ID {
		t.Fatalf("Today view = (%+v, %v), want [tInbox]", todayViews, err)
	}
	if todayViews[0].SubtaskCount != 2 || todayViews[0].SubtaskDoneCount != 1 {
		t.Fatalf("subtask counts = %d/%d, want 1/2", todayViews[0].SubtaskDoneCount, todayViews[0].SubtaskCount)
	}
	if len(todayViews[0].TagIDs) != 1 || todayViews[0].TagIDs[0] != tagUrgent.ID {
		t.Fatalf("tagIds = %v, want [%s]", todayViews[0].TagIDs, tagUrgent.ID)
	}

	next7Views, err := st.QueryTasks(ctx, TaskFilter{View: domain.ViewNext7Days, NowMs: now.UnixMilli(), Timezone: "UTC"})
	if err != nil || len(next7Views) != 2 {
		t.Fatalf("Next7Days count = %d (err=%v), want 2", len(next7Views), err)
	}

	// Search: Chinese 2-char query AND English with special punctuation (C++)
	cnRes, err := st.QueryTasks(ctx, TaskFilter{View: domain.ViewAll, SearchQuery: "牛奶"})
	if err != nil || len(cnRes) != 1 || cnRes[0].ID != tInbox.ID {
		t.Fatalf("Chinese search '牛奶' = (%+v, %v), want [tInbox]", cnRes, err)
	}
	cppRes, err := st.QueryTasks(ctx, TaskFilter{View: domain.ViewAll, SearchQuery: "C++"})
	if err != nil || len(cppRes) != 1 || cppRes[0].ID != tWork.ID {
		t.Fatalf("Special-char search 'C++' = (%+v, %v), want [tWork]", cppRes, err)
	}

	// Sidebar counts
	counts, err := st.SidebarCounts(ctx, now.UnixMilli(), "UTC")
	if err != nil {
		t.Fatalf("SidebarCounts failed: %v", err)
	}
	if counts.Inbox != 1 || counts.Today != 1 || counts.Next7Days != 2 || counts.All != 3 || counts.ByList[workList.ID] != 2 || counts.ByTag[tagUrgent.ID] != 1 {
		t.Fatalf("unexpected sidebar counts: %+v", counts)
	}

	// Deleting Work list moves its tasks back to Inbox instead of dropping them.
	if err := st.DeleteList(ctx, workList.ID); err != nil {
		t.Fatalf("DeleteList failed: %v", err)
	}
	inboxAfter, err := st.QueryTasks(ctx, TaskFilter{View: domain.ViewInbox})
	if err != nil || len(inboxAfter) != 3 {
		t.Fatalf("Inbox count after DeleteList = %d (err=%v), want 3", len(inboxAfter), err)
	}
}

func TestRecurringTaskCompletionSpawnsNextOccurrence(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer st.Close()

	tag, err := st.CreateTag(ctx, TagInput{Name: "Weekly"})
	if err != nil {
		t.Fatalf("CreateTag failed: %v", err)
	}

	due := time.Date(2026, 6, 15, 17, 0, 0, 0, time.UTC).UnixMilli()
	remind := due - int64(30*time.Minute/time.Millisecond)
	ruleStr, err := (&domain.Recurrence{Freq: domain.FreqWeekly, Interval: 1}).Encode()
	if err != nil {
		t.Fatalf("Encode recurrence failed: %v", err)
	}

	task, err := st.CreateTaskWithInput(ctx, TaskCreateInput{
		Title:          "Write weekly status update",
		Priority:       domain.PriorityHigh,
		DueAtMs:        &due,
		DueTZ:          "UTC",
		RemindAtMs:     &remind,
		RecurrenceRule: ruleStr,
		TagIDs:         []string{tag.ID},
	})
	if err != nil {
		t.Fatalf("CreateTaskWithInput failed: %v", err)
	}
	sub, err := st.CreateSubtask(ctx, task.ID, "Collect metrics")
	if err != nil {
		t.Fatalf("CreateSubtask failed: %v", err)
	}
	if _, err := st.ToggleSubtask(ctx, sub.ID); err != nil {
		t.Fatalf("ToggleSubtask failed: %v", err)
	}

	res, err := st.ToggleTaskComplete(ctx, task.ID, "UTC")
	if err != nil {
		t.Fatalf("ToggleTaskComplete failed: %v", err)
	}
	if res.Task.Status != domain.StatusDone || res.SpawnedTask == nil {
		t.Fatalf("expected done task and spawned next occurrence, got %+v", res)
	}

	wantNextDue := time.Date(2026, 6, 22, 17, 0, 0, 0, time.UTC).UnixMilli()
	if res.SpawnedTask.DueAtMs == nil || *res.SpawnedTask.DueAtMs != wantNextDue {
		t.Fatalf("spawned DueAtMs = %v, want %d", res.SpawnedTask.DueAtMs, wantNextDue)
	}
	wantNextRemind := wantNextDue - int64(30*time.Minute/time.Millisecond)
	if res.SpawnedTask.RemindAtMs == nil || *res.SpawnedTask.RemindAtMs != wantNextRemind {
		t.Fatalf("spawned RemindAtMs = %v, want %d", res.SpawnedTask.RemindAtMs, wantNextRemind)
	}

	detail, err := st.GetTaskDetail(ctx, res.SpawnedTask.ID)
	if err != nil {
		t.Fatalf("GetTaskDetail spawned failed: %v", err)
	}
	if len(detail.TagIDs) != 1 || detail.TagIDs[0] != tag.ID {
		t.Fatalf("spawned tagIds = %v, want [%s]", detail.TagIDs, tag.ID)
	}
	if len(detail.Subtasks) != 1 || detail.Subtasks[0].Done {
		t.Fatalf("expected 1 unchecked copied subtask, got %+v", detail.Subtasks)
	}
}
