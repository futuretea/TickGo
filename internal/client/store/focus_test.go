package store

import (
	"context"
	"strings"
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

	// Marking a task wont_do suppresses its due reminder; restoring to todo re-enables it.
	wontStatus := domain.StatusWontDo
	if _, err := st.UpdateTask(ctx, task.ID, TaskUpdateInput{Status: &wontStatus}); err != nil {
		t.Fatalf("UpdateTask wont_do failed: %v", err)
	}
	dueWhileWontDo, err := st.PendingDueReminders(ctx, newRemind+1000)
	if err != nil || len(dueWhileWontDo) != 0 {
		t.Fatalf("PendingDueReminders for wont_do = (%+v, %v), want 0", dueWhileWontDo, err)
	}
	todoStatus := domain.StatusTodo
	if _, err := st.UpdateTask(ctx, task.ID, TaskUpdateInput{Status: &todoStatus}); err != nil {
		t.Fatalf("UpdateTask restore todo failed: %v", err)
	}
	dueAfterRestore, err := st.PendingDueReminders(ctx, newRemind+1000)
	if err != nil || len(dueAfterRestore) != 1 {
		t.Fatalf("PendingDueReminders after restore = (%+v, %v), want 1", dueAfterRestore, err)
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
	task, err := st.QuickAddTask(ctx, QuickAddInput{
		RawText:  "整理需求文档 !高 #产品 今天",
		NowMs:    now,
		Timezone: "UTC",
	})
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

func TestQuickAddTaskContextInheritanceAndValidation(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer st.Close()

	workList, err := st.CreateList(ctx, ListInput{Name: "工作", Color: "#6366f1"})
	if err != nil {
		t.Fatalf("CreateList failed: %v", err)
	}
	focusTag, err := st.CreateTag(ctx, TagInput{Name: "深度专注"})
	if err != nil {
		t.Fatalf("CreateTag failed: %v", err)
	}

	now := time.Date(2026, 6, 15, 10, 0, 0, 0, time.UTC).UnixMilli()
	defaultDue := domain.EndOfDayMs(now, "UTC", 0)
	tomorrowDue := domain.EndOfDayMs(now, "UTC", 1)

	// 1. Whitespace-only input must fail validation without creating tasks or tags.
	if _, err := st.QuickAddTask(ctx, QuickAddInput{
		RawText:          "   ",
		NowMs:            now,
		Timezone:         "UTC",
		DefaultListID:    &workList.ID,
		DefaultTagIDs:    []string{focusTag.ID},
		DefaultPriority:  domain.PriorityMedium,
		DefaultDueAtMs:   &defaultDue,
		DefaultDueAllDay: true,
	}); err == nil {
		t.Fatal("expected error for whitespace-only quick-add input")
	}
	tasksAfterEmpty, err := st.QueryTasks(ctx, TaskFilter{View: domain.ViewAll, Timezone: "UTC"})
	if err != nil || len(tasksAfterEmpty) != 0 {
		t.Fatalf("expected 0 tasks after empty quick-add, got %d (err=%v)", len(tasksAfterEmpty), err)
	}
	tagsAfterEmpty, err := st.ListTags(ctx)
	if err != nil || len(tagsAfterEmpty) != 1 {
		t.Fatalf("expected only original 1 tag after empty quick-add, got %d (err=%v)", len(tagsAfterEmpty), err)
	}

	// 2. Context defaults are inherited when inline tokens omit them.
	inherited, err := st.QuickAddTask(ctx, QuickAddInput{
		RawText:          "核对发版清单",
		NowMs:            now,
		Timezone:         "UTC",
		DefaultListID:    &workList.ID,
		DefaultPriority:  domain.PriorityMedium,
		DefaultDueAtMs:   &defaultDue,
		DefaultDueAllDay: true,
		DefaultTagIDs:    []string{focusTag.ID, focusTag.ID, ""},
	})
	if err != nil {
		t.Fatalf("QuickAddTask(inherited) failed: %v", err)
	}
	if inherited.ListID == nil || *inherited.ListID != workList.ID || inherited.Priority != domain.PriorityMedium {
		t.Fatalf("expected inherited list/priority, got %+v", inherited)
	}
	if inherited.DueAtMs == nil || *inherited.DueAtMs != defaultDue || !inherited.DueAllDay {
		t.Fatalf("expected inherited dueAtMs=%d allDay=true, got %+v", defaultDue, inherited)
	}
	inhDetail, err := st.GetTaskDetail(ctx, inherited.ID)
	if err != nil || len(inhDetail.TagIDs) != 1 || inhDetail.TagIDs[0] != focusTag.ID {
		t.Fatalf("expected 1 deduplicated default tag, got %+v (err=%v)", inhDetail.TagIDs, err)
	}

	// 3. Inline tokens override defaults and deduplicate overlapping inline/default tags.
	overridden, err := st.QuickAddTask(ctx, QuickAddInput{
		RawText:          "整理评审材料 !高 明天 #深度专注 #紧急",
		NowMs:            now,
		Timezone:         "UTC",
		DefaultListID:    &workList.ID,
		DefaultPriority:  domain.PriorityMedium,
		DefaultDueAtMs:   &defaultDue,
		DefaultDueAllDay: true,
		DefaultTagIDs:    []string{focusTag.ID},
	})
	if err != nil {
		t.Fatalf("QuickAddTask(overridden) failed: %v", err)
	}
	if overridden.Title != "整理评审材料" || overridden.ListID == nil || *overridden.ListID != workList.ID {
		t.Fatalf("unexpected title/list: %+v", overridden)
	}
	if overridden.Priority != domain.PriorityHigh {
		t.Fatalf("expected inline !高 to override default medium, got %d", overridden.Priority)
	}
	if overridden.DueAtMs == nil || *overridden.DueAtMs != tomorrowDue {
		t.Fatalf("expected inline 明天 (%d) to override default due (%d), got %v", tomorrowDue, defaultDue, overridden.DueAtMs)
	}
	ovrDetail, err := st.GetTaskDetail(ctx, overridden.ID)
	if err != nil || len(ovrDetail.TagIDs) != 2 {
		t.Fatalf("expected 2 deduplicated tags, got %+v (err=%v)", ovrDetail.TagIDs, err)
	}
}

func TestQuickAddExplicitNonePriorityAndInvalidDefaultPriority(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer st.Close()

	now := time.Date(2026, 6, 15, 10, 0, 0, 0, time.UTC).UnixMilli()

	// 1. Explicit none tokens (!0, !none, !NONE, !无, ！无) and last-token override (!高 !无)
	// MUST override non-zero DefaultPriority (e.g. Quadrant I-III or draft priority chip).
	overrideCases := []struct {
		name            string
		rawText         string
		defaultPriority domain.Priority
		wantTitle       string
		wantPriority    domain.Priority
	}{
		{name: "explicit_0_overrides_high", rawText: "整理收件箱 !0", defaultPriority: domain.PriorityHigh, wantTitle: "整理收件箱", wantPriority: domain.PriorityNone},
		{name: "explicit_none_overrides_high", rawText: "整理收件箱 !none", defaultPriority: domain.PriorityHigh, wantTitle: "整理收件箱", wantPriority: domain.PriorityNone},
		{name: "explicit_NONE_upper_overrides_med", rawText: "整理收件箱 !NONE", defaultPriority: domain.PriorityMedium, wantTitle: "整理收件箱", wantPriority: domain.PriorityNone},
		{name: "explicit_zh_overrides_high", rawText: "整理收件箱 !无", defaultPriority: domain.PriorityHigh, wantTitle: "整理收件箱", wantPriority: domain.PriorityNone},
		{name: "explicit_fullwidth_zh_overrides_low", rawText: "整理收件箱 ！无", defaultPriority: domain.PriorityLow, wantTitle: "整理收件箱", wantPriority: domain.PriorityNone},
		{name: "last_token_none_wins_over_high_and_default", rawText: "整理收件箱 !高 !无", defaultPriority: domain.PriorityMedium, wantTitle: "整理收件箱", wantPriority: domain.PriorityNone},
		{name: "last_token_high_wins_over_none", rawText: "整理收件箱 !无 !高", defaultPriority: domain.PriorityLow, wantTitle: "整理收件箱", wantPriority: domain.PriorityHigh},
		{name: "token_only_none_fallback_title", rawText: "!无", defaultPriority: domain.PriorityHigh, wantTitle: "!无", wantPriority: domain.PriorityNone},
	}

	for _, tc := range overrideCases {
		t.Run(tc.name, func(t *testing.T) {
			created, err := st.QuickAddTask(ctx, QuickAddInput{
				RawText:         tc.rawText,
				NowMs:           now,
				Timezone:        "UTC",
				DefaultPriority: tc.defaultPriority,
			})
			if err != nil {
				t.Fatalf("QuickAddTask(%q) failed: %v", tc.rawText, err)
			}
			if created.Title != tc.wantTitle {
				t.Fatalf("Title = %q, want %q", created.Title, tc.wantTitle)
			}
			if created.Priority != tc.wantPriority {
				t.Fatalf("Priority = %d, want %d (default=%d)", created.Priority, tc.wantPriority, tc.defaultPriority)
			}
			persisted, err := st.GetTaskDetail(ctx, created.ID)
			if err != nil {
				t.Fatalf("GetTaskDetail(%q) failed: %v", created.ID, err)
			}
			if persisted.Title != tc.wantTitle || persisted.Priority != tc.wantPriority {
				t.Fatalf("persisted = (%q, %d), want (%q, %d)", persisted.Title, persisted.Priority, tc.wantTitle, tc.wantPriority)
			}
		})
	}

	// 2. Out-of-range DefaultPriority MUST fail closed BEFORE creating any task or auto-created tag,
	// even when RawText contains a valid inline priority token.
	tasksBefore, err := st.QueryTasks(ctx, TaskFilter{View: domain.ViewAll, IncludeCompleted: true, Timezone: "UTC"})
	if err != nil {
		t.Fatalf("QueryTasks before invalid default checks failed: %v", err)
	}
	tagsBefore, err := st.ListTags(ctx)
	if err != nil {
		t.Fatalf("ListTags before invalid default checks failed: %v", err)
	}

	invalidCases := []struct {
		name            string
		rawText         string
		defaultPriority domain.Priority
	}{
		{name: "negative_plain", rawText: "非法默认负值 #leakedNeg", defaultPriority: domain.Priority(-1)},
		{name: "above_high_plain", rawText: "非法默认超界 #leakedHigh", defaultPriority: domain.Priority(99)},
		{name: "above_high_with_valid_inline", rawText: "显式高优但默认非法 !高 #leakedInline", defaultPriority: domain.Priority(4)},
	}

	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := st.QuickAddTask(ctx, QuickAddInput{
				RawText:         tc.rawText,
				NowMs:           now,
				Timezone:        "UTC",
				DefaultPriority: tc.defaultPriority,
			}); err == nil || !strings.Contains(err.Error(), "invalid priority") {
				t.Fatalf("expected invalid priority error for default=%d, got %v", tc.defaultPriority, err)
			}
		})
	}

	tasksAfter, err := st.QueryTasks(ctx, TaskFilter{View: domain.ViewAll, IncludeCompleted: true, Timezone: "UTC"})
	if err != nil || len(tasksAfter) != len(tasksBefore) {
		t.Fatalf("invalid DefaultPriority leaked tasks: before=%d after=%d err=%v", len(tasksBefore), len(tasksAfter), err)
	}
	tagsAfter, err := st.ListTags(ctx)
	if err != nil || len(tagsAfter) != len(tagsBefore) {
		t.Fatalf("invalid DefaultPriority leaked tags: before=%d after=%d err=%v", len(tagsBefore), len(tagsAfter), err)
	}
}
