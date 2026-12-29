package mcp

// toolAnnotations carries explicit MCP ToolAnnotations hints without omitempty so
// host guardrails (such as read-only modes) never treat false values as unannotated.
type toolAnnotations struct {
	ReadOnlyHint    bool `json:"readOnlyHint"`
	DestructiveHint bool `json:"destructiveHint"`
	IdempotentHint  bool `json:"idempotentHint"`
	OpenWorldHint   bool `json:"openWorldHint"`
}

type toolDefinition struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Annotations toolAnnotations `json:"annotations"`
	InputSchema map[string]any  `json:"inputSchema"`
}

func readOnlyAnnotations() toolAnnotations {
	return toolAnnotations{
		ReadOnlyHint:    true,
		DestructiveHint: false,
		IdempotentHint:  true,
		OpenWorldHint:   false,
	}
}

func writeAnnotations() toolAnnotations {
	return toolAnnotations{
		ReadOnlyHint:    false,
		DestructiveHint: false,
		IdempotentHint:  false,
		OpenWorldHint:   false,
	}
}

func toolDefinitions() []toolDefinition {
	return []toolDefinition{
		workspaceContextToolDef(),
		searchTasksToolDef(),
		getTaskToolDef(),
		reviewSummaryToolDef(),
		quickAddToolDef(),
		batchActionsToolDef(),
		undoBatchToolDef(),
	}
}

func toolDefinitionsFor(readOnly bool) []toolDefinition {
	all := toolDefinitions()
	if !readOnly {
		return all
	}
	filtered := make([]toolDefinition, 0, len(all))
	for _, def := range all {
		if def.Annotations.ReadOnlyHint {
			filtered = append(filtered, def)
		}
	}
	return filtered
}

func lookupToolDefinition(name string) (toolDefinition, bool) {
	for _, def := range toolDefinitions() {
		if def.Name == name {
			return def, true
		}
	}
	return toolDefinition{}, false
}

func workspaceContextToolDef() toolDefinition {
	return toolDefinition{
		Name:        "tickgo_workspace_context",
		Description: "Read a compact, bounded snapshot of TickGo workspace tasks (overdue, today, unscheduled, upcoming calendar day loads, Eisenhower quadrant counts, lists, tags, and recent undoable batches).",
		Annotations: readOnlyAnnotations(),
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"horizonDays":      map[string]any{"type": "integer", "description": "Upcoming calendar days to inspect starting tomorrow (1-31, default 7)."},
				"listId":           map[string]any{"type": "string", "description": "Optional list ID filter."},
				"maxPerBucket":     map[string]any{"type": "integer", "description": "Max task summaries per bucket (1-200, default 30)."},
				"recentBatchLimit": map[string]any{"type": "integer", "minimum": 1, "maximum": 50, "description": "Max recent local action batches to include (1-50, default 5)."},
				"timezone":         map[string]any{"type": "string", "description": "Optional IANA timezone (defaults to local system timezone)."},
			},
		},
	}
}

func searchTasksToolDef() toolDefinition {
	return toolDefinition{
		Name:        "tickgo_search_tasks",
		Description: "Query or full-text search TickGo tasks by smart view, list, tag, or FTS5 search query.",
		Annotations: readOnlyAnnotations(),
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"view":             map[string]any{"type": "string", "enum": []string{"today", "next7", "inbox", "all", "completed", "list", "tag"}},
				"query":            map[string]any{"type": "string", "description": "Full-text search query matching titles and notes."},
				"listId":           map[string]any{"type": "string"},
				"tagId":            map[string]any{"type": "string"},
				"includeCompleted": map[string]any{"type": "boolean", "description": "Include completed and wont_do archived tasks."},
				"offset":           map[string]any{"type": "integer", "minimum": 0, "description": "Number of matching tasks to skip before returning results (default 0)."},
				"limit":            map[string]any{"type": "integer", "description": "Max results to return (1-200, default 50)."},
				"timezone":         map[string]any{"type": "string"},
			},
		},
	}
}

func getTaskToolDef() toolDefinition {
	return toolDefinition{
		Name:        "tickgo_get_task",
		Description: "Fetch full details of a single TickGo task including full notes, tag IDs, and ordered subtasks.",
		Annotations: readOnlyAnnotations(),
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"taskId"},
			"properties": map[string]any{
				"taskId": map[string]any{"type": "string", "description": "Exact task ID."},
			},
		},
	}
}

func reviewSummaryToolDef() toolDefinition {
	return toolDefinition{
		Name:        "tickgo_review_summary",
		Description: "Summarize completed tasks, Pomodoro focus breakdown (by task and by day), and stalled procrastination signals (excluding wont_do) for the last N days, optionally scoped to one listId.",
		Annotations: readOnlyAnnotations(),
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"days":     map[string]any{"type": "integer", "description": "Rolling review window in days (1-90, default 7)."},
				"listId":   map[string]any{"type": "string", "description": "Optional active list ID filter isolating completions, focus sessions, and stalled signals."},
				"timezone": map[string]any{"type": "string"},
			},
		},
	}
}

func quickAddToolDef() toolDefinition {
	return toolDefinition{
		Name:        "tickgo_quick_add",
		Description: "Capture one task quickly using TickGo inline syntax (e.g. '明天 评审方案 !高 #工作') and return both the created task and an undoable batchId.",
		Annotations: writeAnnotations(),
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"rawText"},
			"properties": map[string]any{
				"rawText":  map[string]any{"type": "string", "description": "Raw quick-add text supporting relative dates, !高/!中/!低 priorities, and #tags."},
				"listId":   map[string]any{"type": "string", "description": "Optional active list ID."},
				"timezone": map[string]any{"type": "string"},
			},
		},
	}
}

func batchActionsToolDef() toolDefinition {
	return toolDefinition{
		Name:        "tickgo_batch_actions",
		Description: "Preview (dryRun=true) or atomically apply a reversible batch of non-destructive TickGo actions (create_list, create_task, quick_add, update_task, complete_task, add_subtasks, set_subtask_done). Permanent delete actions are forbidden.",
		Annotations: writeAnnotations(),
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"summary", "ops"},
			"properties": map[string]any{
				"summary":  map[string]any{"type": "string", "description": "Concise human-readable description of this batch."},
				"dryRun":   map[string]any{"type": "boolean", "description": "When true, validate and preview effects without writing to SQLite."},
				"timezone": map[string]any{"type": "string"},
				"ops": map[string]any{
					"type": "array",
					"items": map[string]any{
						"type":     "object",
						"required": []string{"op"},
						"properties": map[string]any{
							"op":             map[string]any{"type": "string", "enum": []string{"create_list", "create_task", "quick_add", "update_task", "complete_task", "add_subtasks", "set_subtask_done"}},
							"ref":            map[string]any{"type": "string"},
							"name":           map[string]any{"type": "string"},
							"color":          map[string]any{"type": "string", "description": "Optional hex color for create_list (defaults to #6366f1)."},
							"icon":           map[string]any{"type": "string", "description": "Optional icon identifier for create_list."},
							"rawText":        map[string]any{"type": "string"},
							"taskId":         map[string]any{"type": "string"},
							"listId":         map[string]any{"type": "string"},
							"clearList":      map[string]any{"type": "boolean"},
							"title":          map[string]any{"type": "string"},
							"notes":          map[string]any{"type": "string", "description": "Replace task notes (mutually exclusive with appendNotes)."},
							"appendNotes":    map[string]any{"type": "string", "description": "Append non-empty text to existing notes in update_task without overwriting."},
							"status":         map[string]any{"type": "string", "enum": []string{"todo", "done", "wont_do"}, "description": "done is allowed only in create_task for historical migration; update_task accepts todo or wont_do."},
							"priority":       map[string]any{"type": "integer", "minimum": 0, "maximum": 3},
							"dueDate":        map[string]any{"type": "string", "description": "Local YYYY-MM-DD or YYYY-MM-DD HH:MM"},
							"dueAtMs":        map[string]any{"type": "integer", "description": "Due timestamp in Unix milliseconds (mutually exclusive with dueDate)."},
							"dueAllDay":      map[string]any{"type": "boolean"},
							"clearDue":       map[string]any{"type": "boolean"},
							"startDate":      map[string]any{"type": "string", "description": "Local time-block start YYYY-MM-DD HH:MM (mutually exclusive with startAtMs)."},
							"startAtMs":      map[string]any{"type": "integer", "description": "Time-block start timestamp in Unix milliseconds."},
							"durationMin":    map[string]any{"type": "integer", "minimum": 15, "maximum": 720, "description": "Time-block duration in minutes (15-720; defaults to 60 when starting a new block)."},
							"clearTimeBlock": map[string]any{"type": "boolean", "description": "Clear time block without clearing due date."},
							"remindDate":     map[string]any{"type": "string", "description": "Local reminder timestamp YYYY-MM-DD HH:MM (mutually exclusive with remindAtMs)."},
							"remindAtMs":     map[string]any{"type": "integer", "description": "Reminder timestamp in Unix milliseconds."},
							"clearRemind":    map[string]any{"type": "boolean"},
							"completedDate":  map[string]any{"type": "string", "description": "Historical completion YYYY-MM-DD or YYYY-MM-DD HH:MM (create_task with status=done|wont_do only)."},
							"completedAtMs":  map[string]any{"type": "integer", "description": "Historical completion timestamp in Unix milliseconds (create_task with status=done|wont_do only)."},
							"recurrenceRule": map[string]any{"type": "string"},
							"tagIds":         map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
							"tagNames":       map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
							"setTagIds":      map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
							"setTagNames":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
							"clearTags":      map[string]any{"type": "boolean"},
							"subtasks":       map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
							"titles":         map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
							"subtaskId":      map[string]any{"type": "string"},
							"done":           map[string]any{"type": "boolean"},
						},
					},
				},
			},
		},
	}
}

func undoBatchToolDef() toolDefinition {
	return toolDefinition{
		Name:        "tickgo_undo_batch",
		Description: "Atomically undo a previously applied AI/CLI batch (defaults to the latest active batch). Refuses to overwrite post-batch edits unless force=true.",
		Annotations: writeAnnotations(),
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"batchId": map[string]any{"type": "string", "description": "Optional batch ID; omit to undo the latest non-undone batch."},
				"force":   map[string]any{"type": "boolean", "description": "Set true to override post-batch modification conflict checks."},
			},
		},
	}
}
