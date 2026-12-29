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

func printSubcommandHelp(w io.Writer, name string) error {
	if text, ok := subcommandUsage[name]; ok {
		_, _ = fmt.Fprint(w, text)
		return errHelpPrinted
	}
	printRootUsage(w)
	return errHelpPrinted
}

var subcommandUsage = map[string]string{
	"context": `Usage:
  tickgo [global flags] context [flags]

Show a bounded workspace overview (overdue, today, unscheduled, upcoming load).

Flags:
  --days <n>            Upcoming horizon in days (default: 7)
  --list <list-id>      Filter context to a single custom list ID
  --max-per-bucket <n>  Max tasks per bucket before truncation (default: 30)
  --json                Output structured JSON
`,
	"lists": `Usage:
  tickgo [global flags] lists [flags]

List all non-deleted custom lists with IDs, archived flags, and active task counts alongside Inbox count.

Flags:
  --json                Output structured JSON ({"inboxCount": n, "lists": [...]})
`,
	"tasks": `Usage:
  tickgo [global flags] tasks <subcommand> [flags]

Subcommands:
  list    List or search tasks (--view, --query, --list, --tag, --json, --fields)
  view    View full details and subtasks of a single task

Run 'tickgo tasks <subcommand> --help' for details.
`,
	"tasks list": `Usage:
  tickgo [global flags] tasks list [flags]

Flags:
  --view <name>         today|next7|inbox|all|completed|list|tag (default: all when --list/--tag/--query set, else today)
  --list <list-id>      Filter by custom list ID
  --tag <tag-id>        Filter by tag ID
  --query <text>        Full-text search across title and notes
  --include-completed   Include completed and wont_do archived tasks
  --limit <n>           Maximum tasks returned (default: 50; pass 0 for unlimited)
  --json                Output JSON array
  --fields <csv>        Comma-separated JSON field whitelist (requires --json):
                        id,title,status,priority,quadrant,dueDate,dueAtMs,dueAllDay,dueTz,startAtMs,durationMin,timeBlock,remindAtMs,completedAtMs,createdAtMs,updatedAtMs,recurrenceRule,listId,tagIds,subtaskCount,subtaskDoneCount,notes
`,
	"tasks view": `Usage:
  tickgo [global flags] tasks view <task-id> [--json]

Show full metadata, schedule, time block, reminder, recurrence, notes, and subtasks of a task.
`,
	"add": `Usage:
  tickgo [global flags] add [--list <list-id>] [--json] <raw-text | ->

Quick-add a task using TickGo inline syntax (!高/!中/!低, #tag, 今天/明天/后天/下周).
Pass '-' to read task text from stdin.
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
  tickgo [global flags] review [--days <n>] [--list <list-id>] [--json]

Summarize completions, Pomodoro focus statistics, and stalled todo signals (default: 7 days).
Pass --list <list-id> to isolate completions, focus sessions, and stalled tasks to one custom list.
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
  tickgo [global flags] mcp

Start the JSON-RPC 2.0 stdio MCP server over stdin/stdout (pass global flags before 'mcp').
`,
	"doctor": `Usage:
  tickgo [global flags] doctor [--json]

Inspect database path resolution, SQLite driver readiness, schema stats, and MCP config.
`,
}
