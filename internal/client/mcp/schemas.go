package mcp

type toolDefinition struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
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

func workspaceContextToolDef() toolDefinition {
	return toolDefinition{
		Name:        "tickgo_workspace_context",
		Description: "Read a compact, bounded snapshot of TickGo workspace tasks (overdue, today, unscheduled, upcoming calendar day loads, Eisenhower quadrant counts, lists, tags, and recent undoable batches).",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"horizonDays":  map[string]any{"type": "integer", "description": "Upcoming calendar days to inspect starting tomorrow (1-31, default 7)."},
				"listId":       map[string]any{"type": "string", "description": "Optional list ID filter."},
				"maxPerBucket": map[string]any{"type": "integer", "description": "Max task summaries per bucket (1-200, default 30)."},
				"timezone":     map[string]any{"type": "string", "description": "Optional IANA timezone (defaults to local system timezone)."},
			},
		},
	}
}

func searchTasksToolDef() toolDefinition {
	return toolDefinition{
		Name:        "tickgo_search_tasks",
		Description: "Query or full-text search TickGo tasks by smart view, list, tag, or FTS5 search query.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"view":             map[string]any{"type": "string", "enum": []string{"today", "next7", "inbox", "all", "completed", "list", "tag"}},
				"query":            map[string]any{"type": "string", "description": "Full-text search query matching titles and notes."},
				"listId":           map[string]any{"type": "string"},
				"tagId":            map[string]any{"type": "string"},
				"includeCompleted": map[string]any{"type": "boolean", "description": "Include completed and wont_do archived tasks."},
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
		Description: "Summarize completed tasks, Pomodoro focus breakdown (by task and by day), and stalled procrastination signals (excluding wont_do) for the last N days.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"days":     map[string]any{"type": "integer", "description": "Rolling review window in days (1-90, default 7)."},
				"timezone": map[string]any{"type": "string"},
			},
		},
	}
}

func quickAddToolDef() toolDefinition {
	return toolDefinition{
		Name:        "tickgo_quick_add",
		Description: "Capture one task quickly using TickGo inline syntax (e.g. '明天 评审方案 !高 #工作') and return both the created task and an undoable batchId.",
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
							"rawText":        map[string]any{"type": "string"},
							"taskId":         map[string]any{"type": "string"},
							"listId":         map[string]any{"type": "string"},
							"clearList":      map[string]any{"type": "boolean"},
							"title":          map[string]any{"type": "string"},
							"notes":          map[string]any{"type": "string"},
							"status":         map[string]any{"type": "string", "enum": []string{"todo", "wont_do"}},
							"priority":       map[string]any{"type": "integer", "minimum": 0, "maximum": 3},
							"dueDate":        map[string]any{"type": "string", "description": "Local YYYY-MM-DD or YYYY-MM-DD HH:MM"},
							"clearDue":       map[string]any{"type": "boolean"},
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
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"batchId": map[string]any{"type": "string", "description": "Optional batch ID; omit to undo the latest non-undone batch."},
				"force":   map[string]any{"type": "boolean", "description": "Set true to override post-batch modification conflict checks."},
			},
		},
	}
}
