package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/futuretea/tickgo/internal/client/store"
	"github.com/futuretea/tickgo/internal/domain"
)

func TestCLIVersionFlagsAndSubcommandNeverCreateDB(t *testing.T) {
	orig := Version
	Version = "0.2.0-test"
	t.Cleanup(func() { Version = orig })

	cfgDir := t.TempDir()
	missingDB := filepath.Join(t.TempDir(), "missing-version.db")

	for _, argv := range [][]string{
		{"--db", missingDB, "--version"},
		{"-v"},
		{"--db", missingDB, "version"},
	} {
		code, out, errOut := execCLI(t, argv, "", nil, cfgDir)
		if code != exitOK || strings.TrimSpace(out) != "tickgo v0.2.0-test" || errOut != "" {
			t.Fatalf("tickgo %v: code=%d stdout=%q stderr=%q, want exitOK 'tickgo v0.2.0-test'", argv, code, out, errOut)
		}
	}

	// -h/--help takes precedence over --version.
	code, out, errOut := execCLI(t, []string{"--version", "--help"}, "", nil, cfgDir)
	if code != exitOK || !strings.Contains(out, "Usage:") || errOut != "" {
		t.Fatalf("tickgo --version --help: code=%d stdout=%q stderr=%q, want usage", code, out, errOut)
	}

	// version --json outputs structured JSON.
	code, out, errOut = execCLI(t, []string{"--db", missingDB, "version", "--json"}, "", nil, cfgDir)
	if code != exitOK || errOut != "" {
		t.Fatalf("tickgo version --json failed: code=%d stderr=%q", code, errOut)
	}
	var payload struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal([]byte(out), &payload); err != nil || payload.Version != "0.2.0-test" {
		t.Fatalf("unexpected version --json payload: out=%q err=%v", out, err)
	}

	// version --help exits 0; version extra rejects positional arguments.
	code, out, errOut = execCLI(t, []string{"version", "--help"}, "", nil, cfgDir)
	if code != exitOK || !strings.Contains(out, "Usage:") || errOut != "" {
		t.Fatalf("tickgo version --help: code=%d out=%q err=%q", code, out, errOut)
	}
	code, _, errOut = execCLI(t, []string{"version", "extra"}, "", nil, cfgDir)
	if code != exitUsage || !strings.Contains(errOut, "positional arguments") {
		t.Fatalf("tickgo version extra: code=%d err=%q, want exitUsage positional args", code, errOut)
	}

	if _, err := os.Stat(missingDB); !os.IsNotExist(err) {
		t.Fatalf("version commands must not create missing DB %s", missingDB)
	}
}

func TestCLITasksListOffsetPagination(t *testing.T) {
	cfgDir := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "cli-offset.db")

	st, err := store.Open(context.Background(), dbPath)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 5; i++ {
		title := fmt.Sprintf("Task %d", i)
		if _, err := st.CreateTaskWithInput(context.Background(), store.TaskCreateInput{
			Title:    title,
			Priority: domain.PriorityNone,
		}); err != nil {
			t.Fatal(err)
		}
	}
	_ = st.Close()

	// Baseline order of all 5 tasks.
	code, allOut, errOut := execCLI(t, []string{"--db", dbPath, "tasks", "list", "--view", "all", "--json"}, "", nil, cfgDir)
	if code != exitOK {
		t.Fatalf("baseline tasks list failed: code=%d err=%q", code, errOut)
	}
	var allTasks []store.TaskView
	if err := json.Unmarshal([]byte(allOut), &allTasks); err != nil || len(allTasks) != 5 {
		t.Fatalf("baseline decode failed: len=%d err=%v", len(allTasks), err)
	}

	// Normal slice: offset=2, limit=2 -> tasks[2:4].
	code, pageOut, errOut := execCLI(t, []string{"--db", dbPath, "tasks", "list", "--view", "all", "--offset", "2", "--limit", "2", "--json"}, "", nil, cfgDir)
	if code != exitOK {
		t.Fatalf("tasks list --offset 2 --limit 2 failed: code=%d err=%q", code, errOut)
	}
	var page []store.TaskView
	if err := json.Unmarshal([]byte(pageOut), &page); err != nil {
		t.Fatalf("decode page failed: %v", err)
	}
	if len(page) != 2 || page[0].ID != allTasks[2].ID || page[1].ID != allTasks[3].ID {
		t.Fatalf("unexpected page: got %v, want [%s, %s]", page, allTasks[2].ID, allTasks[3].ID)
	}

	// Projected fields respect pagination.
	code, projOut, errOut := execCLI(t, []string{"--db", dbPath, "tasks", "list", "--view", "all", "--offset", "2", "--limit", "2", "--json", "--fields", "id,title"}, "", nil, cfgDir)
	if code != exitOK {
		t.Fatalf("tasks list --offset --fields failed: code=%d err=%q", code, errOut)
	}
	var proj []map[string]any
	if err := json.Unmarshal([]byte(projOut), &proj); err != nil || len(proj) != 2 || proj[0]["id"] != allTasks[2].ID {
		t.Fatalf("unexpected projected page: %q (err=%v)", projOut, err)
	}

	// Out-of-range offset and math.MaxInt offset safely return empty array [] without overflow panic.
	for _, off := range []string{"10", strconv.Itoa(math.MaxInt)} {
		code, emptyOut, errOut := execCLI(t, []string{"--db", dbPath, "tasks", "list", "--view", "all", "--offset", off, "--limit", "2", "--json"}, "", nil, cfgDir)
		if code != exitOK || strings.TrimSpace(emptyOut) != "[]" || errOut != "" {
			t.Fatalf("tasks list --offset %s: code=%d out=%q err=%q, want []", off, code, emptyOut, errOut)
		}
	}

	// Negative offset fails with exitUsage and JSON error when --json is set.
	code, _, errOut = execCLI(t, []string{"--db", dbPath, "tasks", "list", "--view", "all", "--offset", "-1", "--json"}, "", nil, cfgDir)
	if code != exitUsage || !isJSONErrorOutput(errOut) {
		t.Fatalf("tasks list --offset -1: code=%d err=%q, want exitUsage JSON error", code, errOut)
	}

	// Existing compatibility: --limit -5 remains unlimited and returns all 5 tasks.
	code, negLimitOut, errOut := execCLI(t, []string{"--db", dbPath, "tasks", "list", "--view", "all", "--limit", "-5", "--json"}, "", nil, cfgDir)
	if code != exitOK {
		t.Fatalf("tasks list --limit -5 failed: code=%d err=%q", code, errOut)
	}
	var negPage []store.TaskView
	if err := json.Unmarshal([]byte(negLimitOut), &negPage); err != nil || len(negPage) != 5 {
		t.Fatalf("tasks list --limit -5 returned %d tasks, want 5", len(negPage))
	}
}

func TestCLIBatchUndoConflictStructuredJSON(t *testing.T) {
	cfgDir := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "cli-undo-conflict.db")

	st, err := store.Open(context.Background(), dbPath)
	if err != nil {
		t.Fatal(err)
	}
	task, err := st.CreateTask(context.Background(), "Initial title")
	if err != nil {
		t.Fatal(err)
	}
	newTitle := "Batch updated title"
	res, err := st.ApplyActionBatch(context.Background(), store.ActionBatchInput{
		Source:  "cli",
		Summary: "rename",
		Ops:     []store.ActionOp{{Op: store.OpUpdateTask, TaskID: task.ID, Title: &newTitle}},
	})
	if err != nil {
		t.Fatal(err)
	}
	externalTitle := "Externally edited title"
	if _, err := st.UpdateTask(context.Background(), task.ID, store.TaskUpdateInput{Title: &externalTitle}); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()

	code, _, errOut := execCLI(t, []string{"--db", dbPath, "batch", "undo", "--json"}, "", nil, cfgDir)
	if code != exitConflict {
		t.Fatalf("batch undo conflict: code=%d stderr=%q, want exitConflict (%d)", code, errOut, exitConflict)
	}
	var env struct {
		Error struct {
			Code      string                   `json:"code"`
			Message   string                   `json:"message"`
			Hint      string                   `json:"hint"`
			BatchID   string                   `json:"batchId"`
			Conflicts []store.UndoConflictItem `json:"conflicts"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(errOut), &env); err != nil {
		t.Fatalf("decode conflict JSON error failed: %v\n%s", err, errOut)
	}
	if env.Error.Code != "undo_conflict" || env.Error.BatchID != res.BatchID || len(env.Error.Conflicts) == 0 {
		t.Fatalf("expected structured undo_conflict with batchId=%q and conflicts, got %+v", res.BatchID, env.Error)
	}
	if env.Error.Conflicts[0].EntityID != task.ID || env.Error.Conflicts[0].EntityType != "task" {
		t.Fatalf("unexpected conflict item: %+v", env.Error.Conflicts[0])
	}
}

func TestCLITagsCommandAndMissingDBGuard(t *testing.T) {
	cfgDir := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "cli-tags.db")

	st, err := store.Open(context.Background(), dbPath)
	if err != nil {
		t.Fatal(err)
	}
	tagWork, err := st.CreateTag(context.Background(), store.TagInput{Name: "工作", Color: "#ef4444"})
	if err != nil {
		t.Fatal(err)
	}
	tagIdle, err := st.CreateTag(context.Background(), store.TagInput{Name: "闲置"})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := st.CreateTaskWithInput(context.Background(), store.TaskCreateInput{
			Title:  fmt.Sprintf("Work task %d", i),
			TagIDs: []string{tagWork.ID},
		}); err != nil {
			t.Fatal(err)
		}
	}
	_ = st.Close()

	// JSON output contract.
	code, out, errOut := execCLI(t, []string{"--db", dbPath, "tags", "--json"}, "", nil, cfgDir)
	if code != exitOK || errOut != "" {
		t.Fatalf("tickgo tags --json failed: code=%d err=%q", code, errOut)
	}
	var resp struct {
		Tags []struct {
			ID          string `json:"id"`
			Name        string `json:"name"`
			Color       string `json:"color"`
			ActiveCount int64  `json:"activeCount"`
		} `json:"tags"`
	}
	if err := json.Unmarshal([]byte(out), &resp); err != nil {
		t.Fatalf("decode tags JSON failed: %v\n%s", err, out)
	}
	if len(resp.Tags) != 2 {
		t.Fatalf("expected 2 tags, got %+v", resp.Tags)
	}
	counts := map[string]int64{}
	for _, tg := range resp.Tags {
		counts[tg.ID] = tg.ActiveCount
	}
	if counts[tagWork.ID] != 2 || counts[tagIdle.ID] != 0 {
		t.Fatalf("unexpected tag counts: %+v", counts)
	}

	// Text output.
	code, textOut, errOut := execCLI(t, []string{"--db", dbPath, "tags"}, "", nil, cfgDir)
	if code != exitOK || !strings.Contains(textOut, "#工作") || !strings.Contains(textOut, "(2 active)") || errOut != "" {
		t.Fatalf("tickgo tags text unexpected: code=%d out=%q err=%q", code, textOut, errOut)
	}

	// Empty DB serializes "tags": [] (never null) and text shows "No tags.".
	emptyDB := filepath.Join(t.TempDir(), "empty-tags.db")
	stEmpty, err := store.Open(context.Background(), emptyDB)
	if err != nil {
		t.Fatal(err)
	}
	_ = stEmpty.Close()
	code, emptyJSON, errOut := execCLI(t, []string{"--db", emptyDB, "tags", "--json"}, "", nil, cfgDir)
	if code != exitOK || !strings.Contains(emptyJSON, `"tags": []`) || errOut != "" {
		t.Fatalf("empty tags --json unexpected: code=%d out=%q err=%q", code, emptyJSON, errOut)
	}
	code, emptyText, _ := execCLI(t, []string{"--db", emptyDB, "tags"}, "", nil, cfgDir)
	if code != exitOK || !strings.Contains(emptyText, "No tags.") {
		t.Fatalf("empty tags text unexpected: code=%d out=%q", code, emptyText)
	}

	// Help and strict positional args.
	code, helpOut, errOut := execCLI(t, []string{"tags", "--help"}, "", nil, cfgDir)
	if code != exitOK || !strings.Contains(helpOut, "Usage:") || errOut != "" {
		t.Fatalf("tags --help failed: code=%d out=%q err=%q", code, helpOut, errOut)
	}
	code, _, errOut = execCLI(t, []string{"--db", dbPath, "tags", "extra"}, "", nil, cfgDir)
	if code != exitUsage || !strings.Contains(errOut, "positional arguments") {
		t.Fatalf("tags extra: code=%d err=%q", code, errOut)
	}
}

func TestCLITasksDoneAndUpdateAtomicityAndUndo(t *testing.T) {
	cfgDir := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "cli-done-update.db")

	st, err := store.Open(context.Background(), dbPath)
	if err != nil {
		t.Fatal(err)
	}
	workList, err := st.CreateList(context.Background(), store.ListInput{Name: "工作"})
	if err != nil {
		t.Fatal(err)
	}
	oldTag, err := st.CreateTag(context.Background(), store.TagInput{Name: "旧标签"})
	if err != nil {
		t.Fatal(err)
	}
	dueMs := time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC).UnixMilli()
	recTask, err := st.CreateTaskWithInput(context.Background(), store.TaskCreateInput{
		Title:          "每日站会",
		Notes:          "初始备注",
		Priority:       domain.PriorityMedium,
		DueAtMs:        &dueMs,
		DueAllDay:      true,
		DueTZ:          "UTC",
		RecurrenceRule: `{"freq":"daily","interval":1}`,
		TagIDs:         []string{oldTag.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = st.Close()

	// 1a. tasks done completes recurring task, spawns next occurrence, and returns BatchResult JSON.
	code, doneOut, errOut := execCLI(t, []string{"--db", dbPath, "--tz", "UTC", "tasks", "done", recTask.ID, "--json"}, "", nil, cfgDir)
	if code != exitOK {
		t.Fatalf("tasks done failed: code=%d err=%q", code, errOut)
	}
	var doneRes store.BatchResult
	if err := json.Unmarshal([]byte(doneOut), &doneRes); err != nil {
		t.Fatalf("decode tasks done JSON: %v\n%s", err, doneOut)
	}
	if doneRes.BatchID == "" || len(doneRes.Effects) != 1 || doneRes.Effects[0].SpawnedID == "" {
		t.Fatalf("expected batchId and spawnedId from recurring tasks done, got %+v", doneRes)
	}

	// Undo initial done cleanly restores todo and deletes spawned occurrence.
	code, _, errOut = execCLI(t, []string{"--db", dbPath, "batch", "undo", doneRes.BatchID}, "", nil, cfgDir)
	if code != exitOK {
		t.Fatalf("undo done failed: code=%d err=%q", code, errOut)
	}

	// 1b. Text mode done, noop repeat, --reopen, and undo reopen.
	code, doneTextOut, errOut := execCLI(t, []string{"--db", dbPath, "--tz", "UTC", "tasks", "done", recTask.ID}, "", nil, cfgDir)
	if code != exitOK || !strings.Contains(doneTextOut, "spawned=") || !strings.Contains(doneTextOut, "batch ") || errOut != "" {
		t.Fatalf("tasks done text unexpected: code=%d out=%q err=%q", code, doneTextOut, errOut)
	}
	code, noopOut, errOut := execCLI(t, []string{"--db", dbPath, "--tz", "UTC", "tasks", "done", recTask.ID}, "", nil, cfgDir)
	if code != exitOK || !strings.Contains(noopOut, "already") || errOut != "" {
		t.Fatalf("repeat tasks done noop unexpected: code=%d out=%q err=%q", code, noopOut, errOut)
	}
	code, reopenOut, errOut := execCLI(t, []string{"--db", dbPath, "--tz", "UTC", "tasks", "done", recTask.ID, "--reopen", "--json"}, "", nil, cfgDir)
	if code != exitOK {
		t.Fatalf("tasks done --reopen failed: code=%d err=%q", code, errOut)
	}
	var reopenRes store.BatchResult
	if err := json.Unmarshal([]byte(reopenOut), &reopenRes); err != nil || reopenRes.BatchID == "" {
		t.Fatalf("decode reopen JSON failed: %q (%v)", reopenOut, err)
	}
	code, _, errOut = execCLI(t, []string{"--db", dbPath, "batch", "undo", reopenRes.BatchID}, "", nil, cfgDir)
	if code != exitOK {
		t.Fatalf("undo reopen failed: code=%d err=%q", code, errOut)
	}
	// Reopen again so recTask is active todo for update assertions below.
	code, _, errOut = execCLI(t, []string{"--db", dbPath, "--tz", "UTC", "tasks", "done", recTask.ID, "--reopen"}, "", nil, cfgDir)
	if code != exitOK {
		t.Fatalf("second reopen failed: code=%d err=%q", code, errOut)
	}

	// Subcommand --help checks for done/update.
	for _, argv := range [][]string{{"tasks", "done", "--help"}, {"tasks", "update", "--help"}} {
		code, hOut, hErr := execCLI(t, argv, "", nil, cfgDir)
		if code != exitOK || !strings.Contains(hOut, "Usage:") || hErr != "" {
			t.Fatalf("tickgo %v: code=%d out=%q err=%q", argv, code, hOut, hErr)
		}
	}

	// 2. tasks update combined mutation (--json returns BatchResult), replacing tags as a full set,
	// and forwarding non-UTC --tz ("Asia/Tokyo") into DueTZ/DueAtMs/StartAtMs.
	code, updOut, errOut := execCLI(t, []string{
		"--db", dbPath, "--tz", "Asia/Tokyo", "tasks", "update", recTask.ID,
		"--title", "季度架构同步",
		"--priority", "3",
		"--list", workList.ID,
		"--tags", "新标签A,新标签B",
		"--due", "2026-12-31 10:00",
		"--start", "2026-12-31 09:00",
		"--duration", "60",
		"--remind", "2026-12-31 08:45",
		"--append-notes", "补充议程",
		"--json",
	}, "", nil, cfgDir)
	if code != exitOK {
		t.Fatalf("tasks update combined failed: code=%d err=%q", code, errOut)
	}
	var updRes store.BatchResult
	if err := json.Unmarshal([]byte(updOut), &updRes); err != nil {
		t.Fatalf("decode tasks update JSON failed: %v\n%s", err, updOut)
	}
	if updRes.BatchID == "" || len(updRes.Effects) != 1 || updRes.Effects[0].Op != store.OpUpdateTask {
		t.Fatalf("unexpected tasks update BatchResult: %+v", updRes)
	}

	tokyoLoc := domain.ResolveLocation("Asia/Tokyo")
	wantDueMs := time.Date(2026, 12, 31, 10, 0, 0, 0, tokyoLoc).UnixMilli()
	wantStartMs := time.Date(2026, 12, 31, 9, 0, 0, 0, tokyoLoc).UnixMilli()
	stCheck, err := store.OpenReadOnly(context.Background(), dbPath)
	if err != nil {
		t.Fatal(err)
	}
	detail, err := stCheck.GetTaskDetail(context.Background(), recTask.ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Title != "季度架构同步" || detail.Priority != domain.PriorityHigh || detail.ListID == nil || *detail.ListID != workList.ID ||
		detail.Notes != "初始备注\n补充议程" || detail.DueAtMs == nil || *detail.DueAtMs != wantDueMs ||
		detail.StartAtMs == nil || *detail.StartAtMs != wantStartMs || detail.DurationMin != 60 || detail.RemindAtMs == nil {
		t.Fatalf("tasks update did not persist expected fields with Asia/Tokyo tz: %+v", detail)
	}
	if len(detail.TagIDs) != 2 || slices.Contains(detail.TagIDs, oldTag.ID) {
		t.Fatalf("expected --tags to replace oldTag with 2 new tags, got tagIDs=%v", detail.TagIDs)
	}
	_ = stCheck.Close()

	// 3. Partial update (--title only) preserves notes, priority, list, tags, timeblock, recurrence; text output includes id & batchId.
	code, textUpdOut, errOut := execCLI(t, []string{"--db", dbPath, "--tz", "UTC", "tasks", "update", recTask.ID, "--title", "局部重命名"}, "", nil, cfgDir)
	if code != exitOK || !strings.Contains(textUpdOut, recTask.ID) || !strings.Contains(textUpdOut, "batch ") || errOut != "" {
		t.Fatalf("tasks update text unexpected: code=%d out=%q err=%q", code, textUpdOut, errOut)
	}

	// 4. Explicit empty --notes "" and --recurrence "" and --priority 0 clear fields without clobbering others.
	code, clearOut, errOut := execCLI(t, []string{
		"--db", dbPath, "--tz", "UTC", "tasks", "update", recTask.ID,
		"--notes", "", "--recurrence", "", "--priority", "0", "--json",
	}, "", nil, cfgDir)
	if code != exitOK {
		t.Fatalf("tasks update explicit clear failed: code=%d err=%q", code, errOut)
	}
	var clearRes store.BatchResult
	if err := json.Unmarshal([]byte(clearOut), &clearRes); err != nil || clearRes.BatchID == "" {
		t.Fatalf("decode explicit clear BatchResult failed: %q (%v)", clearOut, err)
	}
	stCheck2, err := store.OpenReadOnly(context.Background(), dbPath)
	if err != nil {
		t.Fatal(err)
	}
	detail2, err := stCheck2.GetTaskDetail(context.Background(), recTask.ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail2.Title != "局部重命名" || detail2.Notes != "" || detail2.RecurrenceRule != "" || detail2.Priority != domain.PriorityNone || detail2.StartAtMs == nil {
		t.Fatalf("explicit clear mutated unexpected fields: %+v", detail2)
	}
	beforeStats, err := stCheck2.Stats(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	beforeBatches, err := stCheck2.ListActionBatches(context.Background(), 50)
	if err != nil {
		t.Fatal(err)
	}
	_ = stCheck2.Close()

	// 5. Invalid/no-op update invocations must fail without mutating DB, outbox, or batches.
	badCases := []struct {
		name     string
		args     []string
		wantCode int
	}{
		{"no_mutation_flags", []string{"tasks", "update", recTask.ID}, exitUsage},
		{"clear_list_false_only", []string{"tasks", "update", recTask.ID, "--clear-list=false"}, exitUsage},
		{"clear_due_false_only", []string{"tasks", "update", recTask.ID, "--clear-due=false"}, exitUsage},
		{"empty_tags_csv", []string{"tasks", "update", recTask.ID, "--tags", " , "}, exitUsage},
		{"empty_tag_ids_csv", []string{"tasks", "update", recTask.ID, "--tag-ids", " , "}, exitUsage},
		{"unknown_tag_id", []string{"tasks", "update", recTask.ID, "--tag-ids", "missing-tag-id"}, exitUsage},
		{"status_done_forbidden", []string{"tasks", "update", recTask.ID, "--status", "done"}, exitUsage},
		{"missing_task_id", []string{"tasks", "update", "nonexistent-task-id", "--title", "x"}, exitNotFound},
	}
	for _, tc := range badCases {
		code, _, errOut := execCLI(t, append([]string{"--db", dbPath, "--tz", "UTC"}, tc.args...), "", nil, cfgDir)
		if code != tc.wantCode {
			t.Fatalf("%s: code=%d stderr=%q, want %d", tc.name, code, errOut, tc.wantCode)
		}
	}

	stAfter, err := store.OpenReadOnly(context.Background(), dbPath)
	if err != nil {
		t.Fatal(err)
	}
	afterStats, err := stAfter.Stats(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	afterBatches, err := stAfter.ListActionBatches(context.Background(), 50)
	if err != nil {
		t.Fatal(err)
	}
	afterDetail, err := stAfter.GetTaskDetail(context.Background(), recTask.ID)
	if err != nil {
		t.Fatal(err)
	}
	_ = stAfter.Close()
	if afterStats != beforeStats || len(afterBatches) != len(beforeBatches) || afterDetail.UpdatedAtMs != detail2.UpdatedAtMs {
		t.Fatalf("failed updates mutated DB: stats %+v->%+v batches %d->%d updatedAt %d->%d",
			beforeStats, afterStats, len(beforeBatches), len(afterBatches), detail2.UpdatedAtMs, afterDetail.UpdatedAtMs)
	}

	// Undo explicit clear batch restores notes, recurrence, and priority cleanly.
	code, _, errOut = execCLI(t, []string{"--db", dbPath, "batch", "undo", clearRes.BatchID}, "", nil, cfgDir)
	if code != exitOK {
		t.Fatalf("batch undo after tasks update failed: code=%d err=%q", code, errOut)
	}
	stRestored, err := store.OpenReadOnly(context.Background(), dbPath)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := stRestored.GetTaskDetail(context.Background(), recTask.ID)
	_ = stRestored.Close()
	if err != nil || restored.Notes != "初始备注\n补充议程" || restored.RecurrenceRule == "" || restored.Priority != domain.PriorityHigh {
		t.Fatalf("undo did not restore task fields: %+v (err=%v)", restored, err)
	}

	// 6. Exercise --tag-ids replacement and --clear-list/--clear-time-block/--clear-remind/--clear-tags.
	code, _, errOut = execCLI(t, []string{
		"--db", dbPath, "--tz", "UTC", "tasks", "update", recTask.ID,
		"--tag-ids", oldTag.ID, "--clear-list", "--clear-time-block", "--clear-remind",
	}, "", nil, cfgDir)
	if code != exitOK {
		t.Fatalf("tasks update --tag-ids + clear flags failed: code=%d err=%q", code, errOut)
	}
	stCleared, err := store.OpenReadOnly(context.Background(), dbPath)
	if err != nil {
		t.Fatal(err)
	}
	cleared, err := stCleared.GetTaskDetail(context.Background(), recTask.ID)
	_ = stCleared.Close()
	if err != nil || cleared.ListID != nil || cleared.StartAtMs != nil || cleared.RemindAtMs != nil || !slices.Equal(cleared.TagIDs, []string{oldTag.ID}) {
		t.Fatalf("clear/tag-ids update unexpected state: %+v (err=%v)", cleared, err)
	}
	code, _, errOut = execCLI(t, []string{"--db", dbPath, "--tz", "UTC", "tasks", "update", recTask.ID, "--clear-tags"}, "", nil, cfgDir)
	if code != exitOK {
		t.Fatalf("tasks update --clear-tags failed: code=%d err=%q", code, errOut)
	}
	stNoTags, err := store.OpenReadOnly(context.Background(), dbPath)
	if err != nil {
		t.Fatal(err)
	}
	noTags, err := stNoTags.GetTaskDetail(context.Background(), recTask.ID)
	_ = stNoTags.Close()
	if err != nil || len(noTags.TagIDs) != 0 {
		t.Fatalf("--clear-tags did not remove tags: %+v (err=%v)", noTags, err)
	}
}

func TestCLIReadOnlyAndTargetCommandsNeverCreateMissingDB(t *testing.T) {
	cfgDir := t.TempDir()
	missingDB := filepath.Join(t.TempDir(), "never-create.db")

	cases := []struct {
		args     []string
		wantCode int
	}{
		{[]string{"--db", missingDB, "--version"}, exitOK},
		{[]string{"--db", missingDB, "-v"}, exitOK},
		{[]string{"--db", missingDB, "version", "--json"}, exitOK},
		{[]string{"--db", missingDB, "tags"}, exitNotFound},
		{[]string{"--db", missingDB, "tags", "--json"}, exitNotFound},
		{[]string{"--db", missingDB, "tasks", "done", "some-id"}, exitNotFound},
		{[]string{"--db", missingDB, "tasks", "update", "some-id", "--title", "new"}, exitNotFound},
		{[]string{"--db", missingDB, "mcp", "--read-only"}, exitNotFound},
	}
	for _, tc := range cases {
		code, _, errOut := execCLI(t, tc.args, "", nil, cfgDir)
		if code != tc.wantCode {
			t.Fatalf("tickgo %v: code=%d stderr=%q, want %d", tc.args, code, errOut, tc.wantCode)
		}
		if _, err := os.Stat(missingDB); !os.IsNotExist(err) {
			t.Fatalf("tickgo %v unexpectedly created %s", tc.args, missingDB)
		}
	}
}

func TestCLIMCPReadOnlyEndToEnd(t *testing.T) {
	cfgDir := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "cli-mcp-ro.db")

	seedSt, err := store.Open(context.Background(), dbPath)
	if err != nil {
		t.Fatal(err)
	}
	task, err := seedSt.CreateTask(context.Background(), "ReadOnly Baseline Task")
	if err != nil {
		t.Fatal(err)
	}
	if err := seedSt.Close(); err != nil {
		t.Fatal(err)
	}

	// Pre-open independent observer to verify PRAGMA data_version and stats never change.
	observer, err := store.Open(context.Background(), dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer observer.Close()

	beforeVer, err := observer.DataVersion(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	beforeStats, err := observer.Stats(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	mcpInput := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"tickgo_get_task","arguments":{"taskId":"` + task.ID + `"}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"tickgo_quick_add","arguments":{"rawText":"blocked"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"tickgo_batch_actions","arguments":{"summary":"blocked dry","dryRun":true,"ops":[{"op":"quick_add","rawText":"x"}]}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"tickgo_batch_actions","arguments":{"summary":"blocked apply","dryRun":false,"ops":[{"op":"quick_add","rawText":"y"}]}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"tickgo_undo_batch","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"tickgo_unknown_tool","arguments":{}}}`,
	}, "\n") + "\n"

	code, stdout, stderr := execCLI(t, []string{"--db", dbPath, "mcp", "--read-only"}, mcpInput, nil, cfgDir)
	if code != exitOK {
		t.Fatalf("tickgo mcp --read-only failed: code=%d stderr=%q", code, stderr)
	}
	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	if len(lines) != 7 {
		t.Fatalf("expected 7 JSON-RPC lines, got %d: %q", len(lines), stdout)
	}

	type rpcFrame struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Code int `json:"code"`
		} `json:"error"`
	}
	parseFrame := func(idx int) rpcFrame {
		var f rpcFrame
		if err := json.Unmarshal([]byte(lines[idx]), &f); err != nil {
			t.Fatalf("line %d invalid JSON-RPC: %v (%q)", idx, err, lines[idx])
		}
		return f
	}

	// tools/list returns only 4 read-only tools.
	var listRes struct {
		Tools []map[string]any `json:"tools"`
	}
	if err := json.Unmarshal(parseFrame(0).Result, &listRes); err != nil || len(listRes.Tools) != 4 {
		t.Fatalf("expected 4 tools in read-only tools/list, got %d (err=%v)", len(listRes.Tools), err)
	}
	// Read-only tool succeeds.
	if !strings.Contains(string(parseFrame(1).Result), task.ID) || strings.Contains(string(parseFrame(1).Result), `"isError":true`) {
		t.Fatalf("read-only get_task failed: %s", string(parseFrame(1).Result))
	}
	// All 4 write calls blocked with read_only_mode.
	for _, idx := range []int{2, 3, 4, 5} {
		f := parseFrame(idx)
		if f.Error != nil || !strings.Contains(string(f.Result), `"isError":true`) || !strings.Contains(string(f.Result), `read_only_mode`) {
			t.Fatalf("write call %d expected read_only_mode tool error, got %s", idx, lines[idx])
		}
	}
	// Unknown tool returns JSON-RPC -32602.
	if f := parseFrame(6); f.Error == nil || f.Error.Code != -32602 {
		t.Fatalf("unknown tool expected -32602, got %s", lines[6])
	}

	// Observer verifies zero DB changes.
	afterVer, err := observer.DataVersion(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	afterStats, err := observer.Stats(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if afterVer != beforeVer || afterStats != beforeStats {
		t.Fatalf("CLI mcp --read-only mutated DB: data_version %d->%d stats %+v->%+v", beforeVer, afterVer, beforeStats, afterStats)
	}

	// mcp argument validation: rejects extra positional args & --json without formatting stderr as JSON.
	code, _, errOut := execCLI(t, []string{"--db", dbPath, "mcp", "extra"}, "", nil, cfgDir)
	if code != exitUsage || isJSONErrorOutput(errOut) {
		t.Fatalf("mcp extra: code=%d stderr=%q, want exitUsage plain error", code, errOut)
	}
	code, _, errOut = execCLI(t, []string{"--db", dbPath, "mcp", "--json"}, "", nil, cfgDir)
	if code != exitUsage || isJSONErrorOutput(errOut) {
		t.Fatalf("mcp --json: code=%d stderr=%q, want exitUsage plain error", code, errOut)
	}
}
