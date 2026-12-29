package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/futuretea/tickgo/internal/client/store"
	"github.com/futuretea/tickgo/internal/domain"
)

func execCLI(t *testing.T, args []string, stdin string, envMap map[string]string, cfgDir string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := Run(context.Background(), args, Env{
		Stdin:         strings.NewReader(stdin),
		Stdout:        &stdout,
		Stderr:        &stderr,
		Getenv:        func(k string) string { return envMap[k] },
		UserConfigDir: cfgDir,
	})
	return code, stdout.String(), stderr.String()
}

func TestDoctorAndReadOnlyDoNotCreateMissingDBAndDevHint(t *testing.T) {
	cfgDir := t.TempDir()
	devDir := filepath.Join(cfgDir, "TickGo Dev")
	if err := os.MkdirAll(devDir, 0o755); err != nil {
		t.Fatal(err)
	}
	devDB := filepath.Join(devDir, "tickgo.db")
	st, err := store.Open(context.Background(), devDB)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateTask(context.Background(), "Dev task"); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()

	prodDB := filepath.Join(cfgDir, "TickGo", "tickgo.db")

	// 1. doctor on missing prod DB must succeed (exit 0), report exists=false + devDbExistsHint=true, and NEVER create prodDB!
	code, out, _ := execCLI(t, []string{"doctor", "--json"}, "", nil, cfgDir)
	if code != exitOK {
		t.Fatalf("doctor exit = %d, want 0 (out=%s)", code, out)
	}
	if _, err := os.Stat(prodDB); !os.IsNotExist(err) {
		t.Fatalf("doctor must NOT create missing prodDB")
	}
	var doc struct {
		DB struct {
			Exists          bool `json:"exists"`
			DevDBExistsHint bool `json:"devDbExistsHint"`
		} `json:"db"`
		SQLiteDriverReady bool `json:"sqliteDriverReady"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil || doc.DB.Exists || !doc.DB.DevDBExistsHint || !doc.SQLiteDriverReady {
		t.Fatalf("unexpected doctor JSON: %s (err=%v)", out, err)
	}

	// 2. read-only context on missing prod DB must fail with exitNotFound (4) + --dev hint, and NOT create prodDB.
	code, _, errOut := execCLI(t, []string{"context"}, "", nil, cfgDir)
	if code != exitNotFound || !strings.Contains(errOut, "--dev") {
		t.Fatalf("context on missing prod DB: code=%d stderr=%q", code, errOut)
	}
	if _, err := os.Stat(prodDB); !os.IsNotExist(err) {
		t.Fatalf("context must NOT create missing prodDB")
	}

	// 3. write add on missing prod DB when dev DB exists must refuse (exitUsage=2) unless --dev or --init passed.
	code, _, errOut = execCLI(t, []string{"add", "Accidental prod task"}, "", nil, cfgDir)
	if code != exitUsage || !strings.Contains(errOut, "--dev") {
		t.Fatalf("add with devDbExistsHint: code=%d stderr=%q", code, errOut)
	}

	// 4. --dev flag MUST beat TICKGO_DATA_DIR environment variable and read devDB cleanly.
	code, out, errOut = execCLI(t, []string{"--dev", "context", "--json"}, "", map[string]string{
		"TICKGO_DATA_DIR": filepath.Join(cfgDir, "wrong-env-dir"),
	}, cfgDir)
	if code != exitOK || !strings.Contains(out, "Dev task") {
		t.Fatalf("--dev context failed: code=%d out=%s err=%s", code, out, errOut)
	}

	// 5. Explicit --dev=false and --init=false must NOT invert to true; invalid bool must fail with exitUsage (2).
	code, _, _ = execCLI(t, []string{"--dev=false", "context"}, "", nil, cfgDir)
	if code != exitNotFound {
		t.Fatalf("--dev=false should target missing prod DB (exit 4), got %d", code)
	}
	code, _, _ = execCLI(t, []string{"--init=false", "add", "Blocked task"}, "", nil, cfgDir)
	if code != exitUsage {
		t.Fatalf("--init=false must NOT bypass devDbExistsHint (exit 2), got %d", code)
	}
	if _, err := os.Stat(prodDB); !os.IsNotExist(err) {
		t.Fatalf("--init=false created prodDB unexpectedly")
	}
	code, _, _ = execCLI(t, []string{"--dev=invalid", "doctor"}, "", nil, cfgDir)
	if code != exitUsage {
		t.Fatalf("--dev=invalid exit=%d, want 2", code)
	}
}

func TestCLIBatchPreviewApplyUndoTrailingFlagsAndExitCodes(t *testing.T) {
	cfgDir := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "cli-e2e.db")

	// Add via stdin ("-") + trailing flags (--json after positional arg).
	code, out, errOut := execCLI(t, []string{"--db", dbPath, "add", "-", "--json"}, "明天 评审架构 !高 #工作\n", nil, cfgDir)
	if code != exitOK {
		t.Fatalf("add - failed: code=%d out=%s err=%s", code, out, errOut)
	}
	var addRes struct {
		BatchID string `json:"batchId"`
		Effects []struct {
			TargetID string `json:"targetId"`
		} `json:"effects"`
	}
	if err := json.Unmarshal([]byte(out), &addRes); err != nil || len(addRes.Effects) != 1 {
		t.Fatalf("unexpected add output: %s (%v)", out, err)
	}
	taskID := addRes.Effects[0].TargetID

	// Trailing --json after positional <task-id> on tasks view.
	code, out, errOut = execCLI(t, []string{"--db", dbPath, "tasks", "view", taskID, "--json"}, "", nil, cfgDir)
	if code != exitOK || !strings.Contains(out, "评审架构") {
		t.Fatalf("tasks view trailing --json failed: code=%d out=%s err=%s", code, out, errOut)
	}

	// Field projection whitelist on tasks list.
	code, out, errOut = execCLI(t, []string{"--db", dbPath, "tasks", "list", "--view", "all", "--json", "--fields", "id,title"}, "", nil, cfgDir)
	if code != exitOK || !strings.Contains(out, `"title"`) || strings.Contains(out, `"updatedAtMs"`) {
		t.Fatalf("tasks list --fields failed: code=%d out=%s err=%s", code, out, errOut)
	}

	// batch preview on existing DB must NOT trigger SQLITE_READONLY and must leave DB unchanged.
	planJSON := `{"summary":"preview test","ops":[{"op":"update_task","taskId":"` + taskID + `","priority":1}]}`
	code, out, errOut = execCLI(t, []string{"--db", dbPath, "batch", "preview", "--stdin", "--json"}, planJSON, nil, cfgDir)
	var prevRes store.BatchResult
	if code != exitOK || json.Unmarshal([]byte(out), &prevRes) != nil || !prevRes.DryRun || prevRes.BatchID != "" {
		t.Fatalf("batch preview failed: code=%d out=%s err=%s", code, out, errOut)
	}
	// batch apply --dry-run must behave identically to batch preview.
	code, out, errOut = execCLI(t, []string{"--db", dbPath, "batch", "apply", "--stdin", "--dry-run", "--json"}, planJSON, nil, cfgDir)
	if code != exitOK || json.Unmarshal([]byte(out), &prevRes) != nil || !prevRes.DryRun {
		t.Fatalf("batch apply --dry-run failed: code=%d out=%s err=%s", code, out, errOut)
	}

	// Forbidden delete_task must return exitUsage (2).
	delJSON := `{"summary":"bad","ops":[{"op":"delete_task","taskId":"` + taskID + `"}]}`
	code, _, errOut = execCLI(t, []string{"--db", dbPath, "batch", "apply", "--stdin", "--json"}, delJSON, nil, cfgDir)
	if code != exitUsage || !strings.Contains(errOut, `"error"`) {
		t.Fatalf("delete_task exit=%d stderr=%s, want 2 with JSON error", code, errOut)
	}

	// Oversized input (>4 MiB) must fail fast with exitUsage (2).
	huge := strings.Repeat("a", (4<<20)+16)
	code, _, _ = execCLI(t, []string{"--db", dbPath, "batch", "preview", "--stdin"}, huge, nil, cfgDir)
	if code != exitUsage {
		t.Fatalf("oversized stdin exit=%d, want 2", code)
	}

	// Apply batch, modify task out-of-band to force conflict -> undo must exitConflict (3), then --force succeeds (0).
	code, out, errOut = execCLI(t, []string{"--db", dbPath, "batch", "apply", "--stdin", "--json"}, planJSON, nil, cfgDir)
	if code != exitOK {
		t.Fatalf("batch apply failed: code=%d out=%s err=%s", code, out, errOut)
	}
	var applyRes struct {
		BatchID string `json:"batchId"`
	}
	if err := json.Unmarshal([]byte(out), &applyRes); err != nil || applyRes.BatchID == "" {
		t.Fatalf("unexpected applyRes: %s", out)
	}
	st, err := store.Open(context.Background(), dbPath)
	if err != nil {
		t.Fatal(err)
	}
	newTitle := "Manually edited"
	if _, err := st.UpdateTask(context.Background(), taskID, store.TaskUpdateInput{Title: &newTitle}); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()

	// Undo with trailing --json -> exitConflict (3).
	code, _, errOut = execCLI(t, []string{"--db", dbPath, "batch", "undo", applyRes.BatchID, "--json"}, "", nil, cfgDir)
	if code != exitConflict || !strings.Contains(errOut, `"undo_conflict"`) {
		t.Fatalf("conflicted undo: code=%d stderr=%s, want 3", code, errOut)
	}
	// Forced undo with trailing --force --json -> exitOK (0).
	code, out, errOut = execCLI(t, []string{"--db", dbPath, "batch", "undo", applyRes.BatchID, "--force", "--json"}, "", nil, cfgDir)
	var undoRes store.UndoResult
	if code != exitOK || json.Unmarshal([]byte(out), &undoRes) != nil || !undoRes.Forced {
		t.Fatalf("forced undo failed: code=%d out=%s err=%s", code, out, errOut)
	}
	// batch history and review must succeed on existing DB.
	code, out, errOut = execCLI(t, []string{"--db", dbPath, "batch", "history", "--json"}, "", nil, cfgDir)
	if code != exitOK || !strings.Contains(out, applyRes.BatchID) {
		t.Fatalf("batch history failed: code=%d out=%s err=%s", code, out, errOut)
	}
	code, out, errOut = execCLI(t, []string{"--db", dbPath, "review", "--days", "7", "--json"}, "", nil, cfgDir)
	if code != exitOK || !strings.Contains(out, `"focusSummary"`) {
		t.Fatalf("review failed: code=%d out=%s err=%s", code, out, errOut)
	}

	// "--" end-of-flags terminator must preserve dash-prefixed titles verbatim (including "--json").
	code, out, errOut = execCLI(t, []string{"--db", dbPath, "add", "--json", "--", "-fix login"}, "", nil, cfgDir)
	if code != exitOK || !strings.Contains(out, "-fix login") {
		t.Fatalf("add -- -fix login failed: code=%d out=%s err=%s", code, out, errOut)
	}
	code, out, errOut = execCLI(t, []string{"--db", dbPath, "add", "--", "--json"}, "", nil, cfgDir)
	if code != exitOK || !strings.Contains(out, "--json") {
		t.Fatalf("add -- --json failed: code=%d out=%s err=%s", code, out, errOut)
	}

	// tasks list with --list / --tag (without --view) must filter orthogonally, and invalid --view must exit 2.
	st2, err := store.Open(context.Background(), dbPath)
	if err != nil {
		t.Fatal(err)
	}
	workList, err := st2.CreateList(context.Background(), store.ListInput{Name: "FilterList"})
	if err != nil {
		t.Fatal(err)
	}
	tagOps, err := st2.CreateTag(context.Background(), store.TagInput{Name: "Ops"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st2.CreateTaskWithInput(context.Background(), store.TaskCreateInput{
		ListID: &workList.ID,
		Title:  "OnlyInFilterList",
		TagIDs: []string{tagOps.ID},
	}); err != nil {
		t.Fatal(err)
	}
	_ = st2.Close()

	code, out, errOut = execCLI(t, []string{"--db", dbPath, "tasks", "list", "--list", workList.ID, "--json"}, "", nil, cfgDir)
	if code != exitOK || !strings.Contains(out, "OnlyInFilterList") || strings.Contains(out, "-fix login") {
		t.Fatalf("tasks list --list filter failed: code=%d out=%s err=%s", code, out, errOut)
	}
	code, out, errOut = execCLI(t, []string{"--db", dbPath, "tasks", "list", "--tag", tagOps.ID, "--json"}, "", nil, cfgDir)
	if code != exitOK || !strings.Contains(out, "OnlyInFilterList") || strings.Contains(out, "-fix login") {
		t.Fatalf("tasks list --tag filter failed: code=%d out=%s err=%s", code, out, errOut)
	}
	code, _, _ = execCLI(t, []string{"--db", dbPath, "tasks", "list", "--view", "bogus"}, "", nil, cfgDir)
	if code != exitUsage {
		t.Fatalf("tasks list --view bogus exit=%d, want 2", code)
	}
}

func TestCLISubcommandHelpAndRichTaskOutput(t *testing.T) {
	cfgDir := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "cli-help.db")

	// 1. Every subcommand MUST accept --help / -h with exitOK (0) and zero DB side effects.
	helpCases := [][]string{
		{"context", "--help"},
		{"tasks", "--help"},
		{"tasks", "list", "--help"},
		{"tasks", "view", "-h"},
		{"add", "--help"},
		{"batch", "--help"},
		{"batch", "preview", "--help"},
		{"batch", "apply", "--help"},
		{"batch", "history", "--help"},
		{"batch", "undo", "--help"},
		{"review", "--help"},
		{"export", "--help"},
		{"import", "--help"},
		{"mcp", "--help"},
		{"doctor", "--help"},
	}
	for _, argv := range helpCases {
		code, out, errOut := execCLI(t, append([]string{"--db", dbPath}, argv...), "", nil, cfgDir)
		if code != exitOK || strings.TrimSpace(out) == "" || errOut != "" {
			t.Fatalf("tickgo %v: code=%d stdout=%q stderr=%q, want exitOK with usage on stdout", argv, code, out, errOut)
		}
	}
	if _, err := os.Stat(dbPath); !os.IsNotExist(err) {
		t.Fatalf("subcommand --help must not create missing DB file")
	}

	// 2. tasks list / tasks view text output & --fields projection include list, tags, timeBlock, remind, recurrence.
	st, err := store.Open(context.Background(), dbPath)
	if err != nil {
		t.Fatal(err)
	}
	workList, err := st.CreateList(context.Background(), store.ListInput{Name: "工作清单"})
	if err != nil {
		t.Fatal(err)
	}
	tagFocus, err := st.CreateTag(context.Background(), store.TagInput{Name: "深度工作"})
	if err != nil {
		t.Fatal(err)
	}
	startMs := time.Date(2026, 12, 28, 9, 30, 0, 0, time.UTC).UnixMilli()
	remindMs := time.Date(2026, 12, 28, 9, 15, 0, 0, time.UTC).UnixMilli()
	created, err := st.CreateTaskWithInput(context.Background(), store.TaskCreateInput{
		ListID:         &workList.ID,
		Title:          "季度规划评审",
		DueTZ:          "UTC",
		StartAtMs:      &startMs,
		DurationMin:    90,
		RemindAtMs:     &remindMs,
		RecurrenceRule: `{"freq":"weekly","interval":1,"weekdays":[1,3]}`,
		TagIDs:         []string{tagFocus.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = st.Close()

	code, listOut, errOut := execCLI(t, []string{"--db", dbPath, "--tz", "UTC", "tasks", "list", "--view", "all"}, "", nil, cfgDir)
	if code != exitOK {
		t.Fatalf("tasks list failed: code=%d err=%s", code, errOut)
	}
	for _, want := range []string{"09:30-11:00", "工作清单", "#深度工作"} {
		if !strings.Contains(listOut, want) {
			t.Fatalf("tasks list text missing %q in:\n%s", want, listOut)
		}
	}

	code, viewOut, errOut := execCLI(t, []string{"--db", dbPath, "--tz", "UTC", "tasks", "view", created.ID}, "", nil, cfgDir)
	if code != exitOK {
		t.Fatalf("tasks view failed: code=%d err=%s", code, errOut)
	}
	for _, want := range []string{"工作清单", "#深度工作", "09:30-11:00", "09:15", "weekly"} {
		if !strings.Contains(viewOut, want) {
			t.Fatalf("tasks view text missing %q in:\n%s", want, viewOut)
		}
	}

	code, projOut, errOut := execCLI(t, []string{"--db", dbPath, "--tz", "UTC", "tasks", "list", "--view", "all", "--json", "--fields", "id,timeBlock,startAtMs,durationMin,remindAtMs,recurrenceRule"}, "", nil, cfgDir)
	if code != exitOK {
		t.Fatalf("tasks list --fields timeBlock failed: code=%d err=%s", code, errOut)
	}
	for _, want := range []string{`"timeBlock"`, "09:30-11:00", `"durationMin": 90`, `"remindAtMs"`, `"recurrenceRule"`} {
		if !strings.Contains(projOut, want) {
			t.Fatalf("tasks list --fields JSON missing %q in:\n%s", want, projOut)
		}
	}
}

func TestCLITasksListExcludesWontDoByDefaultAndShowsInCompleted(t *testing.T) {
	cfgDir := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "cli-wontdo.db")

	st, err := store.Open(context.Background(), dbPath)
	if err != nil {
		t.Fatal(err)
	}
	dueMs := time.Date(2026, 12, 28, 15, 0, 0, 0, time.UTC).UnixMilli()
	if _, err := st.CreateTaskWithInput(context.Background(), store.TaskCreateInput{
		Title:   "活跃待办项",
		DueAtMs: &dueMs,
	}); err != nil {
		t.Fatal(err)
	}
	wontTask, err := st.CreateTaskWithInput(context.Background(), store.TaskCreateInput{
		Title:   "已放弃项",
		DueAtMs: &dueMs,
	})
	if err != nil {
		t.Fatal(err)
	}
	wontStatus := domain.StatusWontDo
	if _, err := st.UpdateTask(context.Background(), wontTask.ID, store.TaskUpdateInput{Status: &wontStatus}); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()

	code, activeOut, errOut := execCLI(t, []string{"--db", dbPath, "--tz", "UTC", "tasks", "list", "--view", "all"}, "", nil, cfgDir)
	if code != exitOK {
		t.Fatalf("tasks list active failed: code=%d err=%s", code, errOut)
	}
	if !strings.Contains(activeOut, "活跃待办项") || strings.Contains(activeOut, "已放弃项") {
		t.Fatalf("default tasks list should include only todo task, got:\n%s", activeOut)
	}

	code, completedOut, errOut := execCLI(t, []string{"--db", dbPath, "--tz", "UTC", "tasks", "list", "--view", "completed"}, "", nil, cfgDir)
	if code != exitOK {
		t.Fatalf("tasks list completed failed: code=%d err=%s", code, errOut)
	}
	if !strings.Contains(completedOut, "[-]") || !strings.Contains(completedOut, "已放弃项") {
		t.Fatalf("completed view should include wont_do task with [-] marker, got:\n%s", completedOut)
	}

	code, allOut, errOut := execCLI(t, []string{"--db", dbPath, "--tz", "UTC", "tasks", "list", "--view", "all", "--include-completed"}, "", nil, cfgDir)
	if code != exitOK {
		t.Fatalf("tasks list --include-completed failed: code=%d err=%s", code, errOut)
	}
	if !strings.Contains(allOut, "活跃待办项") || !strings.Contains(allOut, "已放弃项") {
		t.Fatalf("tasks list --include-completed should include both todo and wont_do, got:\n%s", allOut)
	}
}
