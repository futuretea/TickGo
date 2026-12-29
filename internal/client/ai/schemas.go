package ai

import "charm.land/fantasy"

// actionOpItemSchema defines the closed allowlist of 7 non-destructive TickGo batch operations.
// Permanent deletion operations are intentionally unrepresentable in the tool schema.
func actionOpItemSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"op": map[string]any{
				"type":        "string",
				"enum":        []string{"create_list", "create_task", "quick_add", "update_task", "complete_task", "add_subtasks", "set_subtask_done"},
				"description": "Non-destructive batch operation kind.",
			},
			"ref":            map[string]any{"type": "string", "description": "Optional @ref alias for linking later ops."},
			"name":           map[string]any{"type": "string", "description": "List name for create_list."},
			"color":          map[string]any{"type": "string", "description": "Hex color for create_list."},
			"rawText":        map[string]any{"type": "string", "description": "Raw quick-add line for quick_add."},
			"taskId":         map[string]any{"type": "string", "description": "Existing task ID or @ref."},
			"listId":         map[string]any{"type": "string", "description": "Existing list ID or @ref."},
			"clearList":      map[string]any{"type": "boolean"},
			"title":          map[string]any{"type": "string"},
			"notes":          map[string]any{"type": "string"},
			"appendNotes":    map[string]any{"type": "string", "description": "Append text to existing task notes without overwriting (update_task only; mutually exclusive with notes)."},
			"status":         map[string]any{"type": "string", "enum": []string{"todo", "wont_do"}},
			"priority":       map[string]any{"type": "integer", "minimum": 0, "maximum": 3},
			"dueDate":        map[string]any{"type": "string", "description": "YYYY-MM-DD or YYYY-MM-DD HH:MM"},
			"clearDue":       map[string]any{"type": "boolean"},
			"startDate":      map[string]any{"type": "string", "description": "Local time-block start time YYYY-MM-DD HH:MM or YYYY-MM-DDTHH:MM."},
			"durationMin":    map[string]any{"type": "integer", "minimum": 15, "maximum": 720, "description": "Time-block duration in minutes (15..720; defaults to 60 when startDate is set on a new time block)."},
			"clearTimeBlock": map[string]any{"type": "boolean", "description": "Clear existing time block (update_task only)."},
			"remindDate":     map[string]any{"type": "string", "description": "Local reminder time YYYY-MM-DD HH:MM or YYYY-MM-DDTHH:MM."},
			"clearRemind":    map[string]any{"type": "boolean", "description": "Clear existing reminder (update_task only)."},
			"recurrenceRule": map[string]any{"type": "string"},
			"tagNames":       map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
			"setTagNames":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
			"clearTags":      map[string]any{"type": "boolean"},
			"subtasks":       map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
			"titles":         map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
			"subtaskId":      map[string]any{"type": "string"},
			"done":           map[string]any{"type": "boolean"},
		},
		"required": []string{"op"},
	}
}

func proposalFunctionTool() fantasy.FunctionTool {
	return fantasy.FunctionTool{
		Name:        "submit_task_proposal",
		Description: "Submit a structured, non-destructive TickGo task change proposal for user preview and confirmation.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"assistantMessage": map[string]any{"type": "string", "description": "Concise explanation of the proposed changes."},
				"summary":          map[string]any{"type": "string", "description": "Short batch title for history and undo."},
				"ops": map[string]any{
					"type":  "array",
					"items": actionOpItemSchema(),
				},
			},
			"required": []string{"assistantMessage", "summary", "ops"},
		},
	}
}

func breakdownFunctionTool() fantasy.FunctionTool {
	return fantasy.FunctionTool{
		Name:        "submit_breakdown_proposal",
		Description: "Submit actionable subtasks and bounded Pomodoro duration advice for breaking down a TickGo task.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"assistantMessage":        map[string]any{"type": "string"},
				"summary":                 map[string]any{"type": "string"},
				"recommendedFocusMinutes": map[string]any{"type": "integer", "minimum": 5, "maximum": 120},
				"estimatedPomodoros":      map[string]any{"type": "integer", "minimum": 1, "maximum": 12},
				"focusTip":                map[string]any{"type": "string"},
				"ops": map[string]any{
					"type":  "array",
					"items": actionOpItemSchema(),
				},
			},
			"required": []string{"assistantMessage", "summary", "recommendedFocusMinutes", "estimatedPomodoros", "ops"},
		},
	}
}

func reviewFunctionTool() fantasy.FunctionTool {
	return fantasy.FunctionTool{
		Name:        "submit_review_report",
		Description: "Submit a concise rolling productivity review report with optional non-destructive follow-up operations.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"headline":             map[string]any{"type": "string"},
				"highlights":           map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"procrastinationNotes": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"nextActions":          map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"suggestedSummary":     map[string]any{"type": "string"},
				"suggestedOps": map[string]any{
					"type":  "array",
					"items": actionOpItemSchema(),
				},
			},
			"required": []string{"headline", "highlights", "procrastinationNotes", "nextActions"},
		},
	}
}
