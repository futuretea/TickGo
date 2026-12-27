package store

import (
	"context"
	"testing"
	"time"

	"github.com/futuretea/tickgo/internal/domain"
)

func TestFocusStatsAndPendingReminders(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer st.Close()

	now := time.Date(2026, 6, 15, 14, 0, 0, 0, time.UTC)
	remindAt := now.Add(-1 * time.Minute).UnixMilli()
	task, err := st.CreateTaskWithInput(ctx, TaskCreateInput{
		Title:      "Call dentist",
		RemindAtMs: &remindAt,
	})
	if err != nil {
		t.Fatalf("CreateTaskWithInput failed: %v", err)
	}

	due, err := st.PendingDueReminders(ctx, now.UnixMilli())
	if err != nil || len(due) != 1 || due[0].TaskID != task.ID {
		t.Fatalf("PendingDueReminders = (%+v, %v), want 1 item", due, err)
	}
	if err := st.MarkReminderFired(ctx, task.ID, remindAt, now.UnixMilli()); err != nil {
		t.Fatalf("MarkReminderFired failed: %v", err)
	}
	dueAfter, err := st.PendingDueReminders(ctx, now.UnixMilli())
	if err != nil || len(dueAfter) != 0 {
		t.Fatalf("PendingDueReminders after mark = (%+v, %v), want 0", dueAfter, err)
	}

	// Rescheduling reminder allows firing again at the new time.
	newRemind := now.Add(5 * time.Minute).UnixMilli()
	if _, err := st.UpdateTask(ctx, task.ID, TaskUpdateInput{RemindAtMs: &newRemind}); err != nil {
		t.Fatalf("UpdateTask failed: %v", err)
	}
	dueRescheduled, err := st.PendingDueReminders(ctx, newRemind+1000)
	if err != nil || len(dueRescheduled) != 1 {
		t.Fatalf("PendingDueReminders after reschedule = (%+v, %v), want 1", dueRescheduled, err)
	}

	// Focus session stats
	todayStart := now.Add(-30 * time.Minute).UnixMilli()
	if _, err := st.SaveFocusSession(ctx, domain.FocusSession{
		TaskID:      &task.ID,
		Mode:        domain.FocusModePomodoro,
		PlannedSec:  1500,
		ActualSec:   1500,
		StartedAtMs: todayStart,
		EndedAtMs:   now.UnixMilli(),
		Status:      domain.FocusStatusCompleted,
	}); err != nil {
		t.Fatalf("SaveFocusSession today failed: %v", err)
	}
	threeDaysAgo := now.AddDate(0, 0, -3).UnixMilli()
	if _, err := st.SaveFocusSession(ctx, domain.FocusSession{
		Mode:        domain.FocusModePomodoro,
		PlannedSec:  1500,
		ActualSec:   900,
		StartedAtMs: threeDaysAgo,
		EndedAtMs:   threeDaysAgo + 900_000,
		Status:      domain.FocusStatusAborted,
	}); err != nil {
		t.Fatalf("SaveFocusSession week failed: %v", err)
	}

	stats, err := st.FocusStats(ctx, now.UnixMilli(), "UTC")
	if err != nil {
		t.Fatalf("FocusStats failed: %v", err)
	}
	if stats.TodayCount != 1 || stats.TodaySec != 1500 || stats.WeekCount != 2 || stats.WeekSec != 2400 {
		t.Fatalf("unexpected FocusStats: %+v", stats)
	}
}

func TestQuickAddTaskCreatesMissingTags(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer st.Close()

	now := time.Date(2026, 6, 15, 10, 0, 0, 0, time.UTC).UnixMilli()
	task, err := st.QuickAddTask(ctx, "整理需求文档 !高 #产品 今天", now, "UTC")
	if err != nil {
		t.Fatalf("QuickAddTask failed: %v", err)
	}
	if task.Title != "整理需求文档" || task.Priority != domain.PriorityHigh || task.DueAtMs == nil {
		t.Fatalf("unexpected quick-add task: %+v", task)
	}
	detail, err := st.GetTaskDetail(ctx, task.ID)
	if err != nil || len(detail.TagIDs) != 1 {
		t.Fatalf("expected 1 tag attached, got %+v (err=%v)", detail, err)
	}
}
