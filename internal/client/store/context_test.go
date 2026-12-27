package store

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/futuretea/tickgo/internal/domain"
)

func TestResolveDBPathPrecedenceAndHints(t *testing.T) {
	cfgDir := t.TempDir()
	devDir := filepath.Join(cfgDir, "TickGo Dev")
	if err := os.MkdirAll(devDir, 0o755); err != nil {
		t.Fatal(err)
	}
	devDB := filepath.Join(devDir, "tickgo.db")
	if err := os.WriteFile(devDB, []byte("stub"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Default production path does not exist, so DevDBExistsHint should be true.
	res, err := ResolveDBPath(DBPathOptions{UserConfigDir: cfgDir})
	if err != nil {
		t.Fatalf("ResolveDBPath default failed: %v", err)
	}
	wantProd := filepath.Join(cfgDir, "TickGo", "tickgo.db")
	if res.Path != wantProd || res.Exists || !res.DevDBExistsHint || res.DevDBPath != devDB {
		t.Fatalf("unexpected default resolution: %+v", res)
	}

	// Explicit --dev flag MUST beat TICKGO_DATA_DIR environment variable.
	resDev, err := ResolveDBPath(DBPathOptions{
		DevFlag:       true,
		EnvDataDir:    filepath.Join(cfgDir, "env-dir"),
		UserConfigDir: cfgDir,
	})
	if err != nil {
		t.Fatalf("ResolveDBPath --dev failed: %v", err)
	}
	if resDev.Path != devDB || !resDev.Exists || resDev.Source != "flag:dev" {
		t.Fatalf("expected --dev to beat TICKGO_DATA_DIR, got %+v", resDev)
	}

	// Conflicting CLI flags must fail fast.
	if _, err := ResolveDBPath(DBPathOptions{DBFlag: "/a.db", DevFlag: true, UserConfigDir: cfgDir}); err == nil {
		t.Fatal("expected error when combining --db and --dev")
	}
	if _, err := ResolveDBPath(DBPathOptions{DataDirFlag: "/a", DevFlag: true, UserConfigDir: cfgDir}); err == nil {
		t.Fatal("expected error when combining --data-dir and --dev")
	}

	// Env fallback: TICKGO_DB > TICKGO_DATA_DIR.
	resEnv, err := ResolveDBPath(DBPathOptions{
		EnvDB:         filepath.Join(cfgDir, "explicit.db"),
		EnvDataDir:    filepath.Join(cfgDir, "ignored-dir"),
		UserConfigDir: cfgDir,
	})
	if err != nil || resEnv.Path != filepath.Join(cfgDir, "explicit.db") || resEnv.Source != "env:TICKGO_DB" {
		t.Fatalf("expected TICKGO_DB precedence, got (%+v, %v)", resEnv, err)
	}
}

func TestBuildWorkspaceContextBoundsAndLoad(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer st.Close()

	now := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	nowMs := now.UnixMilli()
	yesterday := domain.EndOfDayMs(nowMs, "UTC", -1)
	today := domain.EndOfDayMs(nowMs, "UTC", 0)
	plus2 := domain.EndOfDayMs(nowMs, "UTC", 2)

	workList, err := st.CreateList(ctx, ListInput{Name: "Work"})
	if err != nil {
		t.Fatal(err)
	}
	tag, err := st.CreateTag(ctx, TagInput{Name: "Q4"})
	if err != nil {
		t.Fatal(err)
	}

	longNotes := strings.Repeat("详细背景说明", 40) // >120 runes
	tOverdue, err := st.CreateTaskWithInput(ctx, TaskCreateInput{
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
	if _, err := st.CreateTaskWithInput(ctx, TaskCreateInput{
		Title:     "Today task",
		Priority:  domain.PriorityMedium,
		DueAtMs:   &today,
		DueAllDay: true,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateTaskWithInput(ctx, TaskCreateInput{
		Title:     "Upcoming +2",
		Priority:  domain.PriorityLow,
		DueAtMs:   &plus2,
		DueAllDay: true,
	}); err != nil {
		t.Fatal(err)
	}
	// 4 unscheduled tasks to test MaxPerBucket=2 truncation.
	for i := 0; i < 4; i++ {
		if _, err := st.CreateTaskWithInput(ctx, TaskCreateInput{
			Title:    "Unscheduled " + string(rune('A'+i)),
			Priority: domain.PriorityNone,
		}); err != nil {
			t.Fatal(err)
		}
	}

	wsCtx, err := st.BuildWorkspaceContext(ctx, ContextOptions{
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
	st, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	now := time.Date(2026, 12, 27, 15, 0, 0, 0, time.UTC)
	nowMs := now.UnixMilli()
	fiveDaysAgo := domain.EndOfDayMs(nowMs, "UTC", -5)
	twoDaysAgo := domain.EndOfDayMs(nowMs, "UTC", -2)

	// Task completed overdue within last 7 days.
	tDone, err := st.CreateTaskWithInput(ctx, TaskCreateInput{
		Title:     "Ship calendar",
		Priority:  domain.PriorityHigh,
		DueAtMs:   &fiveDaysAgo,
		DueAllDay: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	doneStatus := domain.StatusDone
	if _, err := st.UpdateTask(ctx, tDone.ID, TaskUpdateInput{Status: &doneStatus}); err != nil {
		t.Fatal(err)
	}
	// Set completed_at_ms cleanly inside window for deterministic test.
	if _, err := st.db.Execute(ctx, "UPDATE tasks SET completed_at_ms = ? WHERE id = ?", nowMs-3600*1000, tDone.ID); err != nil {
		t.Fatal(err)
	}

	// Overdue todo task (must appear in stalledSignals.MostOverdue).
	if _, err := st.CreateTaskWithInput(ctx, TaskCreateInput{
		Title:     "Procrastinated report",
		DueAtMs:   &twoDaysAgo,
		DueAllDay: true,
	}); err != nil {
		t.Fatal(err)
	}
	// Overdue wont_do task (MUST be excluded from stalledSignals).
	tWont, err := st.CreateTaskWithInput(ctx, TaskCreateInput{
		Title:     "Dropped idea",
		DueAtMs:   &fiveDaysAgo,
		DueAllDay: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	wontStatus := domain.StatusWontDo
	if _, err := st.UpdateTask(ctx, tWont.ID, TaskUpdateInput{Status: &wontStatus}); err != nil {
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

	rev, err := st.BuildReviewSummary(ctx, ReviewOptions{NowMs: nowMs, Timezone: "UTC", Days: 7})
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
