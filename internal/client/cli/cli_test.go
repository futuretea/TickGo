package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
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
		{"lists", "--help"},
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

func isJSONErrorOutput(stderr string) bool {
	var env struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	return json.Unmarshal([]byte(strings.TrimSpace(stderr)), &env) == nil && env.Error.Code != ""
}

func TestCLIFlagParsingAndStrictPositionalArgs(t *testing.T) {
	cfgDir := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "cli-flags.db")

	st, err := store.Open(context.Background(), dbPath)
	if err != nil {
		t.Fatal(err)
	}
	workList, err := st.CreateList(context.Background(), store.ListInput{Name: "SingleDashList"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateTaskWithInput(context.Background(), store.TaskCreateInput{
		Title:  "SingleDashTask",
		ListID: &workList.ID,
	}); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()

	t.Run("SingleDashValueAndBoolFlags", func(t *testing.T) {
		code, out, errOut := execCLI(t, []string{"--db", dbPath, "tasks", "list", "-view", "all", "-json"}, "", nil, cfgDir)
		if code != exitOK || !strings.Contains(out, "SingleDashTask") {
			t.Fatalf("tasks list -view all -json: code=%d out=%s err=%s", code, out, errOut)
		}
		code, out, errOut = execCLI(t, []string{"--db", dbPath, "tasks", "list", "-list", workList.ID, "-limit", "5", "-json"}, "", nil, cfgDir)
		if code != exitOK || !strings.Contains(out, "SingleDashTask") {
			t.Fatalf("tasks list -list -limit: code=%d out=%s err=%s", code, out, errOut)
		}
		code, out, errOut = execCLI(t, []string{"--db", dbPath, "context", "-days", "3", "-list", workList.ID, "-max-per-bucket", "5", "-json"}, "", nil, cfgDir)
		if code != exitOK || !strings.Contains(out, "SingleDashTask") {
			t.Fatalf("context single-dash flags: code=%d out=%s err=%s", code, out, errOut)
		}
		code, out, errOut = execCLI(t, []string{"--db", dbPath, "add", "TrailingListTask", "-list", workList.ID, "-json"}, "", nil, cfgDir)
		if code != exitOK || !strings.Contains(out, "TrailingListTask") || strings.Contains(out, workList.ID+" TrailingListTask") {
			t.Fatalf("add trailing -list: code=%d out=%s err=%s", code, out, errOut)
		}
		outFile := filepath.Join(t.TempDir(), "single-dash-export.json")
		code, out, errOut = execCLI(t, []string{"--db", dbPath, "export", "-out", outFile, "-json"}, "", nil, cfgDir)
		if code != exitOK || !strings.Contains(out, outFile) {
			t.Fatalf("export -out -json: code=%d out=%s err=%s", code, out, errOut)
		}
		impDB := filepath.Join(t.TempDir(), "single-dash-import.db")
		code, out, errOut = execCLI(t, []string{"--db", impDB, "import", "-file", outFile, "-json"}, "", nil, cfgDir)
		if code != exitOK || !strings.Contains(out, `"tasksImported": 2`) {
			t.Fatalf("import -file -json: code=%d out=%s err=%s", code, out, errOut)
		}
	})

	t.Run("DanglingTrailingValueFlagsErrorWithoutDBCreation", func(t *testing.T) {
		missingDB := filepath.Join(t.TempDir(), "must-not-exist.db")
		code, _, errOut := execCLI(t, []string{"--db", missingDB, "add", "Hello", "--list"}, "", nil, cfgDir)
		if code != exitUsage || isJSONErrorOutput(errOut) || !strings.Contains(errOut, "--list") {
			t.Fatalf("add dangling --list: code=%d err=%q", code, errOut)
		}
		if _, err := os.Stat(missingDB); !os.IsNotExist(err) {
			t.Fatalf("dangling --list must NOT create missing DB %s", missingDB)
		}

		code, _, errOut = execCLI(t, []string{"--db", missingDB, "add", "Hello", "--json", "--list"}, "", nil, cfgDir)
		if code != exitUsage || !isJSONErrorOutput(errOut) {
			t.Fatalf("add --json dangling --list: code=%d err=%q, want exitUsage JSON", code, errOut)
		}
		if _, err := os.Stat(missingDB); !os.IsNotExist(err) {
			t.Fatalf("dangling --list with --json must NOT create missing DB %s", missingDB)
		}

		code, _, errOut = execCLI(t, []string{"--db", missingDB, "add", "-", "--list"}, "stdin text", nil, cfgDir)
		if code != exitUsage {
			t.Fatalf("add - --list: code=%d err=%q, want exitUsage", code, errOut)
		}
		code, _, errOut = execCLI(t, []string{"--db", dbPath, "tasks", "list", "extra", "--view"}, "", nil, cfgDir)
		if code != exitUsage || !strings.Contains(errOut, "--view") {
			t.Fatalf("tasks list extra --view: code=%d err=%q, want usage error mentioning --view", code, errOut)
		}
	})

	t.Run("HasJSONFlagAccuracyAndLastWins", func(t *testing.T) {
		missingDB := filepath.Join(t.TempDir(), "missing-json-check.db")
		cases := []struct {
			name     string
			args     []string
			wantCode int
			wantJSON bool
		}{
			{
				name:     "global_value_flag_skips_json_token",
				args:     []string{"--db", "--json", "--unknown-global"},
				wantCode: exitUsage,
				wantJSON: false,
			},
			{
				name:     "global_error_with_trailing_json",
				args:     []string{"--unknown-global", "--json"},
				wantCode: exitUsage,
				wantJSON: true,
			},
			{
				name:     "single_dash_json_error",
				args:     []string{"--db", dbPath, "tasks", "list", "-view", "bogus", "-json"},
				wantCode: exitUsage,
				wantJSON: true,
			},
			{
				name:     "query_value_equals_json_not_flag",
				args:     []string{"--db", dbPath, "tasks", "list", "--query", "--json", "--bad"},
				wantCode: exitUsage,
				wantJSON: false,
			},
			{
				name:     "bad_flag_with_real_json_flag",
				args:     []string{"--db", dbPath, "tasks", "list", "--bad", "--json"},
				wantCode: exitUsage,
				wantJSON: true,
			},
			{
				name:     "view_value_equals_json_not_flag",
				args:     []string{"--db", dbPath, "tasks", "list", "--view", "--json"},
				wantCode: exitUsage,
				wantJSON: false,
			},
			{
				name:     "cross_command_unknown_file_does_not_eat_json",
				args:     []string{"--db", dbPath, "doctor", "--file", "--json"},
				wantCode: exitUsage,
				wantJSON: true,
			},
			{
				name:     "last_wins_json_false_overrides_json_true",
				args:     []string{"--db", dbPath, "tasks", "list", "--json", "--json=false", "--view", "bogus"},
				wantCode: exitUsage,
				wantJSON: false,
			},
			{
				name:     "last_wins_json_true_overrides_json_false",
				args:     []string{"--db", dbPath, "tasks", "list", "-json=false", "-json=1", "--view", "bogus"},
				wantCode: exitUsage,
				wantJSON: true,
			},
			{
				name:     "double_dash_preserves_prior_json_flag",
				args:     []string{"--db", missingDB, "tasks", "view", "--json", "--", "-id-with-dash", "--json=false"},
				wantCode: exitUsage,
				wantJSON: true,
			},
			{
				name:     "query_consumes_double_dash_then_json_active",
				args:     []string{"--db", missingDB, "tasks", "list", "--query", "--", "--json"},
				wantCode: exitNotFound,
				wantJSON: true,
			},
			{
				name:     "double_dash_command_name_not_json",
				args:     []string{"--", "--json"},
				wantCode: exitUsage,
				wantJSON: false,
			},
			{
				name:     "invalid_json_bool_does_not_enable_json",
				args:     []string{"--db", dbPath, "tasks", "list", "--json=notabool"},
				wantCode: exitUsage,
				wantJSON: false,
			},
			{
				name:     "invalid_json_bool_preserves_prior_json_true",
				args:     []string{"--db", dbPath, "tasks", "list", "--json", "--json=notabool"},
				wantCode: exitUsage,
				wantJSON: true,
			},
			{
				name:     "add_double_dash_empty_stdin_preserves_json_stderr",
				args:     []string{"--db", dbPath, "add", "--json", "--", "-"},
				wantCode: exitUsage,
				wantJSON: true,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				code, _, errOut := execCLI(t, tc.args, "", nil, cfgDir)
				if code != tc.wantCode {
					t.Fatalf("args=%v: code=%d, want %d (stderr=%q)", tc.args, code, tc.wantCode, errOut)
				}
				if gotJSON := isJSONErrorOutput(errOut); gotJSON != tc.wantJSON {
					t.Fatalf("args=%v: jsonStderr=%v, want %v (stderr=%q)", tc.args, gotJSON, tc.wantJSON, errOut)
				}
			})
		}

		t.Run("flagset_without_json_flag_clears_jsonErr", func(t *testing.T) {
			fs := newFlagSet("no-json-cmd")
			fs.String("name", "", "name")
			jsonErr := true
			g := globalOpts{jsonErr: &jsonErr}
			err := parseFlags(fs, &g, []string{"--json"}, io.Discard)
			if err == nil || jsonErr {
				t.Fatalf("expected parse error and jsonErr=false, got err=%v jsonErr=%v", err, jsonErr)
			}
		})
	})

	t.Run("DashPrefixedValuesAndDoubleDashTerminator", func(t *testing.T) {
		code, _, errOut := execCLI(t, []string{"--db", dbPath, "review", "--days", "-1", "--json"}, "", nil, cfgDir)
		if code != exitOK {
			t.Fatalf("review --days -1 failed: code=%d err=%q", code, errOut)
		}
		code, _, errOut = execCLI(t, []string{"--db", dbPath, "tasks", "list", "--limit", "-5", "--json"}, "", nil, cfgDir)
		if code != exitOK {
			t.Fatalf("tasks list --limit -5 failed: code=%d err=%q", code, errOut)
		}
		code, _, errOut = execCLI(t, []string{"--db", dbPath, "tasks", "list", "--view", "-h"}, "", nil, cfgDir)
		if code != exitUsage || !strings.Contains(errOut, `invalid view "-h"`) {
			t.Fatalf("tasks list --view -h: code=%d err=%q, want invalid view -h", code, errOut)
		}
		code, out, errOut := execCLI(t, []string{"--db", dbPath, "add", "--", "--list"}, "", nil, cfgDir)
		if code != exitOK || !strings.Contains(out, "--list") {
			t.Fatalf("add -- --list: code=%d out=%q err=%q", code, out, errOut)
		}
		code, out, errOut = execCLI(t, []string{"--db", dbPath, "add", "-"}, "Task from stdin", nil, cfgDir)
		if code != exitOK || !strings.Contains(out, "Task from stdin") {
			t.Fatalf("add -: code=%d out=%q err=%q", code, out, errOut)
		}
	})

	t.Run("FlagOnlySubcommandsRejectPositionalArgsAndAllowHelp", func(t *testing.T) {
		strictCmds := [][]string{
			{"context", "extra"},
			{"lists", "extra"},
			{"tasks", "list", "all"},
			{"batch", "preview", "--stdin", "extra"},
			{"batch", "apply", "--stdin", "extra"},
			{"batch", "history", "extra"},
			{"review", "extra"},
			{"doctor", "extra"},
			{"export", "extra"},
			{"import", "--stdin", "extra"},
		}
		for _, argv := range strictCmds {
			code, _, errOut := execCLI(t, append([]string{"--db", dbPath}, argv...), "", nil, cfgDir)
			if code != exitUsage || !strings.Contains(errOut, "positional arguments") {
				t.Fatalf("tickgo %v: code=%d err=%q, want exitUsage positional args error", argv, code, errOut)
			}
			// Passing -h alongside positional args must still print help (exit 0).
			helpArgs := append([]string{"--db", dbPath}, append(slices.Clone(argv), "-h")...)
			code, out, errOut := execCLI(t, helpArgs, "", nil, cfgDir)
			if code != exitOK || strings.TrimSpace(out) == "" || errOut != "" {
				t.Fatalf("tickgo %v -h: code=%d out=%q err=%q, want exitOK help", argv, code, out, errOut)
			}
		}
	})
}

func TestCLIMCPAndDoctorTimezoneForwarding(t *testing.T) {
	cfgDir := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "mcp-tz.db")

	// 1. doctor --json includes --tz before "mcp" when set, and omits --tz when unset.
	code, out, errOut := execCLI(t, []string{"--db", dbPath, "--tz", "Asia/Tokyo", "doctor", "--json"}, "", nil, cfgDir)
	if code != exitOK {
		t.Fatalf("doctor --tz failed: code=%d err=%q", code, errOut)
	}
	var docWithTZ struct {
		MCPConfigExample struct {
			Args []string `json:"args"`
		} `json:"mcpConfigExample"`
	}
	if err := json.Unmarshal([]byte(out), &docWithTZ); err != nil {
		t.Fatalf("unmarshal doctor JSON: %v", err)
	}
	wantArgs := []string{"--db", dbPath, "--tz", "Asia/Tokyo", "mcp"}
	if !slices.Equal(docWithTZ.MCPConfigExample.Args, wantArgs) {
		t.Fatalf("doctor mcpConfigExample.args = %v, want %v", docWithTZ.MCPConfigExample.Args, wantArgs)
	}

	wantNoTZArgs := []string{"--db", dbPath, "mcp"}
	for _, argv := range [][]string{
		{"--db", dbPath, "doctor", "--json"},
		{"--db", dbPath, "--tz", "   ", "doctor", "--json"},
	} {
		code, outNoTZ, errOut := execCLI(t, argv, "", nil, cfgDir)
		if code != exitOK {
			t.Fatalf("doctor %v failed: code=%d err=%q", argv, code, errOut)
		}
		var docNoTZ struct {
			MCPConfigExample struct {
				Args []string `json:"args"`
			} `json:"mcpConfigExample"`
		}
		if err := json.Unmarshal([]byte(outNoTZ), &docNoTZ); err != nil {
			t.Fatalf("unmarshal doctor JSON (%v): %v", argv, err)
		}
		if !slices.Equal(docNoTZ.MCPConfigExample.Args, wantNoTZArgs) {
			t.Fatalf("doctor (%v) mcpConfigExample.args = %v, want %v", argv, docNoTZ.MCPConfigExample.Args, wantNoTZArgs)
		}
	}

	// 2. tickgo --db <db> --tz Pacific/Kiritimati mcp forwards default --tz to MCP tools,
	// while explicit per-call arguments.timezone ("Pacific/Honolulu", 24h behind) overrides it.
	kiritimatiToday := time.Now().In(domain.ResolveLocation("Pacific/Kiritimati")).Format("2006-01-02")
	honoluluToday := time.Now().In(domain.ResolveLocation("Pacific/Honolulu")).Format("2006-01-02")
	if kiritimatiToday == honoluluToday {
		t.Fatalf("test invariant violated: Pacific/Kiritimati and Pacific/Honolulu must differ in calendar date")
	}

	mcpInput := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"tickgo_workspace_context","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"tickgo_workspace_context","arguments":{"timezone":"Pacific/Honolulu"}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"tickgo_quick_add","arguments":{"rawText":"今天 Kiritimati 任务"}}}`,
	}, "\n") + "\n"

	code, mcpOut, mcpErr := execCLI(t, []string{"--db", dbPath, "--tz", "Pacific/Kiritimati", "mcp"}, mcpInput, nil, cfgDir)
	if code != exitOK {
		t.Fatalf("tickgo --tz mcp failed: code=%d stderr=%q", code, mcpErr)
	}
	lines := strings.Split(strings.TrimSpace(mcpOut), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 MCP JSON-RPC responses, got %d: %q", len(lines), mcpOut)
	}

	decodeToolText := func(line string) string {
		var resp struct {
			Result struct {
				Content []struct {
					Text string `json:"text"`
				} `json:"content"`
				IsError bool `json:"isError"`
			} `json:"result"`
			Error any `json:"error"`
		}
		if err := json.Unmarshal([]byte(line), &resp); err != nil || resp.Error != nil || resp.Result.IsError || len(resp.Result.Content) == 0 {
			t.Fatalf("unexpected MCP response %q (err=%v)", line, err)
		}
		return resp.Result.Content[0].Text
	}

	if text := decodeToolText(lines[0]); !strings.Contains(text, `"todayDate":"`+kiritimatiToday+`"`) || !strings.Contains(text, `"timezone":"Pacific/Kiritimati"`) {
		t.Fatalf("default --tz Pacific/Kiritimati not applied to workspace_context: got %s, want todayDate=%s timezone=Pacific/Kiritimati", text, kiritimatiToday)
	}
	if text := decodeToolText(lines[1]); !strings.Contains(text, `"todayDate":"`+honoluluToday+`"`) || !strings.Contains(text, `"timezone":"Pacific/Honolulu"`) {
		t.Fatalf("explicit arguments.timezone did not override --tz: got %s, want todayDate=%s timezone=Pacific/Honolulu", text, honoluluToday)
	}
	if text := decodeToolText(lines[2]); !strings.Contains(text, `"dueTz":"Pacific/Kiritimati"`) {
		t.Fatalf("default --tz Pacific/Kiritimati not applied to tickgo_quick_add: got %s", text)
	}
}

func TestCLIListsReviewListFilterAndUnlimitedFields(t *testing.T) {
	cfgDir := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "cli-lists-review.db")

	st, err := store.Open(context.Background(), dbPath)
	if err != nil {
		t.Fatal(err)
	}
	workList, err := st.CreateList(context.Background(), store.ListInput{Name: "工作", Color: "#3b82f6"})
	if err != nil {
		t.Fatal(err)
	}
	archivedList, err := st.CreateList(context.Background(), store.ListInput{Name: "旧项目"})
	if err != nil {
		t.Fatal(err)
	}
	archived := true
	if _, err := st.UpdateList(context.Background(), archivedList.ID, store.ListInput{Name: archivedList.Name, Archived: &archived}); err != nil {
		t.Fatal(err)
	}
	personalList, err := st.CreateList(context.Background(), store.ListInput{Name: "个人"})
	if err != nil {
		t.Fatal(err)
	}
	// Inbox task + 55 work tasks (52 active + 2 done + 1 wont_do) + 1 personal done task.
	if _, err := st.CreateTask(context.Background(), "收件箱事项"); err != nil {
		t.Fatal(err)
	}
	doneStatus := domain.StatusDone
	wontStatus := domain.StatusWontDo
	ops := make([]store.ActionOp, 0, 56)
	for i := 0; i < 52; i++ {
		title := "工作待办"
		ops = append(ops, store.ActionOp{Op: store.OpCreateTask, Title: &title, ListID: &workList.ID})
	}
	for i := 0; i < 2; i++ {
		title := "工作已完成"
		ops = append(ops, store.ActionOp{Op: store.OpCreateTask, Title: &title, ListID: &workList.ID, Status: &doneStatus})
	}
	wontTitle := "工作已放弃"
	ops = append(ops, store.ActionOp{Op: store.OpCreateTask, Title: &wontTitle, ListID: &workList.ID, Status: &wontStatus})
	persTitle := "个人已完成"
	ops = append(ops, store.ActionOp{Op: store.OpCreateTask, Title: &persTitle, ListID: &personalList.ID, Status: &doneStatus})
	if _, err := st.ApplyActionBatch(context.Background(), store.ActionBatchInput{Summary: "seed", Timezone: "UTC", Ops: ops}); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()

	// 1. tickgo lists --json contract: {"inboxCount", "lists": [{"id","name","color","icon","archived","activeCount"}]}.
	code, listsJSON, errOut := execCLI(t, []string{"--db", dbPath, "lists", "--json"}, "", nil, cfgDir)
	if code != exitOK {
		t.Fatalf("tickgo lists --json failed: code=%d err=%s", code, errOut)
	}
	var listsResp struct {
		InboxCount int64 `json:"inboxCount"`
		Lists      []struct {
			ID          string `json:"id"`
			Name        string `json:"name"`
			Color       string `json:"color"`
			Icon        string `json:"icon"`
			Archived    bool   `json:"archived"`
			ActiveCount int64  `json:"activeCount"`
		} `json:"lists"`
	}
	if err := json.Unmarshal([]byte(listsJSON), &listsResp); err != nil {
		t.Fatalf("decode lists JSON failed: %v\n%s", err, listsJSON)
	}
	if listsResp.InboxCount != 1 || len(listsResp.Lists) != 3 {
		t.Fatalf("unexpected listsResp: %+v", listsResp)
	}
	foundArchived := false
	for _, l := range listsResp.Lists {
		if l.ID == archivedList.ID && l.Archived {
			foundArchived = true
		}
		if l.ID == workList.ID && l.ActiveCount != 52 {
			t.Fatalf("workList activeCount = %d, want 52", l.ActiveCount)
		}
	}
	if !foundArchived {
		t.Fatalf("expected archived list flagged archived=true in %+v", listsResp.Lists)
	}

	// Text output marks [archived].
	code, listsText, errOut := execCLI(t, []string{"--db", dbPath, "lists"}, "", nil, cfgDir)
	if code != exitOK || !strings.Contains(listsText, "[archived]") || !strings.Contains(listsText, "工作") {
		t.Fatalf("tickgo lists text unexpected: code=%d out=%q err=%q", code, listsText, errOut)
	}

	// Empty-lists DB must serialize "lists": [] (never null).
	emptyPath := filepath.Join(t.TempDir(), "empty-lists.db")
	stEmpty, err := store.Open(context.Background(), emptyPath)
	if err != nil {
		t.Fatal(err)
	}
	_ = stEmpty.Close()
	code, emptyJSON, errOut := execCLI(t, []string{"--db", emptyPath, "lists", "--json"}, "", nil, cfgDir)
	if code != exitOK || !strings.Contains(emptyJSON, `"lists": []`) {
		t.Fatalf("expected empty lists array [], got code=%d out=%q err=%q", code, emptyJSON, errOut)
	}

	// 2. tasks list --list <work> --include-completed --limit 0 --fields with new timestamp fields returns all 55.
	code, tasksOut, errOut := execCLI(t, []string{
		"--db", dbPath, "--tz", "UTC", "tasks", "list",
		"--list", workList.ID, "--include-completed", "--limit", "0", "--json",
		"--fields", "id,title,status,dueAtMs,completedAtMs,createdAtMs,updatedAtMs,dueTz,notes",
	}, "", nil, cfgDir)
	if code != exitOK {
		t.Fatalf("tasks list --limit 0 --fields failed: code=%d err=%s", code, errOut)
	}
	var projected []map[string]any
	if err := json.Unmarshal([]byte(tasksOut), &projected); err != nil {
		t.Fatalf("decode projected tasks failed: %v", err)
	}
	if len(projected) != 55 {
		t.Fatalf("expected all 55 work tasks with --limit 0, got %d", len(projected))
	}
	for _, key := range []string{"dueAtMs", "completedAtMs", "createdAtMs", "updatedAtMs", "dueTz"} {
		if _, ok := projected[0][key]; !ok {
			t.Fatalf("projected row missing key %q: %+v", key, projected[0])
		}
	}

	// 3. review --list <work> isolates completed tasks from personal list (both JSON and text output).
	code, revOut, errOut := execCLI(t, []string{"--db", dbPath, "--tz", "UTC", "review", "--list", workList.ID, "--json"}, "", nil, cfgDir)
	if code != exitOK {
		t.Fatalf("review --list failed: code=%d err=%s", code, errOut)
	}
	if !strings.Contains(revOut, `"工作已完成"`) || strings.Contains(revOut, `"个人已完成"`) {
		t.Fatalf("review --list leaked personal tasks: %s", revOut)
	}
	code, revTextOut, errOut := execCLI(t, []string{"--db", dbPath, "--tz", "UTC", "review", "--list", workList.ID}, "", nil, cfgDir)
	if code != exitOK {
		t.Fatalf("review --list text failed: code=%d err=%s", code, errOut)
	}
	if !strings.Contains(revTextOut, "list=工作") || !strings.Contains(revTextOut, "Completed: 2 tasks") {
		t.Fatalf("review --list text output unexpected: %s", revTextOut)
	}

	// 4. Read-only zero-create on missing DB path for lists and review --list.
	missingPath := filepath.Join(t.TempDir(), "does-not-exist.db")
	for _, args := range [][]string{
		{"--db", missingPath, "lists"},
		{"--db", missingPath, "review", "--list", workList.ID},
	} {
		code, _, _ := execCLI(t, args, "", nil, cfgDir)
		if code == exitOK {
			t.Fatalf("expected non-zero exit for missing DB on %v", args)
		}
		if _, statErr := os.Stat(missingPath); !os.IsNotExist(statErr) {
			t.Fatalf("read-only command %v created missing DB file", args)
		}
	}
}

func TestDoctorAndExportUseInjectedVersionWithoutCreatingDB(t *testing.T) {
	orig := Version
	Version = "0.2.0-test"
	t.Cleanup(func() { Version = orig })

	cfgDir := t.TempDir()
	missingDB := filepath.Join(t.TempDir(), "missing-version-check.db")

	code, out, errOut := execCLI(t, []string{"--db", missingDB, "doctor", "--json"}, "", nil, cfgDir)
	if code != exitOK {
		t.Fatalf("doctor failed: code=%d err=%s", code, errOut)
	}
	if _, err := os.Stat(missingDB); !os.IsNotExist(err) {
		t.Fatalf("doctor unexpectedly created missing DB %s", missingDB)
	}
	var report struct {
		Version           string `json:"version"`
		SQLiteDriverReady bool   `json:"sqliteDriverReady"`
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("decode doctor JSON: %v (out=%s)", err, out)
	}
	if report.Version != "0.2.0-test" || !report.SQLiteDriverReady {
		t.Fatalf("unexpected doctor report: %+v", report)
	}

	// Verify export snapshot also stamps injected Version into appVersion.
	dbPath := filepath.Join(t.TempDir(), "export-ver.db")
	st, err := store.Open(context.Background(), dbPath)
	if err != nil {
		t.Fatal(err)
	}
	_ = st.Close()

	code, expOut, errOut := execCLI(t, []string{"--db", dbPath, "export"}, "", nil, cfgDir)
	if code != exitOK {
		t.Fatalf("export failed: code=%d err=%s", code, errOut)
	}
	if !strings.Contains(expOut, `"appVersion": "0.2.0-test"`) {
		t.Fatalf("export JSON did not stamp injected Version: %s", expOut)
	}
}

func TestCLIGlobalFlagsAnywhereBeforeDoubleDash(t *testing.T) {
	cfgDir := t.TempDir()
	devDir := filepath.Join(cfgDir, "TickGo Dev")
	if err := os.MkdirAll(devDir, 0o755); err != nil {
		t.Fatal(err)
	}
	devDB := filepath.Join(devDir, "tickgo.db")
	prodDB := filepath.Join(cfgDir, "TickGo", "tickgo.db")

	st, err := store.Open(context.Background(), devDB)
	if err != nil {
		t.Fatal(err)
	}
	devTask, err := st.CreateTask(context.Background(), "Dev global flag task")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.ApplyActionBatch(context.Background(), store.ActionBatchInput{
		Source:  "cli",
		Summary: "dev seed batch",
		Ops:     []store.ActionOp{{Op: store.OpQuickAdd, RawText: "Dev batch task"}},
	}); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()

	// 1. Trailing global flags on read-only & export & doctor commands read dev DB without creating prod DB.
	code, out, errOut := execCLI(t, []string{"context", "--dev", "--json"}, "", nil, cfgDir)
	if code != exitOK || !strings.Contains(out, "Dev global flag task") {
		t.Fatalf("context --dev --json failed: code=%d out=%s err=%s", code, out, errOut)
	}
	code, out, errOut = execCLI(t, []string{"export", "--dev"}, "", nil, cfgDir)
	if code != exitOK || !strings.Contains(out, "Dev global flag task") {
		t.Fatalf("export --dev failed: code=%d out=%s err=%s", code, out, errOut)
	}
	code, out, errOut = execCLI(t, []string{"tasks", "list", "--view", "all", "--dev", "--json"}, "", nil, cfgDir)
	if code != exitOK || !strings.Contains(out, "Dev global flag task") {
		t.Fatalf("tasks list --dev failed: code=%d out=%s err=%s", code, out, errOut)
	}
	code, out, errOut = execCLI(t, []string{"doctor", "--dev", "--tz", "Asia/Tokyo", "--json"}, "", nil, cfgDir)
	if code != exitOK || !strings.Contains(out, `"--dev"`) || !strings.Contains(out, `"Asia/Tokyo"`) {
		t.Fatalf("doctor --dev --tz failed: code=%d out=%s err=%s", code, out, errOut)
	}
	if _, err := os.Stat(prodDB); !os.IsNotExist(err) {
		t.Fatalf("trailing --dev commands must not create prodDB")
	}

	// 2. Intermediate global flags in two-level commands (tasks, batch) and --help preservation.
	code, out, errOut = execCLI(t, []string{"tasks", "--dev", "list", "--view", "all", "--json"}, "", nil, cfgDir)
	if code != exitOK || !strings.Contains(out, "Dev global flag task") {
		t.Fatalf("tasks --dev list failed: code=%d out=%s err=%s", code, out, errOut)
	}
	code, out, errOut = execCLI(t, []string{"batch", "--dev", "history", "--json"}, "", nil, cfgDir)
	if code != exitOK || !strings.Contains(out, "dev seed batch") {
		t.Fatalf("batch --dev history failed: code=%d out=%s err=%s", code, out, errOut)
	}
	for _, helpArgs := range [][]string{
		{"tasks", "--dev", "--help"},
		{"tasks", "--dev", "-h"},
		{"batch", "--dev", "--help"},
		{"batch", "--dev", "-h"},
	} {
		code, hOut, hErr := execCLI(t, helpArgs, "", nil, cfgDir)
		if code != exitOK || !strings.Contains(hOut, "Usage:") || !strings.Contains(hOut, "before or after subcommands") || hErr != "" {
			t.Fatalf("tickgo %v: code=%d out=%q err=%q, want help with global flag placement note", helpArgs, code, hOut, hErr)
		}
	}
	for _, listHelp := range [][]string{
		{"context", "--help"},
		{"tasks", "list", "--help"},
		{"tasks", "update", "--help"},
		{"add", "--help"},
		{"review", "--help"},
	} {
		code, hOut, hErr := execCLI(t, listHelp, "", nil, cfgDir)
		if code != exitOK || !strings.Contains(hOut, "--list <id|name>") || !strings.Contains(hOut, "ambiguous_list_name") || hErr != "" {
			t.Fatalf("tickgo %v: missing --list <id|name> or ambiguous_list_name in help: code=%d out=%q err=%q", listHelp, code, hOut, hErr)
		}
	}
	for _, badGroup := range [][]string{
		{"tasks", "--dev"},
		{"batch", "--dev"},
		{"tasks", "--unknown", "list"},
	} {
		code, _, errOut := execCLI(t, badGroup, "", nil, cfgDir)
		if code != exitUsage {
			t.Fatalf("tickgo %v: code=%d err=%q, want exitUsage", badGroup, code, errOut)
		}
	}

	// 3. Split mutual-exclusion conflicts across before/after subcommand must fail with invalid_db_flags (exit 2).
	otherDB := filepath.Join(t.TempDir(), "other.db")
	conflictCases := []struct {
		args     []string
		wantJSON bool
	}{
		{[]string{"--dev", "context", "--db", otherDB}, false},
		{[]string{"--dev", "context", "--db", otherDB, "--json"}, true},
		{[]string{"--dev", "context", "--json", "--db", otherDB}, true},
		{[]string{"--db", otherDB, "context", "--data-dir", t.TempDir()}, false},
		{[]string{"tasks", "--dev", "list", "--db", otherDB, "--json"}, true},
	}
	for _, tc := range conflictCases {
		code, _, errOut := execCLI(t, tc.args, "", nil, cfgDir)
		if code != exitUsage || !strings.Contains(errOut, "invalid_db_flags") {
			t.Fatalf("conflict %v: code=%d err=%q, want exitUsage invalid_db_flags", tc.args, code, errOut)
		}
		if gotJSON := isJSONErrorOutput(errOut); gotJSON != tc.wantJSON {
			t.Fatalf("conflict %v: jsonErr=%v want %v (stderr=%q)", tc.args, gotJSON, tc.wantJSON, errOut)
		}
	}
	if _, err := os.Stat(otherDB); !os.IsNotExist(err) {
		t.Fatalf("conflicting DB flags must not create %s", otherDB)
	}

	// 4. Zero-DB-creation guardrails remain intact with trailing --dev=false / --init=false.
	code, _, errOut = execCLI(t, []string{"context", "--dev=false"}, "", nil, cfgDir)
	if code != exitNotFound || !strings.Contains(errOut, "db_not_found") {
		t.Fatalf("context --dev=false: code=%d err=%q, want exitNotFound db_not_found", code, errOut)
	}
	code, _, errOut = execCLI(t, []string{"tasks", "update", devTask.ID, "--title", "x", "--dev=false"}, "", nil, cfgDir)
	if code != exitNotFound || !strings.Contains(errOut, "db_not_found") {
		t.Fatalf("tasks update --dev=false: code=%d err=%q, want exitNotFound db_not_found", code, errOut)
	}
	code, _, errOut = execCLI(t, []string{"add", "Blocked prod task", "--init=false"}, "", nil, cfgDir)
	if code != exitUsage || !strings.Contains(errOut, "dev_db_exists_hint") {
		t.Fatalf("add --init=false: code=%d err=%q, want exitUsage dev_db_exists_hint", code, errOut)
	}
	if _, err := os.Stat(prodDB); !os.IsNotExist(err) {
		t.Fatalf("guardrail commands must not create prodDB")
	}

	// 5. Subcommand value args like "--title --dev" must NOT be misparsed as global --dev.
	explicitDB := filepath.Join(t.TempDir(), "explicit.db")
	stExp, err := store.Open(context.Background(), explicitDB)
	if err != nil {
		t.Fatal(err)
	}
	expTask, err := stExp.CreateTask(context.Background(), "Original")
	if err != nil {
		t.Fatal(err)
	}
	_ = stExp.Close()

	code, _, errOut = execCLI(t, []string{"--db", explicitDB, "tasks", "update", expTask.ID, "--title", "--dev", "--json"}, "", nil, cfgDir)
	if code != exitOK {
		t.Fatalf("tasks update --title --dev failed: code=%d err=%q", code, errOut)
	}
	stExpCheck, err := store.OpenReadOnly(context.Background(), explicitDB)
	if err != nil {
		t.Fatal(err)
	}
	updatedExp, err := stExpCheck.GetTaskDetail(context.Background(), expTask.ID)
	_ = stExpCheck.Close()
	if err != nil || updatedExp.Title != "--dev" {
		t.Fatalf("expected title '--dev' in explicitDB, got %+v (err=%v)", updatedExp, err)
	}

	// And --db --json --unknown must NOT mistake --json value of --db as JSON error flag.
	code, _, errOut = execCLI(t, []string{"context", "--db", "--json", "--unknown"}, "", nil, cfgDir)
	if code != exitUsage || isJSONErrorOutput(errOut) {
		t.Fatalf("context --db --json --unknown: code=%d err=%q, want plain exitUsage", code, errOut)
	}

	// 6. "--" passthrough stays intact both before and after trailing global flags.
	for _, args := range [][]string{
		{"--dev", "add", "--json", "--", "修复 --tz 问题"},
		{"add", "--dev", "--json", "--", "修复 --tz 问题2"},
	} {
		code, addOut, addErr := execCLI(t, args, "", nil, cfgDir)
		if code != exitOK {
			t.Fatalf("add %v failed: code=%d err=%q", args, code, addErr)
		}
		var res store.BatchResult
		if err := json.Unmarshal([]byte(addOut), &res); err != nil || len(res.Effects) != 1 {
			t.Fatalf("decode add %v output: %v (%s)", args, err, addOut)
		}
		stCheck, err := store.OpenReadOnly(context.Background(), devDB)
		if err != nil {
			t.Fatal(err)
		}
		d, err := stCheck.GetTaskDetail(context.Background(), res.Effects[0].TargetID)
		_ = stCheck.Close()
		wantTitle := args[len(args)-1]
		if err != nil || d.Title != wantTitle {
			t.Fatalf("add %v saved title=%q, want %q (err=%v)", args, d.Title, wantTitle, err)
		}
	}
	// "--dev" after "--" must stay literal in title and NOT trigger conflict with --db.
	code, addOut, addErr := execCLI(t, []string{"--db", explicitDB, "add", "--json", "--", "--dev", "--tz", "UTC"}, "", nil, cfgDir)
	if code != exitOK || !strings.Contains(addOut, "--dev --tz UTC") {
		t.Fatalf("add -- --dev --tz UTC failed: code=%d out=%s err=%q", code, addOut, addErr)
	}
}

func TestCLIListResolutionByIDAndCaseInsensitiveName(t *testing.T) {
	cfgDir := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "list-resolve.db")

	st, err := store.Open(context.Background(), dbPath)
	if err != nil {
		t.Fatal(err)
	}
	listA, err := st.CreateList(context.Background(), store.ListInput{Name: "Alpha"})
	if err != nil {
		t.Fatal(err)
	}
	// List B's name literally equals List A's ID to verify exact ID precedence.
	listB, err := st.CreateList(context.Background(), store.ListInput{Name: listA.ID})
	if err != nil {
		t.Fatal(err)
	}
	workList, err := st.CreateList(context.Background(), store.ListInput{Name: "WorkSpace"})
	if err != nil {
		t.Fatal(err)
	}
	personalList, err := st.CreateList(context.Background(), store.ListInput{Name: "Personal"})
	if err != nil {
		t.Fatal(err)
	}
	dup1, err := st.CreateList(context.Background(), store.ListInput{Name: "Sprint"})
	if err != nil {
		t.Fatal(err)
	}
	dup2, err := st.CreateList(context.Background(), store.ListInput{Name: "sprint"})
	if err != nil {
		t.Fatal(err)
	}
	soloDeleted, err := st.CreateList(context.Background(), store.ListInput{Name: "Solo"})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteList(context.Background(), soloDeleted.ID); err != nil {
		t.Fatal(err)
	}
	soloActive, err := st.CreateList(context.Background(), store.ListInput{Name: "solo"})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := st.CreateTaskWithInput(context.Background(), store.TaskCreateInput{Title: "TaskInA", ListID: &listA.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateTaskWithInput(context.Background(), store.TaskCreateInput{Title: "TaskInB", ListID: &listB.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateTaskWithInput(context.Background(), store.TaskCreateInput{Title: "WS Todo", ListID: &workList.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateTaskWithInput(context.Background(), store.TaskCreateInput{Title: "SoloTask", ListID: &soloActive.ID}); err != nil {
		t.Fatal(err)
	}
	inboxTask, err := st.CreateTask(context.Background(), "Inbox Movable")
	if err != nil {
		t.Fatal(err)
	}
	doneStatus := domain.StatusDone
	wsDoneTitle := "WS Done"
	persDoneTitle := "Personal Done"
	if _, err := st.ApplyActionBatch(context.Background(), store.ActionBatchInput{
		Summary:  "seed done",
		Timezone: "UTC",
		Ops: []store.ActionOp{
			{Op: store.OpCreateTask, Title: &wsDoneTitle, ListID: &workList.ID, Status: &doneStatus},
			{Op: store.OpCreateTask, Title: &persDoneTitle, ListID: &personalList.ID, Status: &doneStatus},
		},
	}); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()

	// 1. Exact ID takes precedence over another list whose name equals that ID.
	code, out, errOut := execCLI(t, []string{"--db", dbPath, "tasks", "list", "--list", listA.ID, "--json"}, "", nil, cfgDir)
	if code != exitOK || !strings.Contains(out, "TaskInA") || strings.Contains(out, "TaskInB") {
		t.Fatalf("exact ID precedence failed: code=%d out=%s err=%s", code, out, errOut)
	}

	// 2. Case-insensitive unique name match across all 5 --list callers.
	code, out, errOut = execCLI(t, []string{"--db", dbPath, "tasks", "list", "--list", "workspace", "--json"}, "", nil, cfgDir)
	if code != exitOK || !strings.Contains(out, "WS Todo") || strings.Contains(out, "Inbox Movable") {
		t.Fatalf("tasks list by name failed: code=%d out=%s err=%s", code, out, errOut)
	}
	code, out, errOut = execCLI(t, []string{"--db", dbPath, "tasks", "list", "--view", "list", "--list", "WORKSPACE", "--json"}, "", nil, cfgDir)
	if code != exitOK || !strings.Contains(out, "WS Todo") || strings.Contains(out, "Inbox Movable") {
		t.Fatalf("tasks list --view list by name failed: code=%d out=%s err=%s", code, out, errOut)
	}
	code, out, errOut = execCLI(t, []string{"--db", dbPath, "context", "--list", "WORKSPACE", "--json"}, "", nil, cfgDir)
	if code != exitOK || !strings.Contains(out, "WS Todo") || strings.Contains(out, "Inbox Movable") {
		t.Fatalf("context by list name failed: code=%d out=%s err=%s", code, out, errOut)
	}
	code, out, errOut = execCLI(t, []string{"--db", dbPath, "--tz", "UTC", "review", "--list", "WORKSPACE", "--json"}, "", nil, cfgDir)
	if code != exitOK || !strings.Contains(out, "WS Done") || strings.Contains(out, "Personal Done") {
		t.Fatalf("review by list name failed: code=%d out=%s err=%s", code, out, errOut)
	}

	// add --list by name assigns canonical workList.ID.
	code, out, errOut = execCLI(t, []string{"--db", dbPath, "add", "--list", "workspace", "AddedByListName", "--json"}, "", nil, cfgDir)
	if code != exitOK {
		t.Fatalf("add by list name failed: code=%d out=%s err=%s", code, out, errOut)
	}
	var addRes store.BatchResult
	if err := json.Unmarshal([]byte(out), &addRes); err != nil || len(addRes.Effects) != 1 {
		t.Fatalf("decode add by name failed: %v (%s)", err, out)
	}

	// tasks update --list by name moves inboxTask into workList.ID.
	code, out, errOut = execCLI(t, []string{"--db", dbPath, "tasks", "update", inboxTask.ID, "--list", "WORKSPACE", "--json"}, "", nil, cfgDir)
	if code != exitOK {
		t.Fatalf("tasks update by list name failed: code=%d out=%s err=%s", code, out, errOut)
	}

	stVerify, err := store.OpenReadOnly(context.Background(), dbPath)
	if err != nil {
		t.Fatal(err)
	}
	addedDetail, err := stVerify.GetTaskDetail(context.Background(), addRes.Effects[0].TargetID)
	if err != nil || addedDetail.ListID == nil || *addedDetail.ListID != workList.ID {
		t.Fatalf("add by list name did not store canonical listID=%s: %+v (err=%v)", workList.ID, addedDetail, err)
	}
	movedDetail, err := stVerify.GetTaskDetail(context.Background(), inboxTask.ID)
	if err != nil || movedDetail.ListID == nil || *movedDetail.ListID != workList.ID {
		t.Fatalf("tasks update by list name did not store canonical listID=%s: %+v (err=%v)", workList.ID, movedDetail, err)
	}
	beforeStats, err := stVerify.Stats(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	_ = stVerify.Close()

	// 3. Soft-deleted list does not cause ambiguity.
	code, out, errOut = execCLI(t, []string{"--db", dbPath, "tasks", "list", "--list", "SOLO", "--json"}, "", nil, cfgDir)
	if code != exitOK || !strings.Contains(out, "SoloTask") {
		t.Fatalf("soft-deleted list should not block unique active match: code=%d out=%s err=%s", code, out, errOut)
	}

	// 4. Duplicate active list names fail with exitUsage (2), code=ambiguous_list_name, and ALL candidate IDs & names.
	ambigCmds := [][]string{
		{"--db", dbPath, "tasks", "list", "--list", "SPRINT", "--json"},
		{"--db", dbPath, "context", "--list", "sprint", "--json"},
		{"--db", dbPath, "review", "--list", "Sprint", "--json"},
		{"--db", dbPath, "add", "--list", "sprint", "ShouldNotCreate", "--json"},
		{"--db", dbPath, "tasks", "update", inboxTask.ID, "--list", "SPRINT", "--json"},
	}
	for _, argv := range ambigCmds {
		code, _, errOut := execCLI(t, argv, "", nil, cfgDir)
		if code != exitUsage {
			t.Fatalf("ambiguous %v: code=%d err=%q, want exitUsage (2)", argv, code, errOut)
		}
		var env struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(errOut), &env); err != nil {
			t.Fatalf("ambiguous %v invalid JSON error: %v (%q)", argv, err, errOut)
		}
		if env.Error.Code != "ambiguous_list_name" ||
			!strings.Contains(env.Error.Message, dup1.ID) || !strings.Contains(env.Error.Message, dup1.Name) ||
			!strings.Contains(env.Error.Message, dup2.ID) || !strings.Contains(env.Error.Message, dup2.Name) {
			t.Fatalf("ambiguous %v unexpected error payload: %+v", argv, env.Error)
		}
	}

	// 5. Unknown list name fails with exitNotFound (4), code=not_found, and lists hint.
	missingListCmds := [][]string{
		{"--db", dbPath, "tasks", "list", "--list", "NoSuchList", "--json"},
		{"--db", dbPath, "context", "--list", "NoSuchList", "--json"},
		{"--db", dbPath, "review", "--list", "NoSuchList", "--json"},
		{"--db", dbPath, "add", "--list", "NoSuchList", "ShouldNotCreate", "--json"},
		{"--db", dbPath, "tasks", "update", inboxTask.ID, "--list", "NoSuchList", "--json"},
	}
	for _, argv := range missingListCmds {
		code, _, errOut := execCLI(t, argv, "", nil, cfgDir)
		if code != exitNotFound {
			t.Fatalf("missing list %v: code=%d err=%q, want exitNotFound (4)", argv, code, errOut)
		}
		var env struct {
			Error struct {
				Code string `json:"code"`
				Hint string `json:"hint"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(errOut), &env); err != nil || env.Error.Code != "not_found" || !strings.Contains(env.Error.Hint, "tickgo lists") {
			t.Fatalf("missing list %v unexpected error payload: %q (err=%v)", argv, errOut, err)
		}
	}

	// Failed add/update with ambiguous or missing list must not mutate DB.
	stAfter, err := store.OpenReadOnly(context.Background(), dbPath)
	if err != nil {
		t.Fatal(err)
	}
	afterStats, err := stAfter.Stats(context.Background())
	_ = stAfter.Close()
	if err != nil || afterStats != beforeStats {
		t.Fatalf("failed list-resolution commands mutated DB: %+v -> %+v", beforeStats, afterStats)
	}

	// 6. --clear-list combined with --list still fails with validation_error (exit 2), not not_found.
	code, _, errOut = execCLI(t, []string{"--db", dbPath, "tasks", "update", inboxTask.ID, "--clear-list", "--list", "NoSuchList", "--json"}, "", nil, cfgDir)
	if code != exitUsage || !strings.Contains(errOut, `"validation_error"`) {
		t.Fatalf("--clear-list + --list: code=%d err=%q, want exitUsage validation_error", code, errOut)
	}

	// 7. Missing DB guardrail takes precedence over missing list (returns db_not_found and creates zero DB).
	missingDB := filepath.Join(t.TempDir(), "missing-list-guard.db")
	for _, argv := range [][]string{
		{"--db", missingDB, "tasks", "list", "--list", "NoSuchList", "--json"},
		{"--db", missingDB, "context", "--list", "NoSuchList", "--json"},
		{"--db", missingDB, "review", "--list", "NoSuchList", "--json"},
		{"--db", missingDB, "tasks", "update", "any-task-id", "--list", "NoSuchList", "--json"},
	} {
		code, _, errOut := execCLI(t, argv, "", nil, cfgDir)
		if code != exitNotFound || !strings.Contains(errOut, `"db_not_found"`) {
			t.Fatalf("missing DB %v: code=%d err=%q, want exitNotFound db_not_found", argv, code, errOut)
		}
		if _, statErr := os.Stat(missingDB); !os.IsNotExist(statErr) {
			t.Fatalf("missing DB %v created %s unexpectedly", argv, missingDB)
		}
	}

	// 8. Combined trailing --dev + Chinese list name on dev DB works end-to-end.
	devDir := filepath.Join(cfgDir, "TickGo Dev")
	if err := os.MkdirAll(devDir, 0o755); err != nil {
		t.Fatal(err)
	}
	devDB := filepath.Join(devDir, "tickgo.db")
	stDev, err := store.Open(context.Background(), devDB)
	if err != nil {
		t.Fatal(err)
	}
	cnList, err := stDev.CreateList(context.Background(), store.ListInput{Name: "工作"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := stDev.CreateTaskWithInput(context.Background(), store.TaskCreateInput{Title: "开发库工作任务", ListID: &cnList.ID}); err != nil {
		t.Fatal(err)
	}
	_ = stDev.Close()

	code, out, errOut = execCLI(t, []string{"tasks", "list", "--dev", "--list", "工作", "--json"}, "", nil, cfgDir)
	if code != exitOK || !strings.Contains(out, "开发库工作任务") {
		t.Fatalf("tasks list --dev --list 工作 failed: code=%d out=%s err=%s", code, out, errOut)
	}
}
