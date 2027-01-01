package cli

import (
	"errors"
	"fmt"
	"io"
)

var errHelpPrinted = errors.New("help printed")

func isHelpArg(arg string) bool {
	return arg == "-h" || arg == "--help" || arg == "help"
}

const globalFlagsHelpNote = `
Global Flags (may appear before or after subcommands, before '--'):
  --db <path> | --data-dir <dir> | --dev   Target SQLite DB (mutually exclusive)
  --init                                   Allow creating prod DB when dev DB exists
  --tz <IANA>                              Override timezone (e.g. Asia/Shanghai)
`

func printSubcommandHelp(w io.Writer, name string) error {
	if text, ok := subcommandUsage[name]; ok {
		_, _ = fmt.Fprint(w, text)
		_, _ = fmt.Fprint(w, globalFlagsHelpNote)
		return errHelpPrinted
	}
	printRootUsage(w)
	return errHelpPrinted
}

var subcommandUsage = map[string]string{
	"version": `Usage:
  tickgo version [--json]

Show the TickGo CLI/MCP build version without opening or creating any database.

Flags:
  --json                Output structured JSON ({"version": "..."})
`,
	"context": `Usage:
  tickgo [global flags] context [flags]

Show a bounded workspace overview (overdue, today, unscheduled, upcoming load).

Flags:
  --days <n>            Upcoming horizon in days (default: 7)
  --list <id|name>      Filter context to a custom list (exact ID first, then unique case-insensitive name; duplicate names exit 2 with ambiguous_list_name)
  --max-per-bucket <n>  Max tasks per bucket before truncation (default: 30)
  --json                Output structured JSON
`,
	"lists": `Usage:
  tickgo [global flags] lists [flags]

List all non-deleted custom lists with IDs, archived flags, and active task counts alongside Inbox count.

Flags:
  --json                Output structured JSON ({"inboxCount": n, "lists": [...]})
`,
	"tags": `Usage:
  tickgo [global flags] tags [flags]

List all active tags with IDs, colors, and active task counts.

Flags:
  --json                Output structured JSON ({"tags": [...]})
`,
	"tasks": `Usage:
  tickgo [global flags] tasks <subcommand> [flags]

Subcommands:
  list    List or search tasks (--view, --query, --list, --tag, --offset, --limit, --json, --fields)
  view    View full details and subtasks of a single task
  done    Complete or reopen a single task (--reopen, --json)
  update  Update fields of an existing task atomically (--title, --priority, --due, --tags, ..., --json)

Run 'tickgo tasks <subcommand> --help' for details.
`,
	"tasks list": `Usage:
  tickgo [global flags] tasks list [flags]

Flags:
  --view <name>         today|next7|inbox|all|completed|list|tag (default: all when --list/--tag/--query set, else today)
  --list <id|name>      Filter by custom list (exact ID first, then unique case-insensitive name; duplicate names exit 2 with ambiguous_list_name)
  --tag <tag-id>        Filter by tag ID
  --query <text>        Full-text search across title and notes
  --include-completed   Include completed and wont_do archived tasks
  --offset <n>          Number of matching tasks to skip before returning results (default: 0)
  --limit <n>           Maximum tasks returned (default: 50; pass 0 for unlimited)
  --json                Output JSON array
  --fields <csv>        Comma-separated JSON field whitelist (requires --json):
                        id,title,status,priority,quadrant,dueDate,dueAtMs,dueAllDay,dueTz,startAtMs,durationMin,timeBlock,remindAtMs,completedAtMs,createdAtMs,updatedAtMs,recurrenceRule,listId,tagIds,subtaskCount,subtaskDoneCount,notes
`,
	"tasks view": `Usage:
  tickgo [global flags] tasks view <task-id> [--json]

Show full metadata, schedule, time block, reminder, recurrence, notes, and subtasks of a task.
`,
	"tasks done": `Usage:
  tickgo [global flags] tasks done <task-id> [--reopen] [--json]

Mark a task complete (or reopen it to todo with --reopen) in an undoable atomic batch.

Flags:
  --reopen              Reopen task back to todo instead of completing it
  --json                Output structured BatchResult JSON
`,
	"tasks update": `Usage:
  tickgo [global flags] tasks update <task-id> [flags]

Update one or more fields of an existing task in an undoable atomic batch.

Flags:
  --title <text>            New task title
  --notes <text>            Replace task notes (pass "" to clear)
  --append-notes <text>     Append non-empty text to existing notes
  --priority <0-3>          Priority (0=none, 1=low, 2=medium, 3=high)
  --status <todo|wont_do>   Status (use 'tasks done' to mark done)
  --list <id|name>          Move task to custom list (exact ID first, then unique case-insensitive name; duplicate names exit 2 with ambiguous_list_name)
  --clear-list              Move task back to Inbox
  --due <date>              Due date (YYYY-MM-DD or YYYY-MM-DD HH:MM)
  --clear-due               Clear due date and time block
  --start <datetime>        Time-block start (YYYY-MM-DD HH:MM)
  --duration <15-720>       Time-block duration in minutes
  --clear-time-block        Clear time block without clearing due date
  --remind <datetime>       Reminder timestamp (YYYY-MM-DD HH:MM)
  --clear-remind            Clear reminder
  --recurrence <json>       Recurrence rule JSON (pass "" to clear)
  --tags <csv>              Comma-separated tag names (replaces all tags; unknown names auto-created)
  --tag-ids <csv>           Comma-separated tag IDs (replaces all tags)
  --clear-tags              Clear all assigned tags
  --json                    Output structured BatchResult JSON
`,
	"add": `Usage:
  tickgo [global flags] add [--list <id|name>] [--json] <raw-text | ->

Quick-add a task using TickGo inline syntax (!高/!中/!低, #tag, 今天/明天/后天/下周).
Pass '-' to read task text from stdin.
Pass --list <id|name> to target a custom list (exact ID first, then unique case-insensitive name; duplicate names exit 2 with ambiguous_list_name).
`,
	"batch": `Usage:
  tickgo [global flags] batch <subcommand> [flags]

Subcommands:
  preview   Validate and dry-run a batch JSON plan without modifying SQLite
  apply     Atomically apply a reversible batch JSON plan (--dry-run supported)
  history   List recent local AI/CLI action batches
  undo      Undo the latest or specified batch (--force overrides conflicts)

Run 'tickgo batch <subcommand> --help' for details.
`,
	"batch preview": `Usage:
  tickgo [global flags] batch preview (--file <path> | --stdin) [--json]

Validate and dry-run an atomic action batch plan without modifying SQLite.
`,
	"batch apply": `Usage:
  tickgo [global flags] batch apply (--file <path> | --stdin) [--dry-run] [--json]

Atomically apply a validated non-destructive action batch plan and record it for undo.
`,
	"batch history": `Usage:
  tickgo [global flags] batch history [--limit <n>] [--json]

List recent local AI/CLI action batches (default limit: 10).
`,
	"batch undo": `Usage:
  tickgo [global flags] batch undo [batch-id] [--force] [--json]

Undo the latest non-undone batch or the specified batch-id.
Pass --force to override post-batch modification conflict checks.
`,
	"review": `Usage:
  tickgo [global flags] review [--days <n>] [--list <id|name>] [--json]

Summarize completions, Pomodoro focus statistics, and stalled todo signals (default: 7 days).
Pass --list <id|name> to isolate completions, focus sessions, and stalled tasks to one custom list (exact ID first, then unique case-insensitive name; duplicate names exit 2 with ambiguous_list_name).
`,
	"export": `Usage:
  tickgo [global flags] export [--out <path>] [--force] [--json]

Export a portable credential-free JSON backup snapshot (stdout by default).
`,
	"import": `Usage:
  tickgo [global flags] import (--file <path> | --stdin) [--overwrite] [--json]

Validate and merge a JSON backup snapshot without deleting unrelated local records.
Pass --overwrite to overwrite existing local records with matching IDs.
`,
	"mcp": `Usage:
  tickgo [global flags] mcp [--read-only]

Start the JSON-RPC 2.0 stdio MCP server over stdin/stdout (global flags may appear before or after 'mcp').

Flags:
  --read-only           Open existing DB read-only (zero DB creation), expose only the 4 read-only tools, and block all write tool calls
`,
	"doctor": `Usage:
  tickgo [global flags] doctor [--json]

Inspect database path resolution, SQLite driver readiness, schema stats, and MCP config.
`,
}
