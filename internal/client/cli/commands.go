package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/egoist/mygo/plugins/sqlite"
	"github.com/futuretea/tickgo/internal/client/analytics"
	"github.com/futuretea/tickgo/internal/client/mcp"
	"github.com/futuretea/tickgo/internal/client/store"
	"github.com/futuretea/tickgo/internal/domain"
)

func dispatchCommand(ctx context.Context, g globalOpts, args []string, env Env) error {
	switch args[0] {
	case "version":
		return cmdVersion(g, args[1:], env)
	case "context":
		return cmdContext(ctx, g, args[1:], env)
	case "lists":
		return cmdLists(ctx, g, args[1:], env)
	case "tags":
		return cmdTags(ctx, g, args[1:], env)
	case "tasks":
		return cmdTasks(ctx, g, args[1:], env)
	case "add":
		return cmdAdd(ctx, g, args[1:], env)
	case "batch":
		return cmdBatch(ctx, g, args[1:], env)
	case "review":
		return cmdReview(ctx, g, args[1:], env)
	case "export":
		return cmdExport(ctx, g, args[1:], env)
	case "import":
		return cmdImport(ctx, g, args[1:], env)
	case "mcp":
		return cmdMCP(ctx, g, args[1:], env)
	case "doctor":
		return cmdDoctor(ctx, g, args[1:], env)
	default:
		return &cliError{exitCode: exitUsage, code: "unknown_command", message: fmt.Sprintf("unknown command %q", args[0]), hint: "Run `tickgo --help` to list available commands."}
	}
}

func cmdContext(ctx context.Context, g globalOpts, args []string, env Env) error {
	fs := newFlagSet("context")
	days := fs.Int("days", 7, "upcoming days")
	listID := fs.String("list", "", "optional list ID or name")
	maxBucket := fs.Int("max-per-bucket", 30, "max items per bucket")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := parseFlagsNoArgs(fs, &g, args, env.Stdout); err != nil {
		return err
	}
	st, _, err := openReadOnlyDB(ctx, g, env)
	if err != nil {
		return err
	}
	defer st.Close()

	resolvedListID, err := resolveListID(ctx, st, *listID)
	if err != nil {
		return err
	}
	wsCtx, err := analytics.BuildWorkspaceContext(ctx, st, analytics.ContextOptions{
		Timezone:     g.tzFlag,
		HorizonDays:  *days,
		ListID:       resolvedListID,
		MaxPerBucket: *maxBucket,
	})
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(env.Stdout, wsCtx)
	}
	writeContextText(env.Stdout, wsCtx)
	return nil
}

func cmdTasks(ctx context.Context, g globalOpts, args []string, env Env) error {
	sub, rest, err := parseSubcommandGroup(&g, args, "tasks", "tasks requires a subcommand (list, view, done, or update)", "Run `tickgo tasks --help` for available subcommands.", env.Stdout)
	if err != nil {
		return err
	}
	switch sub {
	case "list":
		return cmdTasksList(ctx, g, rest, env)
	case "view":
		return cmdTasksView(ctx, g, rest, env)
	case "done":
		return cmdTasksDone(ctx, g, rest, env)
	case "update":
		return cmdTasksUpdate(ctx, g, rest, env)
	default:
		return &cliError{exitCode: exitUsage, code: "unknown_command", message: fmt.Sprintf("unknown tasks subcommand %q", sub)}
	}
}

func cmdTasksList(ctx context.Context, g globalOpts, args []string, env Env) error {
	fs := newFlagSet("tasks list")
	viewFlag := fs.String("view", "", "view: today|next7|inbox|all|completed|list|tag (defaults to all when --list/--tag/--query is set, else today)")
	listID := fs.String("list", "", "list ID or name")
	tagID := fs.String("tag", "", "tag ID")
	query := fs.String("query", "", "search query")
	includeCompleted := fs.Bool("include-completed", false, "include completed and wont_do archived tasks")
	offset := fs.Int("offset", 0, "number of matching tasks to skip before returning results")
	limit := fs.Int("limit", 50, "max tasks")
	asJSON := fs.Bool("json", false, "output JSON")
	fields := fs.String("fields", "", "comma-separated JSON field whitelist")
	if err := parseFlagsNoArgs(fs, &g, args, env.Stdout); err != nil {
		return err
	}
	if *fields != "" && !*asJSON {
		return &cliError{exitCode: exitUsage, code: "usage_error", message: "--fields requires --json"}
	}
	if *offset < 0 {
		return &cliError{exitCode: exitUsage, code: "invalid_offset", message: fmt.Sprintf("invalid offset %d (must be >= 0)", *offset)}
	}
	view, err := resolveTasksListView(*viewFlag, *listID, *tagID, *query)
	if err != nil {
		return err
	}
	st, _, err := openReadOnlyDB(ctx, g, env)
	if err != nil {
		return err
	}
	defer st.Close()

	resolvedListID, err := resolveListID(ctx, st, *listID)
	if err != nil {
		return err
	}
	tasks, err := st.QueryTasks(ctx, store.TaskFilter{
		View:             view,
		ListID:           resolvedListID,
		TagID:            *tagID,
		SearchQuery:      *query,
		IncludeCompleted: *includeCompleted,
		Timezone:         g.tzFlag,
	})
	if err != nil {
		return err
	}
	tasks, err = paginateTasks(tasks, *offset, *limit)
	if err != nil {
		return err
	}
	if *asJSON {
		if *fields != "" {
			projected, pErr := projectTaskFields(tasks, *fields, g.tzFlag)
			if pErr != nil {
				return pErr
			}
			return writeJSON(env.Stdout, projected)
		}
		return writeJSON(env.Stdout, tasks)
	}
	listNames, tagNames := loadTaskNameLookup(ctx, st)
	writeTasksText(env.Stdout, tasks, g.tzFlag, listNames, tagNames)
	return nil
}

func resolveTasksListView(rawView, listID, tagID, query string) (domain.SmartView, error) {
	trimmed := strings.TrimSpace(rawView)
	if trimmed != "" {
		v := domain.SmartView(trimmed)
		if !v.Valid() {
			return "", &cliError{
				exitCode: exitUsage,
				code:     "invalid_view",
				message:  fmt.Sprintf("invalid view %q", trimmed),
				hint:     "Allowed views: today, next7, inbox, all, completed, list, tag.",
			}
		}
		return v, nil
	}
	if strings.TrimSpace(listID) != "" || strings.TrimSpace(tagID) != "" || strings.TrimSpace(query) != "" {
		return domain.ViewAll, nil
	}
	return domain.ViewToday, nil
}

func cmdTasksView(ctx context.Context, g globalOpts, args []string, env Env) error {
	fs := newFlagSet("tasks view")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := parseFlags(fs, &g, args, env.Stdout); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return &cliError{exitCode: exitUsage, code: "usage_error", message: "tasks view requires exactly one <task-id>"}
	}
	st, _, err := openReadOnlyDB(ctx, g, env)
	if err != nil {
		return err
	}
	defer st.Close()

	detail, err := st.GetTaskDetail(ctx, fs.Arg(0))
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(env.Stdout, detail)
	}
	listNames, tagNames := loadTaskNameLookup(ctx, st)
	writeTaskDetailText(env.Stdout, detail, g.tzFlag, listNames, tagNames)
	return nil
}

func loadTaskNameLookup(ctx context.Context, st *store.Store) (map[string]string, map[string]string) {
	listNames := map[string]string{}
	tagNames := map[string]string{}
	if lists, err := st.ListLists(ctx); err == nil {
		for _, l := range lists {
			listNames[l.ID] = l.Name
		}
	}
	if tags, err := st.ListTags(ctx); err == nil {
		for _, t := range tags {
			tagNames[t.ID] = t.Name
		}
	}
	return listNames, tagNames
}

func cmdAdd(ctx context.Context, g globalOpts, args []string, env Env) error {
	fs := newFlagSet("add")
	listID := fs.String("list", "", "optional list ID or name")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := parseFlags(fs, &g, args, env.Stdout); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return &cliError{exitCode: exitUsage, code: "usage_error", message: "add requires <raw-text> or '-' to read from stdin"}
	}
	rawText := strings.Join(fs.Args(), " ")
	if fs.NArg() == 1 && fs.Arg(0) == "-" {
		data, err := readBoundedReader(env.Stdin, maxBatchInputBytes)
		if err != nil {
			return err
		}
		rawText = strings.TrimSpace(string(data))
	}
	st, _, err := openWritableDB(ctx, g, env)
	if err != nil {
		return err
	}
	defer st.Close()

	listPtr, err := resolveOptionalListID(ctx, st, *listID)
	if err != nil {
		return err
	}
	res, err := st.ApplyActionBatch(ctx, store.ActionBatchInput{
		Source:   "cli",
		Summary:  fmt.Sprintf("CLI add: %s", rawText),
		Timezone: g.tzFlag,
		Ops:      []store.ActionOp{{Op: store.OpQuickAdd, RawText: rawText, ListID: listPtr}},
	})
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(env.Stdout, res)
	}
	_, _ = fmt.Fprintf(env.Stdout, "Created task %s (batch %s): %s\n", res.Effects[0].TargetID, res.BatchID, res.Effects[0].Summary)
	return nil
}

func cmdBatch(ctx context.Context, g globalOpts, args []string, env Env) error {
	sub, rest, err := parseSubcommandGroup(&g, args, "batch", "batch requires a subcommand (preview, apply, history, undo)", "", env.Stdout)
	if err != nil {
		return err
	}
	switch sub {
	case "preview":
		return cmdBatchRun(ctx, g, rest, env, true)
	case "apply":
		return cmdBatchRun(ctx, g, rest, env, false)
	case "history":
		return cmdBatchHistory(ctx, g, rest, env)
	case "undo":
		return cmdBatchUndo(ctx, g, rest, env)
	default:
		return &cliError{exitCode: exitUsage, code: "unknown_command", message: fmt.Sprintf("unknown batch subcommand %q", sub)}
	}
}

func cmdBatchRun(ctx context.Context, g globalOpts, args []string, env Env, forceDryRun bool) error {
	fs := newFlagSet(batchRunCmdName(forceDryRun))
	filePath := fs.String("file", "", "path to batch JSON file")
	fromStdin := fs.Bool("stdin", false, "read batch JSON from stdin")
	dryRun := fs.Bool("dry-run", forceDryRun, "preview without writing")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := parseFlagsNoArgs(fs, &g, args, env.Stdout); err != nil {
		return err
	}
	batchIn, err := loadBatchInput(*filePath, *fromStdin, g.tzFlag, env.Stdin)
	if err != nil {
		return err
	}
	return executeBatchPlan(ctx, g, env, batchIn, forceDryRun || *dryRun, *asJSON)
}

func batchRunCmdName(forceDryRun bool) string {
	if forceDryRun {
		return "batch preview"
	}
	return "batch apply"
}

func loadBatchInput(filePath string, fromStdin bool, tzFlag string, stdin io.Reader) (store.ActionBatchInput, error) {
	if (filePath == "" && !fromStdin) || (filePath != "" && fromStdin) {
		return store.ActionBatchInput{}, &cliError{exitCode: exitUsage, code: "usage_error", message: "specify exactly one of --file <path> or --stdin"}
	}
	raw, err := readBatchInput(filePath, fromStdin, stdin)
	if err != nil {
		return store.ActionBatchInput{}, err
	}
	var batchIn store.ActionBatchInput
	if err := json.Unmarshal(raw, &batchIn); err != nil {
		return store.ActionBatchInput{}, &cliError{exitCode: exitUsage, code: "invalid_json", message: fmt.Sprintf("decode batch JSON: %v", err)}
	}
	batchIn.Source = "cli"
	if batchIn.Timezone == "" {
		batchIn.Timezone = tzFlag
	}
	return batchIn, nil
}

func executeBatchPlan(ctx context.Context, g globalOpts, env Env, batchIn store.ActionBatchInput, dryRun, asJSON bool) error {
	var (
		st  *store.Store
		err error
	)
	if dryRun {
		st, _, err = openExistingWritableDB(ctx, g, env)
	} else {
		st, _, err = openWritableDB(ctx, g, env)
	}
	if err != nil {
		return err
	}
	defer st.Close()

	var res store.BatchResult
	if dryRun {
		res, err = st.PreviewActionBatch(ctx, batchIn)
	} else {
		res, err = st.ApplyActionBatch(ctx, batchIn)
	}
	if err != nil {
		return err
	}
	if asJSON {
		return writeJSON(env.Stdout, res)
	}
	writeBatchResultText(env.Stdout, res)
	return nil
}

func cmdBatchHistory(ctx context.Context, g globalOpts, args []string, env Env) error {
	fs := newFlagSet("batch history")
	limit := fs.Int("limit", 10, "max batches")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := parseFlagsNoArgs(fs, &g, args, env.Stdout); err != nil {
		return err
	}
	st, _, err := openReadOnlyDB(ctx, g, env)
	if err != nil {
		return err
	}
	defer st.Close()

	batches, err := st.ListActionBatches(ctx, *limit)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(env.Stdout, batches)
	}
	writeBatchesText(env.Stdout, batches)
	return nil
}

func cmdBatchUndo(ctx context.Context, g globalOpts, args []string, env Env) error {
	fs := newFlagSet("batch undo")
	force := fs.Bool("force", false, "override post-batch modification conflict checks")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := parseFlags(fs, &g, args, env.Stdout); err != nil {
		return err
	}
	if fs.NArg() > 1 {
		return &cliError{exitCode: exitUsage, code: "usage_error", message: "batch undo accepts at most one [batch-id]"}
	}
	batchID := ""
	if fs.NArg() == 1 {
		batchID = fs.Arg(0)
	}
	st, _, err := openExistingWritableDB(ctx, g, env)
	if err != nil {
		return err
	}
	defer st.Close()

	res, err := st.UndoActionBatch(ctx, batchID, *force)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(env.Stdout, res)
	}
	_, _ = fmt.Fprintf(env.Stdout, "Undone batch %s (restored=%d tasks, %d subtasks; deleted=%d tasks, %d subtasks, %d lists)\n",
		res.BatchID, len(res.RestoredTasks), len(res.RestoredSubtasks), len(res.DeletedTasks), len(res.DeletedSubtasks), len(res.DeletedLists))
	return nil
}

func cmdLists(ctx context.Context, g globalOpts, args []string, env Env) error {
	fs := newFlagSet("lists")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := parseFlagsNoArgs(fs, &g, args, env.Stdout); err != nil {
		return err
	}
	st, _, err := openReadOnlyDB(ctx, g, env)
	if err != nil {
		return err
	}
	defer st.Close()

	lists, err := st.ListLists(ctx)
	if err != nil {
		return err
	}
	counts, err := st.SidebarCounts(ctx, 0, g.tzFlag)
	if err != nil {
		return err
	}
	items := make([]cliListItem, 0, len(lists))
	for _, l := range lists {
		items = append(items, cliListItem{
			ID:          l.ID,
			Name:        l.Name,
			Color:       l.Color,
			Icon:        l.Icon,
			Archived:    l.Archived,
			ActiveCount: counts.ByList[l.ID],
		})
	}
	report := listsReport{
		InboxCount: counts.Inbox,
		Lists:      items,
	}
	if *asJSON {
		return writeJSON(env.Stdout, report)
	}
	writeListsText(env.Stdout, report)
	return nil
}

func cmdReview(ctx context.Context, g globalOpts, args []string, env Env) error {
	fs := newFlagSet("review")
	days := fs.Int("days", 7, "rolling review window in days")
	listID := fs.String("list", "", "optional list ID or name filter")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := parseFlagsNoArgs(fs, &g, args, env.Stdout); err != nil {
		return err
	}
	st, _, err := openReadOnlyDB(ctx, g, env)
	if err != nil {
		return err
	}
	defer st.Close()

	resolvedListID, err := resolveListID(ctx, st, *listID)
	if err != nil {
		return err
	}
	rev, err := analytics.BuildReviewSummary(ctx, st, analytics.ReviewOptions{
		Timezone: g.tzFlag,
		Days:     *days,
		ListID:   resolvedListID,
	})
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(env.Stdout, rev)
	}
	writeReviewText(env.Stdout, rev)
	return nil
}

func cmdMCP(ctx context.Context, g globalOpts, args []string, env Env) error {
	fs := newFlagSet("mcp")
	readOnly := fs.Bool("read-only", false, "run MCP server in read-only mode (requires existing DB, disables write tools)")
	if err := parseFlagsNoArgs(fs, &g, args, env.Stdout); err != nil {
		return err
	}
	var (
		st  *store.Store
		err error
	)
	if *readOnly {
		st, _, err = openReadOnlyDB(ctx, g, env)
	} else {
		st, _, err = openWritableDB(ctx, g, env)
	}
	if err != nil {
		return err
	}
	defer st.Close()
	return mcp.NewServer(st, Version).WithDefaultTimezone(g.tzFlag).WithReadOnly(*readOnly).Serve(ctx, env.Stdin, env.Stdout, env.Stderr)
}

func cmdDoctor(ctx context.Context, g globalOpts, args []string, env Env) error {
	fs := newFlagSet("doctor")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := parseFlagsNoArgs(fs, &g, args, env.Stdout); err != nil {
		return err
	}
	res, err := resolveDB(g, env)
	if err != nil {
		return err
	}
	report := doctorReport{
		Version:           Version,
		ResolvedDBPath:    res,
		SQLiteDriverReady: sqlite.Load() == nil,
		MCPConfigExample:  buildMCPConfigExample(g),
	}
	if loadErr := sqlite.Load(); loadErr != nil {
		report.SQLiteDriverError = loadErr.Error()
	}
	if res.Exists && report.SQLiteDriverReady {
		populateDoctorDBStats(ctx, res.Path, &report)
	}
	if *asJSON {
		return writeJSON(env.Stdout, report)
	}
	writeDoctorText(env.Stdout, report)
	return nil
}

func populateDoctorDBStats(ctx context.Context, path string, report *doctorReport) {
	st, err := store.OpenReadOnly(ctx, path)
	if err != nil {
		report.DBOpenError = err.Error()
		return
	}
	defer st.Close()
	if ver, err := st.SchemaVersion(ctx); err == nil {
		report.SchemaVersion = ver
	}
	if stats, err := st.Stats(ctx); err == nil {
		report.Stats = &stats
	}
}

func readBatchInput(filePath string, fromStdin bool, stdin io.Reader) ([]byte, error) {
	if fromStdin {
		return readBoundedReader(stdin, maxBatchInputBytes)
	}
	f, err := os.Open(filePath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, &cliError{exitCode: exitNotFound, code: "file_not_found", message: fmt.Sprintf("batch file not found: %s", filePath)}
		}
		return nil, err
	}
	defer f.Close()
	return readBoundedReader(f, maxBatchInputBytes)
}

func readBoundedReader(r io.Reader, maxBytes int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, &cliError{
			exitCode: exitUsage,
			code:     "input_too_large",
			message:  fmt.Sprintf("input exceeds maximum size of %d bytes", maxBytes),
		}
	}
	return data, nil
}
