package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/futuretea/tickgo/internal/client/analytics"
	"github.com/futuretea/tickgo/internal/client/store"
	"github.com/futuretea/tickgo/internal/domain"
)

type cliListItem struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Color       string `json:"color"`
	Icon        string `json:"icon"`
	Archived    bool   `json:"archived"`
	ActiveCount int64  `json:"activeCount"`
}

type listsReport struct {
	InboxCount int64         `json:"inboxCount"`
	Lists      []cliListItem `json:"lists"`
}

type cliTagItem struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Color       string `json:"color"`
	ActiveCount int64  `json:"activeCount"`
}

type tagsReport struct {
	Tags []cliTagItem `json:"tags"`
}

type doctorReport struct {
	Version           string         `json:"version"`
	ResolvedDBPath    ResolvedDBPath `json:"db"`
	SQLiteDriverReady bool           `json:"sqliteDriverReady"`
	SQLiteDriverError string         `json:"sqliteDriverError,omitempty"`
	DBOpenError       string         `json:"dbOpenError,omitempty"`
	SchemaVersion     int64          `json:"schemaVersion,omitempty"`
	Stats             *store.Stats   `json:"stats,omitempty"`
	MCPConfigExample  map[string]any `json:"mcpConfigExample"`
}

func buildMCPConfigExample(g globalOpts) map[string]any {
	args := []string{}
	if g.devFlag {
		args = append(args, "--dev")
	} else if g.dbFlag != "" {
		args = append(args, "--db", g.dbFlag)
	} else if g.dataDirFlag != "" {
		args = append(args, "--data-dir", g.dataDirFlag)
	}
	if tz := strings.TrimSpace(g.tzFlag); tz != "" {
		args = append(args, "--tz", tz)
	}
	args = append(args, "mcp")
	return map[string]any{
		"command": "tickgo",
		"args":    args,
	}
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func writeCLIError(w io.Writer, asJSON bool, ce *cliError) {
	if asJSON {
		errObj := map[string]any{
			"code":    ce.code,
			"message": ce.message,
			"hint":    ce.hint,
		}
		if ce.batchID != "" {
			errObj["batchId"] = ce.batchID
		}
		if len(ce.conflicts) > 0 {
			errObj["conflicts"] = ce.conflicts
		}
		payload := map[string]any{"error": errObj}
		_ = json.NewEncoder(w).Encode(payload)
		return
	}
	_, _ = fmt.Fprintf(w, "Error [%s]: %s\n", ce.code, ce.message)
	if ce.hint != "" {
		_, _ = fmt.Fprintf(w, "Hint: %s\n", ce.hint)
	}
}

func printRootUsage(w io.Writer) {
	_, _ = fmt.Fprint(w, `tickgo - Local-first CLI & stdio MCP server for TickGo

Usage:
  tickgo [--db <path> | --data-dir <dir> | --dev] [--init] [--tz <IANA>] <command>
  tickgo <command> [command flags] [--db <path> | --data-dir <dir> | --dev] [--init] [--tz <IANA>]
  tickgo --version | -v

Global flags are accepted before or after subcommands (anywhere before '--').

Commands:
  version       Show CLI/MCP build version (--json)
  context       Show bounded workspace overview (overdue, today, unscheduled, upcoming load)
  lists         List custom lists with IDs, archived flags, and active task counts
  tags          List active tags with IDs, colors, and active task counts
  tasks list    List or search tasks (--view, --query, --list, --tag, --offset, --limit, --json, --fields)
  tasks view    View full details and subtasks of a single task
  tasks done    Complete or reopen a task (--reopen, --json)
  tasks update  Update task fields atomically (--title, --priority, --due, --tags, ..., --json)
  add           Quick-add a task using TickGo inline syntax (or '-' for stdin)
  batch preview Validate and dry-run a batch JSON plan without modifying SQLite
  batch apply   Atomically apply a reversible batch JSON plan (--dry-run supported)
  batch history List recent local AI/CLI batches
  batch undo    Undo the latest or specified batch (--force overrides conflicts)
  review        Summarize recent completions, focus time, and stalled todo signals (--days, --list)
  export        Export a portable credential-free JSON backup (--out, --force, --json)
  import        Import a JSON backup safely (--file <path> | --stdin, --overwrite, --json)
  mcp           Start JSON-RPC 2.0 stdio MCP server (--read-only)
  doctor        Check database path resolution, SQLite driver, and MCP config

Allowed --fields for tasks list --json:
  id,title,status,priority,quadrant,dueDate,dueAtMs,dueAllDay,dueTz,startAtMs,durationMin,timeBlock,remindAtMs,completedAtMs,createdAtMs,updatedAtMs,recurrenceRule,listId,tagIds,subtaskCount,subtaskDoneCount,notes

Run 'tickgo <command> --help' for command-specific flags.
`)
}

type taskFieldExtractor func(store.TaskView, *time.Location) any

var taskFieldExtractors = map[string]taskFieldExtractor{
	"id":       func(t store.TaskView, _ *time.Location) any { return t.ID },
	"title":    func(t store.TaskView, _ *time.Location) any { return t.Title },
	"status":   func(t store.TaskView, _ *time.Location) any { return t.Status },
	"priority": func(t store.TaskView, _ *time.Location) any { return t.Priority },
	"quadrant": func(t store.TaskView, _ *time.Location) any { return t.Priority.Quadrant() },
	"dueDate": func(t store.TaskView, loc *time.Location) any {
		if t.DueAtMs == nil {
			return ""
		}
		if t.DueAllDay {
			return time.UnixMilli(*t.DueAtMs).In(loc).Format("2006-01-02")
		}
		return time.UnixMilli(*t.DueAtMs).In(loc).Format("2006-01-02 15:04")
	},
	"dueAllDay":   func(t store.TaskView, _ *time.Location) any { return t.DueAllDay },
	"dueAtMs":     func(t store.TaskView, _ *time.Location) any { return t.DueAtMs },
	"dueTz":       func(t store.TaskView, _ *time.Location) any { return t.DueTZ },
	"startAtMs":   func(t store.TaskView, _ *time.Location) any { return t.StartAtMs },
	"durationMin": func(t store.TaskView, _ *time.Location) any { return t.DurationMin },
	"timeBlock": func(t store.TaskView, loc *time.Location) any {
		return formatTaskTimeBlock(t.StartAtMs, t.DurationMin, loc)
	},
	"remindAtMs":       func(t store.TaskView, _ *time.Location) any { return t.RemindAtMs },
	"completedAtMs":    func(t store.TaskView, _ *time.Location) any { return t.CompletedAtMs },
	"createdAtMs":      func(t store.TaskView, _ *time.Location) any { return t.CreatedAtMs },
	"updatedAtMs":      func(t store.TaskView, _ *time.Location) any { return t.UpdatedAtMs },
	"recurrenceRule":   func(t store.TaskView, _ *time.Location) any { return t.RecurrenceRule },
	"listId":           func(t store.TaskView, _ *time.Location) any { return t.ListID },
	"tagIds":           func(t store.TaskView, _ *time.Location) any { return t.TagIDs },
	"subtaskCount":     func(t store.TaskView, _ *time.Location) any { return t.SubtaskCount },
	"subtaskDoneCount": func(t store.TaskView, _ *time.Location) any { return t.SubtaskDoneCount },
	"notes":            func(t store.TaskView, _ *time.Location) any { return t.Notes },
}

func projectTaskFields(tasks []store.TaskView, rawFields, tzName string) ([]map[string]any, error) {
	selected := []string{}
	for _, f := range strings.Split(rawFields, ",") {
		name := strings.TrimSpace(f)
		if name == "" {
			continue
		}
		if _, ok := taskFieldExtractors[name]; !ok {
			return nil, &cliError{exitCode: exitUsage, code: "invalid_field", message: fmt.Sprintf("unknown field %q", name), hint: "Allowed fields: id,title,status,priority,quadrant,dueDate,dueAtMs,dueAllDay,dueTz,startAtMs,durationMin,timeBlock,remindAtMs,completedAtMs,createdAtMs,updatedAtMs,recurrenceRule,listId,tagIds,subtaskCount,subtaskDoneCount,notes"}
		}
		selected = append(selected, name)
	}
	if len(selected) == 0 {
		return nil, &cliError{exitCode: exitUsage, code: "invalid_field", message: "--fields cannot be empty"}
	}
	loc := domain.ResolveLocation(tzName)
	out := make([]map[string]any, 0, len(tasks))
	for _, t := range tasks {
		row := make(map[string]any, len(selected))
		for _, f := range selected {
			row[f] = taskFieldExtractors[f](t, loc)
		}
		out = append(out, row)
	}
	return out, nil
}

func writeContextText(w io.Writer, c analytics.WorkspaceContext) {
	_, _ = fmt.Fprintf(w, "TickGo Workspace (%s, %s)\n", c.TodayDate, c.Timezone)
	_, _ = fmt.Fprintf(w, "Counts: all=%d today=%d next7=%d inbox=%d completed=%d | Quadrants: Q1=%d Q2=%d Q3=%d Q4=%d\n",
		c.Counts.All, c.Counts.Today, c.Counts.Next7Days, c.Counts.Inbox, c.Counts.Completed,
		c.QuadrantLoad.Q1, c.QuadrantLoad.Q2, c.QuadrantLoad.Q3, c.QuadrantLoad.Q4)
	writeBucketText(w, "Overdue", c.Overdue)
	writeBucketText(w, "Today", c.Today)
	writeBucketText(w, "Unscheduled", c.Unscheduled)
	_, _ = fmt.Fprintf(w, "\nUpcoming (%d days):\n", c.HorizonDays)
	for _, day := range c.UpcomingByDate {
		_, _ = fmt.Fprintf(w, "  %s: %d task(s)\n", day.Date, day.Total)
	}
}

func writeBucketText(w io.Writer, label string, b analytics.ContextBucket) {
	_, _ = fmt.Fprintf(w, "\n%s (%d", label, b.Total)
	if b.Truncated {
		_, _ = fmt.Fprintf(w, ", showing %d", len(b.Items))
	}
	_, _ = fmt.Fprintln(w, "):")
	for _, item := range b.Items {
		meta := ""
		if item.DueDate != "" {
			meta += " [" + item.DueDate + "]"
		}
		if item.TimeBlock != "" {
			meta += " (" + item.TimeBlock + ")"
		}
		_, _ = fmt.Fprintf(w, "  - [%s] (P%d) %s%s\n", item.ID, item.Priority, item.Title, meta)
	}
}

func formatTaskTimeBlock(startAtMs *int64, durationMin int, loc *time.Location) string {
	if startAtMs == nil || durationMin <= 0 {
		return ""
	}
	start := time.UnixMilli(*startAtMs).In(loc)
	end := start.Add(time.Duration(durationMin) * time.Minute)
	return fmt.Sprintf("%s-%s (%dm)", start.Format("15:04"), end.Format("15:04"), durationMin)
}

func writeTasksText(w io.Writer, tasks []store.TaskView, tzName string, listNames, tagNames map[string]string) {
	if len(tasks) == 0 {
		_, _ = fmt.Fprintln(w, "No matching tasks.")
		return
	}
	loc := domain.ResolveLocation(tzName)
	for _, t := range tasks {
		mark := "[ ]"
		if t.Status == domain.StatusDone {
			mark = "[x]"
		} else if t.Status == domain.StatusWontDo {
			mark = "[-]"
		}
		meta := formatTaskRowMeta(t, loc, listNames, tagNames)
		_, _ = fmt.Fprintf(w, "%s %s (P%d) %s%s\n", mark, t.ID, t.Priority, t.Title, meta)
	}
}

func formatTaskRowMeta(t store.TaskView, loc *time.Location, listNames, tagNames map[string]string) string {
	var b strings.Builder
	if t.DueAtMs != nil {
		b.WriteString(" due:" + time.UnixMilli(*t.DueAtMs).In(loc).Format("2006-01-02"))
	}
	if tb := formatTaskTimeBlock(t.StartAtMs, t.DurationMin, loc); tb != "" {
		b.WriteString(" block:" + tb)
	}
	if t.ListID != nil && *t.ListID != "" {
		if name := listNames[*t.ListID]; name != "" {
			b.WriteString(" [" + name + "]")
		}
	}
	for _, tid := range t.TagIDs {
		if name := tagNames[tid]; name != "" {
			b.WriteString(" #" + name)
		}
	}
	if t.SubtaskCount > 0 {
		_, _ = fmt.Fprintf(&b, " (%d/%d)", t.SubtaskDoneCount, t.SubtaskCount)
	}
	return b.String()
}

func writeTaskDetailText(w io.Writer, d store.TaskDetail, tzName string, listNames, tagNames map[string]string) {
	loc := domain.ResolveLocation(tzName)
	_, _ = fmt.Fprintf(w, "Task %s\nTitle: %s\nStatus: %s | Priority: P%d (Q%d)\n", d.ID, d.Title, d.Status, d.Priority, d.Priority.Quadrant())
	if d.ListID != nil && *d.ListID != "" {
		listLabel := *d.ListID
		if name := listNames[*d.ListID]; name != "" {
			listLabel = name
		}
		_, _ = fmt.Fprintf(w, "List: %s\n", listLabel)
	}
	if len(d.TagIDs) > 0 {
		names := make([]string, 0, len(d.TagIDs))
		for _, tid := range d.TagIDs {
			if name := tagNames[tid]; name != "" {
				names = append(names, "#"+name)
			} else {
				names = append(names, "#"+tid)
			}
		}
		_, _ = fmt.Fprintf(w, "Tags: %s\n", strings.Join(names, " "))
	}
	if d.DueAtMs != nil {
		_, _ = fmt.Fprintf(w, "Due: %s (allDay=%v)\n", time.UnixMilli(*d.DueAtMs).In(loc).Format("2006-01-02 15:04"), d.DueAllDay)
	}
	if tb := formatTaskTimeBlock(d.StartAtMs, d.DurationMin, loc); tb != "" {
		datePart := time.UnixMilli(*d.StartAtMs).In(loc).Format("2006-01-02")
		_, _ = fmt.Fprintf(w, "TimeBlock: %s %s\n", datePart, tb)
	}
	if d.RemindAtMs != nil {
		_, _ = fmt.Fprintf(w, "Remind: %s\n", time.UnixMilli(*d.RemindAtMs).In(loc).Format("2006-01-02 15:04"))
	}
	if strings.TrimSpace(d.RecurrenceRule) != "" {
		_, _ = fmt.Fprintf(w, "Recurrence: %s\n", d.RecurrenceRule)
	}
	if strings.TrimSpace(d.Notes) != "" {
		_, _ = fmt.Fprintf(w, "Notes:\n%s\n", d.Notes)
	}
	if len(d.Subtasks) > 0 {
		_, _ = fmt.Fprintln(w, "Subtasks:")
		for _, sub := range d.Subtasks {
			mark := "[ ]"
			if sub.Done {
				mark = "[x]"
			}
			_, _ = fmt.Fprintf(w, "  %s %s %s\n", mark, sub.ID, sub.Title)
		}
	}
}

func writeBatchResultText(w io.Writer, r store.BatchResult) {
	mode := "Applied"
	if r.DryRun {
		mode = "Preview (dry-run)"
	}
	_, _ = fmt.Fprintf(w, "%s: %s (%d ops", mode, r.Summary, r.OpCount)
	if r.BatchID != "" {
		_, _ = fmt.Fprintf(w, ", batchId=%s", r.BatchID)
	}
	_, _ = fmt.Fprintln(w, ")")
	for _, eff := range r.Effects {
		_, _ = fmt.Fprintf(w, "  [%d] %s -> %s:%s (%s)\n", eff.Index, eff.Op, eff.TargetType, eff.TargetID, eff.Summary)
	}
}

func writeBatchesText(w io.Writer, batches []store.ActionBatchSummary) {
	if len(batches) == 0 {
		_, _ = fmt.Fprintln(w, "No recorded action batches.")
		return
	}
	for _, b := range batches {
		state := "active"
		if b.UndoneAtMs != nil {
			state = "undone"
		}
		_, _ = fmt.Fprintf(w, "%s [%s/%s] (%d ops) %s\n", b.ID, b.Source, state, b.OpCount, b.Summary)
	}
}

func writeListsText(w io.Writer, r listsReport) {
	_, _ = fmt.Fprintf(w, "Inbox: %d active\n", r.InboxCount)
	if len(r.Lists) == 0 {
		_, _ = fmt.Fprintln(w, "No custom lists.")
		return
	}
	for _, l := range r.Lists {
		tag := ""
		if l.Archived {
			tag = " [archived]"
		}
		_, _ = fmt.Fprintf(w, "%s  %s (%d active)%s\n", l.ID, l.Name, l.ActiveCount, tag)
	}
}

func writeTagsText(w io.Writer, r tagsReport) {
	if len(r.Tags) == 0 {
		_, _ = fmt.Fprintln(w, "No tags.")
		return
	}
	for _, tg := range r.Tags {
		_, _ = fmt.Fprintf(w, "%s  #%s (%d active)\n", tg.ID, tg.Name, tg.ActiveCount)
	}
}

func writeTaskDoneText(w io.Writer, res store.BatchResult, wantDone bool) {
	eff := res.Effects[0]
	if eff.Noop {
		state := "done"
		if !wantDone {
			state = "todo"
		}
		_, _ = fmt.Fprintf(w, "Task %s is already %s (batch %s)\n", eff.TargetID, state, res.BatchID)
		return
	}
	verb := "Completed"
	if !wantDone {
		verb = "Reopened"
	}
	extra := ""
	if eff.SpawnedID != "" {
		extra = fmt.Sprintf(", spawned=%s", eff.SpawnedID)
	}
	_, _ = fmt.Fprintf(w, "%s task %s (batch %s%s): %s\n", verb, eff.TargetID, res.BatchID, extra, eff.Summary)
}

func writeReviewText(w io.Writer, r analytics.ReviewSummary) {
	scope := ""
	if r.ListID != "" {
		label := r.ListID
		if r.ListName != "" {
			label = r.ListName
		}
		scope = fmt.Sprintf(", list=%s", label)
	}
	_, _ = fmt.Fprintf(w, "TickGo Review (%s .. %s, %s%s)\n", r.PeriodStartDate, r.PeriodEndDate, r.Timezone, scope)
	_, _ = fmt.Fprintf(w, "Completed: %d tasks | Focus: %d min (%d sessions, %d completed, %d aborted)\n",
		r.CompletedCount, r.FocusSummary.TotalMinutes, r.FocusSummary.TotalSessions, r.FocusSummary.CompletedSessions, r.FocusSummary.AbortedSessions)
	_, _ = fmt.Fprintf(w, "Stalled todo signals: %d overdue, %d unscheduled\n",
		len(r.StalledSignals.MostOverdue), len(r.StalledSignals.OldestUnscheduled))
}

func writeDoctorText(w io.Writer, r doctorReport) {
	_, _ = fmt.Fprintf(w, "TickGo CLI v%s\n", r.Version)
	_, _ = fmt.Fprintf(w, "DB Path: %s (source=%s, exists=%v)\n", r.ResolvedDBPath.Path, r.ResolvedDBPath.Source, r.ResolvedDBPath.Exists)
	_, _ = fmt.Fprintf(w, "SQLite Driver Ready: %v\n", r.SQLiteDriverReady)
	if r.SQLiteDriverError != "" {
		_, _ = fmt.Fprintf(w, "SQLite Driver Error: %s\n", r.SQLiteDriverError)
	}
	if r.ResolvedDBPath.DevDBExistsHint {
		_, _ = fmt.Fprintf(w, "Hint: Dev database exists at %s. Pass --dev to target it.\n", r.ResolvedDBPath.DevDBPath)
	}
	if r.Stats != nil {
		_, _ = fmt.Fprintf(w, "Schema: v%d | Tasks: %d | Lists: %d | Pending Outbox: %d\n",
			r.SchemaVersion, r.Stats.TasksCount, r.Stats.ListsCount, r.Stats.PendingOutbox)
	}
	cfg, _ := json.Marshal(r.MCPConfigExample)
	_, _ = fmt.Fprintf(w, "MCP Config: %s\n", string(cfg))
}
