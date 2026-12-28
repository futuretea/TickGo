package store

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/futuretea/tickgo/internal/domain"
)

func TestExportImportRoundTripIdempotencyAndNoSecrets(t *testing.T) {
	ctx := context.Background()
	src, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open src: %v", err)
	}
	defer src.Close()

	// Seed sensitive local metadata that MUST NEVER appear in exported JSON.
	if err := src.SetMeta(ctx, "ai_config", `{"enabled":true,"secret_sentinel":"MUST_NOT_EXPORT"}`); err != nil {
		t.Fatalf("SetMeta failed: %v", err)
	}

	// Empty export round-trip works cleanly.
	emptyExp, err := src.ExportSnapshot(ctx, "0.1.0-test")
	if err != nil {
		t.Fatalf("empty ExportSnapshot failed: %v", err)
	}
	if emptyExp.TasksCount != 0 || strings.Contains(emptyExp.JSON, "MUST_NOT_EXPORT") {
		t.Fatalf("unexpected empty export: counts=%d json=%s", emptyExp.TasksCount, emptyExp.JSON)
	}

	// Seed rich workspace data including time-blocked task, tags, subtasks, focus session.
	work, err := src.CreateList(ctx, ListInput{Name: "Work", Color: "#1f5fe0"})
	if err != nil {
		t.Fatalf("CreateList failed: %v", err)
	}
	tagEng, err := src.CreateTag(ctx, TagInput{Name: "Engineering"})
	if err != nil {
		t.Fatalf("CreateTag failed: %v", err)
	}
	startMs := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC).UnixMilli()
	task, err := src.CreateTaskWithInput(ctx, TaskCreateInput{
		ListID:      &work.ID,
		Title:       "Ship backup portability",
		Notes:       "Verify round-trip integrity",
		Priority:    domain.PriorityHigh,
		StartAtMs:   &startMs,
		DurationMin: 90,
		TagIDs:      []string{tagEng.ID},
	})
	if err != nil {
		t.Fatalf("CreateTask failed: %v", err)
	}
	sub, err := src.CreateSubtask(ctx, task.ID, "Write round-trip test")
	if err != nil {
		t.Fatalf("CreateSubtask failed: %v", err)
	}
	if _, err := src.ToggleSubtask(ctx, sub.ID); err != nil {
		t.Fatalf("ToggleSubtask failed: %v", err)
	}
	if _, err := src.SaveFocusSession(ctx, domain.FocusSession{
		TaskID:      &task.ID,
		Mode:        domain.FocusModePomodoro,
		PlannedSec:  1500,
		ActualSec:   1500,
		StartedAtMs: startMs,
		EndedAtMs:   startMs + 1500_000,
		Status:      domain.FocusStatusCompleted,
		Note:        "Solid focus block",
	}); err != nil {
		t.Fatalf("SaveFocusSession failed: %v", err)
	}

	exp, err := src.ExportSnapshot(ctx, "0.1.0-test")
	if err != nil {
		t.Fatalf("ExportSnapshot failed: %v", err)
	}
	if exp.ListsCount != 1 || exp.TagsCount != 1 || exp.TasksCount != 1 || exp.SubtasksCount != 1 || exp.TaskTagsCount != 1 || exp.FocusCount != 1 {
		t.Fatalf("unexpected export counts: %+v", exp)
	}
	if strings.Contains(exp.JSON, "MUST_NOT_EXPORT") {
		t.Fatal("exported JSON leaked sync_meta content")
	}

	// Import into a brand-new database.
	dst, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open dst: %v", err)
	}
	defer dst.Close()

	imp1, err := dst.ImportSnapshot(ctx, []byte(exp.JSON), ImportConflictSkip)
	if err != nil {
		t.Fatalf("first ImportSnapshot failed: %v", err)
	}
	if imp1.ListsImported != 1 || imp1.TagsImported != 1 || imp1.TasksImported != 1 || imp1.SubtasksImported != 1 || imp1.TaskTagsImported != 1 || imp1.FocusImported != 1 {
		t.Fatalf("unexpected first import result: %+v", imp1)
	}

	// Imported task keeps time-block fields, tags, subtasks, and is searchable via FTS.
	detail, err := dst.GetTaskDetail(ctx, task.ID)
	if err != nil {
		t.Fatalf("GetTaskDetail after import failed: %v", err)
	}
	if detail.StartAtMs == nil || *detail.StartAtMs != startMs || detail.DurationMin != 90 {
		t.Fatalf("imported time block lost: %+v", detail)
	}
	if len(detail.TagIDs) != 1 || detail.TagIDs[0] != tagEng.ID || len(detail.Subtasks) != 1 || !detail.Subtasks[0].Done {
		t.Fatalf("imported relations mismatch: %+v", detail)
	}
	ftsRes, err := dst.QueryTasks(ctx, TaskFilter{View: domain.ViewAll, SearchQuery: "portability"})
	if err != nil || len(ftsRes) != 1 {
		t.Fatalf("FTS search after import = (%d, %v), want 1", len(ftsRes), err)
	}
	// All imported entities are enqueued in sync_outbox for cloud sync propagation.
	outbox, err := dst.ReadOutbox(ctx, 50)
	if err != nil || len(outbox) != 6 {
		t.Fatalf("ReadOutbox after import = (%d, %v), want 6", len(outbox), err)
	}

	// Second import under default skip mode is 100% idempotent.
	imp2, err := dst.ImportSnapshot(ctx, []byte(exp.JSON), ImportConflictSkip)
	if err != nil {
		t.Fatalf("second ImportSnapshot failed: %v", err)
	}
	if imp2.TotalImported() != 0 || imp2.TasksSkipped != 1 || imp2.ListsSkipped != 1 || imp2.TagsSkipped != 1 {
		t.Fatalf("expected second skip import to be idempotent, got %+v", imp2)
	}
}

func TestImportTagNormDedupOverwriteAndInvalidSnapshotRejection(t *testing.T) {
	ctx := context.Background()
	src, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open src: %v", err)
	}
	defer src.Close()

	srcTag, err := src.CreateTag(ctx, TagInput{Name: "Urgent"})
	if err != nil {
		t.Fatalf("src CreateTag failed: %v", err)
	}
	srcTask, err := src.CreateTaskWithInput(ctx, TaskCreateInput{
		Title:  "Original backup title",
		TagIDs: []string{srcTag.ID},
	})
	if err != nil {
		t.Fatalf("src CreateTask failed: %v", err)
	}
	exp, err := src.ExportSnapshot(ctx, "0.1.0")
	if err != nil {
		t.Fatalf("ExportSnapshot failed: %v", err)
	}

	// Destination already has a tag with the same normalized name ("urgent") under a different ID,
	// plus an unrelated local task that must never be deleted on overwrite.
	dst, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open dst: %v", err)
	}
	defer dst.Close()

	localTag, err := dst.CreateTag(ctx, TagInput{Name: "urgent"})
	if err != nil {
		t.Fatalf("dst CreateTag failed: %v", err)
	}
	unrelated, err := dst.CreateTask(ctx, "Unrelated local task")
	if err != nil {
		t.Fatalf("dst CreateTask failed: %v", err)
	}

	imp, err := dst.ImportSnapshot(ctx, []byte(exp.JSON), ImportConflictSkip)
	if err != nil {
		t.Fatalf("ImportSnapshot with tag name collision failed: %v", err)
	}
	if imp.TagsSkipped != 1 || imp.TasksImported != 1 || imp.TaskTagsImported != 1 {
		t.Fatalf("unexpected import result on tag dedup: %+v", imp)
	}
	// Task's tag must remap cleanly onto localTag.ID.
	detail, err := dst.GetTaskDetail(ctx, srcTask.ID)
	if err != nil || len(detail.TagIDs) != 1 || detail.TagIDs[0] != localTag.ID {
		t.Fatalf("expected remapped tag %s, got (%+v, %v)", localTag.ID, detail.TagIDs, err)
	}

	// Edit task locally, then re-import with overwrite mode -> task reverts, unrelated task stays intact.
	edited := "Local edit"
	if _, err := dst.UpdateTask(ctx, srcTask.ID, TaskUpdateInput{Title: &edited}); err != nil {
		t.Fatalf("UpdateTask failed: %v", err)
	}
	over, err := dst.ImportSnapshot(ctx, []byte(exp.JSON), ImportConflictOverwrite)
	if err != nil {
		t.Fatalf("overwrite ImportSnapshot failed: %v", err)
	}
	if over.TasksImported != 1 {
		t.Fatalf("expected overwritten task count 1, got %+v", over)
	}
	reverted, err := dst.GetTaskDetail(ctx, srcTask.ID)
	if err != nil || reverted.Title != "Original backup title" {
		t.Fatalf("expected reverted title, got (%+v, %v)", reverted, err)
	}
	if _, err := dst.GetTaskDetail(ctx, unrelated.ID); err != nil {
		t.Fatalf("unrelated local task should not be deleted by overwrite import: %v", err)
	}

	// Corrupt / invalid snapshots (including sync wire poison pills) are rejected before mutating the DB.
	longID := strings.Repeat("a", 129)
	hugeNotes := strings.Repeat("x", 260*1024)
	badInputs := []string{
		"",
		"{not json",
		`{"version":99,"lists":[],"tags":[],"tasks":[],"subtasks":[],"taskTags":[],"focusSessions":[]}`,
		`{"version":1,"lists":[],"tags":[],"tasks":[{"id":"t1","title":"","status":"todo","priority":0}],"subtasks":[],"taskTags":[],"focusSessions":[]}`,
		`{"version":1,"lists":[],"tags":[],"tasks":[{"id":"t1","title":"A","status":"todo","priority":0},{"id":"t1","title":"B","status":"todo","priority":0}],"subtasks":[],"taskTags":[],"focusSessions":[]}`,
		`{"version":1,"lists":[],"tags":[],"tasks":[{"id":"t1","title":"BadTB","status":"todo","priority":0,"durationMin":30}],"subtasks":[],"taskTags":[],"focusSessions":[]}`,
		`{"version":1,"lists":[],"tags":[],"tasks":[{"id":"` + longID + `","title":"LongID","status":"todo","priority":0}],"subtasks":[],"taskTags":[],"focusSessions":[]}`,
		`{"version":1,"lists":[],"tags":[],"tasks":[{"id":"bad:colon","title":"ColonID","status":"todo","priority":0}],"subtasks":[],"taskTags":[],"focusSessions":[]}`,
		`{"version":1,"lists":[],"tags":[],"tasks":[{"id":"t-big","title":"Huge","notes":"` + hugeNotes + `","status":"todo","priority":0}],"subtasks":[],"taskTags":[],"focusSessions":[]}`,
		`{"version":1,"lists":[],"tags":[],"tasks":[],"subtasks":[],"taskTags":[{"taskId":"` + strings.Repeat("a", 65) + `","tagId":"` + strings.Repeat("b", 65) + `"}],"focusSessions":[]}`,
	}
	for _, bad := range badInputs {
		if _, err := dst.ImportSnapshot(ctx, []byte(bad), ImportConflictSkip); err == nil {
			t.Fatalf("expected invalid snapshot (len=%d) to be rejected", len(bad))
		}
	}
	// Verify DB remained untouched after rejected imports.
	tasksAfter, err := dst.ListTasks(ctx)
	if err != nil || len(tasksAfter) != 2 {
		t.Fatalf("DB modified after rejected imports: count=%d err=%v", len(tasksAfter), err)
	}

	// Canonical tag whitespace normalization, empty-string FK trimming, and time-block due normalization on import.
	normSnap := `{"version":1,"lists":[],"tags":[{"id":"tag-ws","name":"  Urgent  "}],"tasks":[{"id":"t-norm","listId":"   ","title":"Imported TB","status":"todo","priority":1,"dueAllDay":true,"startAtMs":1798498800000,"durationMin":60}],"subtasks":[],"taskTags":[{"taskId":"t-norm","tagId":"tag-ws"}],"focusSessions":[{"id":"fs-norm","taskId":"","mode":"pomodoro","plannedSec":1500,"actualSec":1500,"startedAtMs":1000,"endedAtMs":2000,"status":"completed"}]}`
	normRes, err := dst.ImportSnapshot(ctx, []byte(normSnap), ImportConflictSkip)
	if err != nil || normRes.TasksImported != 1 || normRes.TagsSkipped != 1 || normRes.TaskTagsImported != 1 || normRes.FocusImported != 1 {
		t.Fatalf("normalized import failed: (%+v, %v)", normRes, err)
	}
	normDetail, err := dst.GetTaskDetail(ctx, "t-norm")
	if err != nil {
		t.Fatalf("GetTaskDetail t-norm failed: %v", err)
	}
	if normDetail.ListID != nil || normDetail.DueAllDay || normDetail.DueAtMs == nil || len(normDetail.TagIDs) != 1 || normDetail.TagIDs[0] != localTag.ID {
		t.Fatalf("unexpected normalized imported task: %+v", normDetail)
	}
}
