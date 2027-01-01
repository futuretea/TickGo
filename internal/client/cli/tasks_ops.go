package cli

import (
	"context"
	"flag"
	"fmt"
	"strings"

	"github.com/futuretea/tickgo/internal/client/store"
	"github.com/futuretea/tickgo/internal/domain"
)

func cmdVersion(g globalOpts, args []string, env Env) error {
	fs := newFlagSet("version")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := parseFlagsNoArgs(fs, &g, args, env.Stdout); err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(env.Stdout, map[string]string{"version": Version})
	}
	_, _ = fmt.Fprintf(env.Stdout, "tickgo v%s\n", Version)
	return nil
}

func cmdTags(ctx context.Context, g globalOpts, args []string, env Env) error {
	fs := newFlagSet("tags")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := parseFlagsNoArgs(fs, &g, args, env.Stdout); err != nil {
		return err
	}
	st, _, err := openReadOnlyDB(ctx, g, env)
	if err != nil {
		return err
	}
	defer st.Close()

	tags, err := st.ListTags(ctx)
	if err != nil {
		return err
	}
	counts, err := st.SidebarCounts(ctx, 0, g.tzFlag)
	if err != nil {
		return err
	}
	items := make([]cliTagItem, 0, len(tags))
	for _, tg := range tags {
		items = append(items, cliTagItem{
			ID:          tg.ID,
			Name:        tg.Name,
			Color:       tg.Color,
			ActiveCount: counts.ByTag[tg.ID],
		})
	}
	report := tagsReport{Tags: items}
	if *asJSON {
		return writeJSON(env.Stdout, report)
	}
	writeTagsText(env.Stdout, report)
	return nil
}

func paginateTasks(tasks []store.TaskView, offset, limit int) ([]store.TaskView, error) {
	if offset < 0 {
		return nil, &cliError{
			exitCode: exitUsage,
			code:     "invalid_offset",
			message:  fmt.Sprintf("invalid offset %d (must be >= 0)", offset),
		}
	}
	start := min(offset, len(tasks))
	page := tasks[start:]
	if limit > 0 && len(page) > limit {
		page = page[:limit]
	}
	if page == nil {
		page = []store.TaskView{}
	}
	return page, nil
}

func cmdTasksDone(ctx context.Context, g globalOpts, args []string, env Env) error {
	fs := newFlagSet("tasks done")
	reopen := fs.Bool("reopen", false, "reopen task back to todo")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := parseFlags(fs, &g, args, env.Stdout); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return &cliError{exitCode: exitUsage, code: "usage_error", message: "tasks done requires exactly one <task-id>"}
	}
	taskID := strings.TrimSpace(fs.Arg(0))
	if taskID == "" {
		return &cliError{exitCode: exitUsage, code: "usage_error", message: "task-id cannot be empty"}
	}
	st, _, err := openExistingWritableDB(ctx, g, env)
	if err != nil {
		return err
	}
	defer st.Close()

	wantDone := !*reopen
	actionLabel := "Complete"
	if *reopen {
		actionLabel = "Reopen"
	}
	res, err := st.ApplyActionBatch(ctx, store.ActionBatchInput{
		Source:   "cli",
		Summary:  fmt.Sprintf("CLI %s task %s", strings.ToLower(actionLabel), taskID),
		Timezone: g.tzFlag,
		Ops:      []store.ActionOp{{Op: store.OpCompleteTask, TaskID: taskID, Done: &wantDone}},
	})
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(env.Stdout, res)
	}
	writeTaskDoneText(env.Stdout, res, wantDone)
	return nil
}

type taskUpdateFlagValues struct {
	title          string
	notes          string
	appendNotes    string
	priority       int
	status         string
	listID         string
	clearList      bool
	due            string
	clearDue       bool
	start          string
	duration       int
	clearTimeBlock bool
	remind         string
	clearRemind    bool
	recurrence     string
	tags           string
	tagIDs         string
	clearTags      bool
	asJSON         bool
}

func bindTaskUpdateFlags(fs *flag.FlagSet) *taskUpdateFlagValues {
	v := &taskUpdateFlagValues{}
	fs.StringVar(&v.title, "title", "", "new task title")
	fs.StringVar(&v.notes, "notes", "", "replace task notes (pass empty string to clear)")
	fs.StringVar(&v.appendNotes, "append-notes", "", "append text to existing task notes")
	fs.IntVar(&v.priority, "priority", 0, "task priority (0=none, 1=low, 2=medium, 3=high)")
	fs.StringVar(&v.status, "status", "", "task status (todo|wont_do; use 'tasks done' to complete)")
	fs.StringVar(&v.listID, "list", "", "target custom list ID or name")
	fs.BoolVar(&v.clearList, "clear-list", false, "move task back to Inbox")
	fs.StringVar(&v.due, "due", "", "due date (YYYY-MM-DD or YYYY-MM-DD HH:MM)")
	fs.BoolVar(&v.clearDue, "clear-due", false, "clear due date and time block")
	fs.StringVar(&v.start, "start", "", "time-block start (YYYY-MM-DD HH:MM)")
	fs.IntVar(&v.duration, "duration", 0, "time-block duration in minutes (15-720)")
	fs.BoolVar(&v.clearTimeBlock, "clear-time-block", false, "clear time block without clearing due date")
	fs.StringVar(&v.remind, "remind", "", "reminder timestamp (YYYY-MM-DD HH:MM)")
	fs.BoolVar(&v.clearRemind, "clear-remind", false, "clear reminder")
	fs.StringVar(&v.recurrence, "recurrence", "", "recurrence rule JSON (pass empty string to clear)")
	fs.StringVar(&v.tags, "tags", "", "comma-separated tag names (replaces existing tags; unknown names auto-created)")
	fs.StringVar(&v.tagIDs, "tag-ids", "", "comma-separated tag IDs (replaces existing tags)")
	fs.BoolVar(&v.clearTags, "clear-tags", false, "clear all assigned tags")
	fs.BoolVar(&v.asJSON, "json", false, "output JSON")
	return v
}

func cmdTasksUpdate(ctx context.Context, g globalOpts, args []string, env Env) error {
	fs := newFlagSet("tasks update")
	vals := bindTaskUpdateFlags(fs)
	if err := parseFlags(fs, &g, args, env.Stdout); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return &cliError{exitCode: exitUsage, code: "usage_error", message: "tasks update requires exactly one <task-id>"}
	}
	taskID := strings.TrimSpace(fs.Arg(0))
	if taskID == "" {
		return &cliError{exitCode: exitUsage, code: "usage_error", message: "task-id cannot be empty"}
	}

	visited := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { visited[f.Name] = true })

	op, err := buildTaskUpdateOp(taskID, vals, visited)
	if err != nil {
		return err
	}
	st, _, err := openExistingWritableDB(ctx, g, env)
	if err != nil {
		return err
	}
	defer st.Close()

	if !op.ClearList && op.ListID != nil && strings.TrimSpace(*op.ListID) != "" {
		resolved, err := resolveListID(ctx, st, *op.ListID)
		if err != nil {
			return err
		}
		op.ListID = &resolved
	}

	res, err := st.ApplyActionBatch(ctx, store.ActionBatchInput{
		Source:   "cli",
		Summary:  fmt.Sprintf("CLI update task %s", taskID),
		Timezone: g.tzFlag,
		Ops:      []store.ActionOp{op},
	})
	if err != nil {
		return err
	}
	if vals.asJSON {
		return writeJSON(env.Stdout, res)
	}
	_, _ = fmt.Fprintf(env.Stdout, "Updated task %s (batch %s): %s\n", res.Effects[0].TargetID, res.BatchID, res.Effects[0].Summary)
	return nil
}

func buildTaskUpdateOp(taskID string, v *taskUpdateFlagValues, visited map[string]bool) (store.ActionOp, error) {
	op := store.ActionOp{Op: store.OpUpdateTask, TaskID: taskID}
	changed := applyUpdateBasicFields(&op, v, visited)
	changed = applyUpdateScheduleFields(&op, v, visited) || changed
	tagChanged, err := applyUpdateTagFields(&op, v, visited)
	if err != nil {
		return store.ActionOp{}, err
	}
	if !changed && !tagChanged {
		return store.ActionOp{}, &cliError{
			exitCode: exitUsage,
			code:     "usage_error",
			message:  "tasks update requires at least one modification flag",
			hint:     "Run `tickgo tasks update --help` to see supported fields.",
		}
	}
	return op, nil
}

func applyUpdateBasicFields(op *store.ActionOp, v *taskUpdateFlagValues, visited map[string]bool) bool {
	changed := false
	if visited["title"] {
		val := v.title
		op.Title = &val
		changed = true
	}
	if visited["notes"] {
		val := v.notes
		op.Notes = &val
		changed = true
	}
	if visited["append-notes"] {
		val := v.appendNotes
		op.AppendNotes = &val
		changed = true
	}
	if visited["priority"] {
		p := domain.Priority(v.priority)
		op.Priority = &p
		changed = true
	}
	if visited["status"] {
		st := domain.TaskStatus(strings.TrimSpace(v.status))
		op.Status = &st
		changed = true
	}
	if visited["list"] {
		val := v.listID
		op.ListID = &val
		changed = true
	}
	if visited["clear-list"] && v.clearList {
		op.ClearList = true
		changed = true
	}
	return changed
}

func applyUpdateScheduleFields(op *store.ActionOp, v *taskUpdateFlagValues, visited map[string]bool) bool {
	changed := false
	if visited["due"] {
		val := v.due
		op.DueDate = &val
		changed = true
	}
	if visited["clear-due"] && v.clearDue {
		op.ClearDue = true
		changed = true
	}
	if visited["start"] {
		val := v.start
		op.StartDate = &val
		changed = true
	}
	if visited["duration"] {
		d := v.duration
		op.DurationMin = &d
		changed = true
	}
	if visited["clear-time-block"] && v.clearTimeBlock {
		op.ClearTimeBlock = true
		changed = true
	}
	if visited["remind"] {
		val := v.remind
		op.RemindDate = &val
		changed = true
	}
	if visited["clear-remind"] && v.clearRemind {
		op.ClearRemind = true
		changed = true
	}
	if visited["recurrence"] {
		val := v.recurrence
		op.RecurrenceRule = &val
		changed = true
	}
	return changed
}

func applyUpdateTagFields(op *store.ActionOp, v *taskUpdateFlagValues, visited map[string]bool) (bool, error) {
	changed := false
	if visited["tags"] {
		names := splitCSVFlag(v.tags)
		if len(names) == 0 {
			return false, &cliError{
				exitCode: exitUsage,
				code:     "usage_error",
				message:  "--tags cannot be empty",
				hint:     "Pass comma-separated tag names or use --clear-tags to remove all tags.",
			}
		}
		op.SetTagNames = names
		changed = true
	}
	if visited["tag-ids"] {
		ids := splitCSVFlag(v.tagIDs)
		if len(ids) == 0 {
			return false, &cliError{
				exitCode: exitUsage,
				code:     "usage_error",
				message:  "--tag-ids cannot be empty",
				hint:     "Pass comma-separated tag IDs or use --clear-tags to remove all tags.",
			}
		}
		op.SetTagIDs = ids
		changed = true
	}
	if visited["clear-tags"] && v.clearTags {
		op.ClearTags = true
		changed = true
	}
	return changed, nil
}

func splitCSVFlag(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
