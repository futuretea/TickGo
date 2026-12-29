package analytics

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
	"github.com/futuretea/tickgo/internal/client/store"
	"github.com/futuretea/tickgo/internal/domain"
)

func TestBuildWorkspaceContextBoundsAndLoad(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer st.Close()

	now := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	nowMs := now.UnixMilli()
	yesterday := domain.EndOfDayMs(nowMs, "UTC", -1)
	today := domain.EndOfDayMs(nowMs, "UTC", 0)
	plus2 := domain.EndOfDayMs(nowMs, "UTC", 2)

	workList, err := st.CreateList(ctx, store.ListInput{Name: "Work"})
	if err != nil {
		t.Fatal(err)
	}
	tag, err := st.CreateTag(ctx, store.TagInput{Name: "Q4"})
	if err != nil {
		t.Fatal(err)
	}

	longNotes := strings.Repeat("详细背景说明", 40) // >120 runes
	tOverdue, err := st.CreateTaskWithInput(ctx, store.TaskCreateInput{
		ListID:    &workList.ID,
		Title:     "Overdue critical",
		Notes:     longNotes,
		Priority:  domain.PriorityHigh,
		DueAtMs:   &yesterday,
		DueAllDay: true,
		TagIDs:    []string{tag.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateSubtask(ctx, tOverdue.ID, "Sub 1"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateTaskWithInput(ctx, store.TaskCreateInput{
		Title:     "Today task",
		Priority:  domain.PriorityMedium,
		DueAtMs:   &today,
		DueAllDay: true,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateTaskWithInput(ctx, store.TaskCreateInput{
		Title:     "Upcoming +2",
		Priority:  domain.PriorityLow,
		DueAtMs:   &plus2,
		DueAllDay: true,
	}); err != nil {
		t.Fatal(err)
	}
	// 4 unscheduled tasks to test MaxPerBucket=2 truncation.
	for i := 0; i < 4; i++ {
		if _, err := st.CreateTaskWithInput(ctx, store.TaskCreateInput{
			Title:    "Unscheduled " + string(rune('A'+i)),
			Priority: domain.PriorityNone,
		}); err != nil {
			t.Fatal(err)
		}
	}

	wsCtx, err := BuildWorkspaceContext(ctx, st, ContextOptions{
		NowMs:        nowMs,
		Timezone:     "UTC",
		HorizonDays:  3,
		MaxPerBucket: 2,
	})
	if err != nil {
		t.Fatalf("BuildWorkspaceContext failed: %v", err)
	}
	if wsCtx.TodayDate != "2026-12-27" || wsCtx.HorizonDays != 3 {
		t.Fatalf("unexpected header: %+v", wsCtx)
	}
	if wsCtx.Overdue.Total != 1 || len(wsCtx.Overdue.Items) != 1 {
		t.Fatalf("Overdue = %+v, want 1", wsCtx.Overdue)
	}
	ov := wsCtx.Overdue.Items[0]
	if !ov.HasNotes || len([]rune(ov.NoteSnippet)) > 121 || ov.ListName != "Work" || ov.SubtaskCount != 1 {
		t.Fatalf("unexpected compact summary: %+v", ov)
	}
	if len(ov.TagNames) != 1 || ov.TagNames[0] != "Q4" {
		t.Fatalf("expected tagNames [Q4], got %+v", ov.TagNames)
	}
	if wsCtx.Unscheduled.Total != 4 || !wsCtx.Unscheduled.Truncated || len(wsCtx.Unscheduled.Items) != 2 {
		t.Fatalf("expected bounded unscheduled bucket (total=4 truncated=true len=2), got %+v", wsCtx.Unscheduled)
	}
	if len(wsCtx.UpcomingByDate) != 3 || wsCtx.UpcomingByDate[1].Date != "2026-12-29" || wsCtx.UpcomingByDate[1].Total != 1 {
		t.Fatalf("unexpected upcomingByDate: %+v", wsCtx.UpcomingByDate)
	}
	if wsCtx.QuadrantLoad != (QuadrantLoad{Q1: 1, Q2: 1, Q3: 1, Q4: 4}) {
		t.Fatalf("unexpected QuadrantLoad: %+v", wsCtx.QuadrantLoad)
	}
}

func TestBuildReviewSummaryAndStalledExcludesWontDo(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	now := time.Date(2026, 12, 27, 15, 0, 0, 0, time.UTC)
	nowMs := now.UnixMilli()
	fiveDaysAgo := domain.EndOfDayMs(nowMs, "UTC", -5)
	twoDaysAgo := domain.EndOfDayMs(nowMs, "UTC", -2)

	// Task completed overdue within last 7 days via deterministic batch completion timestamp.
	tDone, err := st.CreateTaskWithInput(ctx, store.TaskCreateInput{
		Title:     "Ship calendar",
		Priority:  domain.PriorityHigh,
		DueAtMs:   &fiveDaysAgo,
		DueAllDay: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.ApplyActionBatch(ctx, store.ActionBatchInput{
		Source:   "test",
		Summary:  "Complete calendar task",
		Timezone: "UTC",
		NowMs:    nowMs - 3600*1000,
		Ops:      []store.ActionOp{{Op: store.OpCompleteTask, TaskID: tDone.ID}},
	}); err != nil {
		t.Fatal(err)
	}

	// Overdue todo task (must appear in stalledSignals.MostOverdue).
	if _, err := st.CreateTaskWithInput(ctx, store.TaskCreateInput{
		Title:     "Procrastinated report",
		DueAtMs:   &twoDaysAgo,
		DueAllDay: true,
	}); err != nil {
		t.Fatal(err)
	}
	// Overdue wont_do task (MUST be excluded from stalledSignals).
	tWont, err := st.CreateTaskWithInput(ctx, store.TaskCreateInput{
		Title:     "Dropped idea",
		DueAtMs:   &fiveDaysAgo,
		DueAllDay: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	wontStatus := domain.StatusWontDo
	if _, err := st.UpdateTask(ctx, tWont.ID, store.TaskUpdateInput{Status: &wontStatus}); err != nil {
		t.Fatal(err)
	}

	// Save 1 completed and 1 aborted focus session in window.
	if _, err := st.SaveFocusSession(ctx, domain.FocusSession{
		TaskID:      &tDone.ID,
		Mode:        domain.FocusModePomodoro,
		PlannedSec:  1500,
		ActualSec:   1500,
		StartedAtMs: nowMs - 2*3600*1000,
		EndedAtMs:   nowMs - 2*3600*1000 + 1500*1000,
		Status:      domain.FocusStatusCompleted,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveFocusSession(ctx, domain.FocusSession{
		Mode:        domain.FocusModePomodoro,
		PlannedSec:  1500,
		ActualSec:   600,
		StartedAtMs: nowMs - 3600*1000,
		EndedAtMs:   nowMs - 3600*1000 + 600*1000,
		Status:      domain.FocusStatusAborted,
	}); err != nil {
		t.Fatal(err)
	}

	rev, err := BuildReviewSummary(ctx, st, ReviewOptions{NowMs: nowMs, Timezone: "UTC", Days: 7})
	if err != nil {
		t.Fatalf("BuildReviewSummary failed: %v", err)
	}
	if rev.CompletedCount != 1 || len(rev.CompletedTasks) != 1 || !rev.CompletedTasks[0].WasOverdueAtCompletion {
		t.Fatalf("unexpected CompletedTasks: %+v", rev.CompletedTasks)
	}
	if rev.FocusSummary.TotalSessions != 2 || rev.FocusSummary.CompletedSessions != 1 || rev.FocusSummary.AbortedSessions != 1 || rev.FocusSummary.TotalMinutes != 35 {
		t.Fatalf("unexpected FocusSummary: %+v", rev.FocusSummary)
	}
	if len(rev.StalledSignals.MostOverdue) != 1 || rev.StalledSignals.MostOverdue[0].Title != "Procrastinated report" {
		t.Fatalf("expected only todo overdue task (wont_do excluded), got %+v", rev.StalledSignals.MostOverdue)
	}
}

func TestBuildWorkspaceContextOnLegacyV2ReadOnlyDB(t *testing.T) {
	ctx := context.Background()
	legacyPath := filepath.Join(t.TempDir(), "legacy-v2.db")

	rw, err := store.Open(ctx, legacyPath)
	if err != nil {
		t.Fatalf("Open legacyPath failed: %v", err)
	}
	if _, err := rw.CreateTask(ctx, "Legacy task"); err != nil {
		t.Fatalf("CreateTask failed: %v", err)
	}
	if err := rw.Close(); err != nil {
		t.Fatalf("close rw failed: %v", err)
	}

	// Simulate a legacy v2 SQLite database (no ai_action_batches table) using direct test-only SQLite connection.
	rawDB, err := sqlite.Open(ctx, legacyPath, sqlite.OpenOptions{})
	if err != nil {
		t.Fatalf("sqlite.Open failed: %v", err)
	}
	if _, err := rawDB.Execute(ctx, "DROP TABLE IF EXISTS ai_action_batches"); err != nil {
		_ = rawDB.Close()
		t.Fatalf("drop ai_action_batches failed: %v", err)
	}
	if _, err := rawDB.Execute(ctx, "DELETE FROM schema_migrations WHERE version >= 3"); err != nil {
		_ = rawDB.Close()
		t.Fatalf("delete v3 migration row failed: %v", err)
	}
	if err := rawDB.Close(); err != nil {
		t.Fatalf("close rawDB failed: %v", err)
	}

	ro, err := store.OpenReadOnly(ctx, legacyPath)
	if err != nil {
		t.Fatalf("OpenReadOnly on legacy v2 DB failed: %v", err)
	}
	defer ro.Close()

	wsCtx, err := BuildWorkspaceContext(ctx, ro, ContextOptions{Timezone: "UTC"})
	if err != nil {
		t.Fatalf("BuildWorkspaceContext on legacy v2 ReadOnly DB failed: %v", err)
	}
	if len(wsCtx.RecentBatches) != 0 {
		t.Fatalf("expected empty RecentBatches on legacy v2 DB, got %+v", wsCtx.RecentBatches)
	}
	if wsCtx.Unscheduled.Total != 1 {
		t.Fatalf("expected 1 unscheduled legacy task, got %d", wsCtx.Unscheduled.Total)
	}
}

func TestBuildWorkspaceContextIncludesTimeBlock(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer st.Close()

	nowMs := time.Date(2026, 12, 28, 8, 0, 0, 0, time.UTC).UnixMilli()
	startMs := time.Date(2026, 12, 28, 9, 30, 0, 0, time.UTC).UnixMilli()
	if _, err := st.CreateTaskWithInput(ctx, store.TaskCreateInput{
		Title:       "Design review block",
		DueTZ:       "UTC",
		StartAtMs:   &startMs,
		DurationMin: 90,
	}); err != nil {
		t.Fatalf("CreateTaskWithInput failed: %v", err)
	}

	wsCtx, err := BuildWorkspaceContext(ctx, st, ContextOptions{NowMs: nowMs, Timezone: "UTC", HorizonDays: 3})
	if err != nil {
		t.Fatalf("BuildWorkspaceContext failed: %v", err)
	}
	raw, err := json.Marshal(wsCtx)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	if !strings.Contains(string(raw), `"timeBlock":"09:30-11:00 (90m)"`) {
		t.Fatalf("expected WorkspaceContext JSON to expose timeBlock for scheduled block, got: %s", string(raw))
	}
}

func TestReviewListIsolationLimitAndDeletedTaskFocusPreserved(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	workList, err := st.CreateList(ctx, store.ListInput{Name: "Work"})
	if err != nil {
		t.Fatal(err)
	}
	personalList, err := st.CreateList(ctx, store.ListInput{Name: "Personal"})
	if err != nil {
		t.Fatal(err)
	}

	nowMs := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC).UnixMilli()
	twoDaysAgo := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC).UnixMilli()
	threeDaysAgo := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC).UnixMilli()
	doneStatus := domain.StatusDone

	// 2 work completed tasks created earlier so newer personal tasks would crowd them out if LIMIT ran before list filter.
	for _, title := range []string{"Work done 1", "Work done 2"} {
		tWork, err := st.CreateTaskWithInput(ctx, store.TaskCreateInput{Title: title, ListID: &workList.ID})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := st.ApplyActionBatch(ctx, store.ActionBatchInput{
			Summary: "complete work", NowMs: threeDaysAgo,
			Ops: []store.ActionOp{{Op: store.OpCompleteTask, TaskID: tWork.ID}},
		}); err != nil {
			t.Fatal(err)
		}
	}

	// 210 newer personal completed tasks (exceeds maxReviewCompletedTasks = 200).
	for batchIdx := 0; batchIdx < 3; batchIdx++ {
		ops := make([]store.ActionOp, 0, 70)
		for j := 0; j < 70; j++ {
			comp := twoDaysAgo + int64(batchIdx*70+j)*1000
			title := "Personal done"
			ops = append(ops, store.ActionOp{
				Op:            store.OpCreateTask,
				Title:         &title,
				ListID:        &personalList.ID,
				Status:        &doneStatus,
				CompletedAtMs: &comp,
			})
		}
		if _, err := st.ApplyActionBatch(ctx, store.ActionBatchInput{Summary: "bulk personal done", Ops: ops}); err != nil {
			t.Fatal(err)
		}
	}

	// Active overdue tasks in both lists.
	workOverdue, err := st.CreateTaskWithInput(ctx, store.TaskCreateInput{
		Title: "Work overdue", ListID: &workList.ID, DueAtMs: &twoDaysAgo, DueAllDay: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateTaskWithInput(ctx, store.TaskCreateInput{
		Title: "Personal overdue", ListID: &personalList.ID, DueAtMs: &twoDaysAgo, DueAllDay: true,
	}); err != nil {
		t.Fatal(err)
	}

	// Deleted work task with historical focus session (title must be preserved).
	deletedWork, err := st.CreateTaskWithInput(ctx, store.TaskCreateInput{
		Title: "Deleted work task", ListID: &workList.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteTask(ctx, deletedWork.ID); err != nil {
		t.Fatal(err)
	}

	// Focus sessions: 45m active work, 15m deleted work, 30m free focus.
	for _, fs := range []domain.FocusSession{
		{TaskID: &workOverdue.ID, Mode: domain.FocusModePomodoro, PlannedSec: 2700, ActualSec: 2700, StartedAtMs: nowMs - 4*3600*1000, EndedAtMs: nowMs - 3*3600*1000, Status: domain.FocusStatusCompleted},
		{TaskID: &deletedWork.ID, Mode: domain.FocusModePomodoro, PlannedSec: 900, ActualSec: 900, StartedAtMs: nowMs - 2*3600*1000, EndedAtMs: nowMs - 2*3600*1000 + 900*1000, Status: domain.FocusStatusCompleted},
		{Mode: domain.FocusModePomodoro, PlannedSec: 1800, ActualSec: 1800, StartedAtMs: nowMs - 3600*1000, EndedAtMs: nowMs - 1800*1000, Status: domain.FocusStatusCompleted},
	} {
		if _, err := st.SaveFocusSession(ctx, fs); err != nil {
			t.Fatal(err)
		}
	}

	rev, err := BuildReviewSummary(ctx, st, ReviewOptions{NowMs: nowMs, Timezone: "UTC", Days: 7, ListID: " " + workList.ID + " "})
	if err != nil {
		t.Fatalf("BuildReviewSummary(work) failed: %v", err)
	}
	if rev.ListID != workList.ID || rev.ListName != "Work" {
		t.Fatalf("review list header = (%q, %q), want (%q, Work)", rev.ListID, rev.ListName, workList.ID)
	}
	if rev.CompletedCount != 2 || len(rev.CompletedTasks) != 2 {
		t.Fatalf("work CompletedCount = %d (len=%d), want 2", rev.CompletedCount, len(rev.CompletedTasks))
	}
	if rev.FocusSummary.TotalMinutes != 60 || rev.FocusSummary.TotalSessions != 2 {
		t.Fatalf("work FocusSummary = %+v, want 60m across 2 sessions (excluding 30m free focus)", rev.FocusSummary)
	}
	foundDeletedTitle := false
	for _, bt := range rev.FocusSummary.ByTask {
		if bt.TaskTitle == "Deleted work task" && bt.Minutes == 15 {
			foundDeletedTitle = true
		}
	}
	if !foundDeletedTitle {
		t.Fatalf("expected deleted work task historical focus title preserved, got %+v", rev.FocusSummary.ByTask)
	}
	if len(rev.StalledSignals.MostOverdue) != 1 || rev.StalledSignals.MostOverdue[0].Title != "Work overdue" {
		t.Fatalf("work MostOverdue = %+v, want only Work overdue", rev.StalledSignals.MostOverdue)
	}

	// Unknown listId returns clean empty summary without error.
	emptyRev, err := BuildReviewSummary(ctx, st, ReviewOptions{NowMs: nowMs, Timezone: "UTC", Days: 7, ListID: "no-such-list"})
	if err != nil {
		t.Fatalf("BuildReviewSummary(unknown) failed: %v", err)
	}
	if emptyRev.CompletedCount != 0 || emptyRev.FocusSummary.TotalSessions != 0 || len(emptyRev.StalledSignals.MostOverdue) != 0 {
		t.Fatalf("expected empty summary for unknown listId, got %+v", emptyRev)
	}
}
