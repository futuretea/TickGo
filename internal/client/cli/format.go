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
		payload := map[string]any{
			"error": map[string]any{
				"code":    ce.code,
				"message": ce.message,
				"hint":    ce.hint,
			},
		}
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

Commands:
  context       Show bounded workspace overview (overdue, today, unscheduled, upcoming load)
  tasks list    List or search tasks (--view, --query, --list, --tag, --json, --fields)
  tasks view    View full details and subtasks of a single task
  add           Quick-add a task using TickGo inline syntax (or '-' for stdin)
  batch preview Validate and dry-run a batch JSON plan without modifying SQLite
  batch apply   Atomically apply a reversible batch JSON plan (--dry-run supported)
  batch history List recent local AI/CLI batches
  batch undo    Undo the latest or specified batch (--force overrides conflicts)
  review        Summarize recent completions, focus time, and stalled todo signals
  export        Export a portable credential-free JSON backup (--out, --force, --json)
  import        Import a JSON backup safely (--file <path> | --stdin, --overwrite, --json)
  mcp           Start JSON-RPC 2.0 stdio MCP server
  doctor        Check database path resolution, SQLite driver, and MCP config

Allowed --fields for tasks list --json:
  id,title,status,priority,quadrant,dueDate,dueAllDay,listId,tagIds,subtaskCount,subtaskDoneCount,notes
`)
}

var allowedTaskFields = map[string]bool{
	"id": true, "title": true, "status": true, "priority": true, "quadrant": true,
	"dueDate": true, "dueAllDay": true, "listId": true, "tagIds": true,
	"subtaskCount": true, "subtaskDoneCount": true, "notes": true,
}

func projectTaskFields(tasks []store.TaskView, rawFields, tzName string) ([]map[string]any, error) {
	selected := []string{}
	for _, f := range strings.Split(rawFields, ",") {
		name := strings.TrimSpace(f)
		if name == "" {
			continue
		}
		if !allowedTaskFields[name] {
			return nil, &cliError{exitCode: exitUsage, code: "invalid_field", message: fmt.Sprintf("unknown field %q", name), hint: "Allowed fields: id,title,status,priority,quadrant,dueDate,dueAllDay,listId,tagIds,subtaskCount,subtaskDoneCount,notes"}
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
			row[f] = extractTaskField(t, f, loc)
		}
		out = append(out, row)
	}
	return out, nil
}

func extractTaskField(t store.TaskView, field string, loc *time.Location) any {
	switch field {
	case "id":
		return t.ID
	case "title":
		return t.Title
	case "status":
		return t.Status
	case "priority":
		return t.Priority
	case "quadrant":
		return t.Priority.Quadrant()
	case "dueDate":
		if t.DueAtMs == nil {
			return ""
		}
		if t.DueAllDay {
			return time.UnixMilli(*t.DueAtMs).In(loc).Format("2006-01-02")
		}
		return time.UnixMilli(*t.DueAtMs).In(loc).Format("2006-01-02 15:04")
	case "dueAllDay":
		return t.DueAllDay
	case "listId":
		return t.ListID
	case "tagIds":
		return t.TagIDs
	case "subtaskCount":
		return t.SubtaskCount
	case "subtaskDoneCount":
		return t.SubtaskDoneCount
	case "notes":
		return t.Notes
	default:
		return nil
	}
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
		due := ""
		if item.DueDate != "" {
			due = " [" + item.DueDate + "]"
		}
		_, _ = fmt.Fprintf(w, "  - [%s] (P%d) %s%s\n", item.ID, item.Priority, item.Title, due)
	}
}

func writeTasksText(w io.Writer, tasks []store.TaskView, tzName string) {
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
		due := ""
		if t.DueAtMs != nil {
			due = " due:" + time.UnixMilli(*t.DueAtMs).In(loc).Format("2006-01-02")
		}
		_, _ = fmt.Fprintf(w, "%s %s (P%d) %s%s\n", mark, t.ID, t.Priority, t.Title, due)
	}
}

func writeTaskDetailText(w io.Writer, d store.TaskDetail, tzName string) {
	loc := domain.ResolveLocation(tzName)
	_, _ = fmt.Fprintf(w, "Task %s\nTitle: %s\nStatus: %s | Priority: P%d (Q%d)\n", d.ID, d.Title, d.Status, d.Priority, d.Priority.Quadrant())
	if d.DueAtMs != nil {
		_, _ = fmt.Fprintf(w, "Due: %s (allDay=%v)\n", time.UnixMilli(*d.DueAtMs).In(loc).Format("2006-01-02 15:04"), d.DueAllDay)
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

func writeReviewText(w io.Writer, r analytics.ReviewSummary) {
	_, _ = fmt.Fprintf(w, "TickGo Review (%s .. %s, %s)\n", r.PeriodStartDate, r.PeriodEndDate, r.Timezone)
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
