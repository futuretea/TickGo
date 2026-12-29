package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/futuretea/tickgo/internal/client/analytics"
	"github.com/futuretea/tickgo/internal/client/store"
	"github.com/futuretea/tickgo/internal/domain"
)

var errUnknownTool = errors.New("unknown tool")

type toolCallResult struct {
	Content []toolTextContent `json:"content"`
	IsError bool              `json:"isError,omitempty"`
}

type toolTextContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

func parseToolCallParams(rawParams json.RawMessage) (string, json.RawMessage, *rpcError) {
	trimmed := bytes.TrimSpace(rawParams)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return "", nil, &rpcError{Code: -32602, Message: "invalid tools/call params: expected JSON object"}
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &obj); err != nil || obj == nil {
		return "", nil, &rpcError{Code: -32602, Message: fmt.Sprintf("invalid tools/call params: %v", err)}
	}
	name, ok := decodeRequiredString(obj, "name")
	if !ok || strings.TrimSpace(name) == "" {
		return "", nil, &rpcError{Code: -32602, Message: "tool name must be a non-empty string"}
	}
	argsRaw, hasArgs := obj["arguments"]
	if !hasArgs {
		return name, json.RawMessage("{}"), nil
	}
	trimmedArgs := bytes.TrimSpace(argsRaw)
	if len(trimmedArgs) == 0 || trimmedArgs[0] != '{' {
		return "", nil, &rpcError{Code: -32602, Message: "invalid tools/call arguments: expected JSON object"}
	}
	return name, trimmedArgs, nil
}

func (s *Server) handleToolCall(ctx context.Context, rawParams json.RawMessage, errW io.Writer) (any, *rpcError) {
	name, args, rpcErr := parseToolCallParams(rawParams)
	if rpcErr != nil {
		return nil, rpcErr
	}
	if s.readOnly {
		if def, known := lookupToolDefinition(name); known && !def.Annotations.ReadOnlyHint {
			if errW != nil {
				_, _ = fmt.Fprintf(errW, "tickgo-mcp read-only mode blocked write tool %s\n", name)
			}
			return makeReadOnlyToolError(name), nil
		}
	}
	payload, err := s.dispatchTool(ctx, name, args)
	if err != nil {
		if errors.Is(err, errUnknownTool) {
			return nil, &rpcError{Code: -32602, Message: err.Error()}
		}
		if errW != nil {
			_, _ = fmt.Fprintf(errW, "tickgo-mcp tool %s error: %v\n", name, err)
		}
		return makeToolError(err), nil
	}
	return makeToolSuccess(payload), nil
}

func (s *Server) dispatchTool(ctx context.Context, name string, args json.RawMessage) (any, error) {
	switch name {
	case "tickgo_workspace_context":
		return s.toolWorkspaceContext(ctx, args)
	case "tickgo_search_tasks":
		return s.toolSearchTasks(ctx, args)
	case "tickgo_get_task":
		return s.toolGetTask(ctx, args)
	case "tickgo_review_summary":
		return s.toolReviewSummary(ctx, args)
	case "tickgo_quick_add":
		return s.toolQuickAdd(ctx, args)
	case "tickgo_batch_actions":
		return s.toolBatchActions(ctx, args)
	case "tickgo_undo_batch":
		return s.toolUndoBatch(ctx, args)
	default:
		return nil, fmt.Errorf("%w: %q", errUnknownTool, name)
	}
}

func (s *Server) toolWorkspaceContext(ctx context.Context, args json.RawMessage) (any, error) {
	var in analytics.ContextOptions
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	in.Timezone = s.effectiveTimezone(in.Timezone)
	return analytics.BuildWorkspaceContext(ctx, s.store, in)
}

func (s *Server) toolSearchTasks(ctx context.Context, args json.RawMessage) (any, error) {
	var in struct {
		View             string `json:"view"`
		Query            string `json:"query"`
		ListID           string `json:"listId"`
		TagID            string `json:"tagId"`
		IncludeCompleted bool   `json:"includeCompleted"`
		Offset           int    `json:"offset"`
		Limit            int    `json:"limit"`
		Timezone         string `json:"timezone"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	if in.Offset < 0 {
		return nil, fmt.Errorf("%w: offset must be >= 0", store.ErrActionValidation)
	}
	rawView := strings.TrimSpace(in.View)
	view := domain.ViewAll
	if rawView != "" {
		view = domain.SmartView(rawView)
		if !view.Valid() {
			return nil, fmt.Errorf("%w: invalid view %q (expected today, next7, inbox, all, completed, list, or tag)", store.ErrActionValidation, rawView)
		}
	}
	tasks, err := s.store.QueryTasks(ctx, store.TaskFilter{
		View:             view,
		ListID:           in.ListID,
		TagID:            in.TagID,
		SearchQuery:      in.Query,
		IncludeCompleted: in.IncludeCompleted,
		Timezone:         s.effectiveTimezone(in.Timezone),
	})
	if err != nil {
		return nil, err
	}
	limit := in.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	total := len(tasks)
	start := min(in.Offset, total)
	end := start + min(limit, total-start)
	page := tasks[start:end]
	if page == nil {
		page = []store.TaskView{}
	}
	return map[string]any{
		"total":     total,
		"offset":    in.Offset,
		"truncated": end < total,
		"tasks":     page,
	}, nil
}

func (s *Server) toolGetTask(ctx context.Context, args json.RawMessage) (any, error) {
	var in struct {
		TaskID string `json:"taskId"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	if strings.TrimSpace(in.TaskID) == "" {
		return nil, errors.New("taskId is required")
	}
	return s.store.GetTaskDetail(ctx, strings.TrimSpace(in.TaskID))
}

func (s *Server) toolReviewSummary(ctx context.Context, args json.RawMessage) (any, error) {
	var in analytics.ReviewOptions
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	in.Timezone = s.effectiveTimezone(in.Timezone)
	return analytics.BuildReviewSummary(ctx, s.store, in)
}

func (s *Server) toolQuickAdd(ctx context.Context, args json.RawMessage) (any, error) {
	var in struct {
		RawText  string  `json:"rawText"`
		ListID   *string `json:"listId"`
		Timezone string  `json:"timezone"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	res, err := s.store.ApplyActionBatch(ctx, store.ActionBatchInput{
		Source:   "mcp",
		Summary:  fmt.Sprintf("Quick-add: %s", strings.TrimSpace(in.RawText)),
		Timezone: s.effectiveTimezone(in.Timezone),
		Ops: []store.ActionOp{{
			Op:      store.OpQuickAdd,
			RawText: in.RawText,
			ListID:  in.ListID,
		}},
	})
	if err != nil {
		return nil, err
	}
	detail, err := s.store.GetTaskDetail(ctx, res.Effects[0].TargetID)
	if err != nil {
		return res, nil
	}
	return map[string]any{
		"batchId": res.BatchID,
		"task":    detail,
	}, nil
}

func (s *Server) toolBatchActions(ctx context.Context, args json.RawMessage) (any, error) {
	var in struct {
		Summary  string           `json:"summary"`
		DryRun   bool             `json:"dryRun"`
		Timezone string           `json:"timezone"`
		Ops      []store.ActionOp `json:"ops"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	batchIn := store.ActionBatchInput{
		Source:   "mcp",
		Summary:  in.Summary,
		Timezone: s.effectiveTimezone(in.Timezone),
		Ops:      in.Ops,
	}
	if in.DryRun {
		return s.store.PreviewActionBatch(ctx, batchIn)
	}
	return s.store.ApplyActionBatch(ctx, batchIn)
}

func (s *Server) toolUndoBatch(ctx context.Context, args json.RawMessage) (any, error) {
	var in struct {
		BatchID string `json:"batchId"`
		Force   bool   `json:"force"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	return s.store.UndoActionBatch(ctx, in.BatchID, in.Force)
}

func makeToolSuccess(payload any) toolCallResult {
	b, err := json.Marshal(payload)
	if err != nil {
		return makeToolError(fmt.Errorf("encode tool result: %w", err))
	}
	return toolCallResult{
		Content: []toolTextContent{{Type: "text", Text: string(b)}},
	}
}

func makeReadOnlyToolError(toolName string) toolCallResult {
	payload := map[string]any{
		"code":  "read_only_mode",
		"error": fmt.Sprintf("tool %q is disabled because tickgo mcp is running in --read-only mode", toolName),
		"hint":  "Restart MCP without --read-only to enable mutations.",
	}
	b, _ := json.Marshal(payload)
	return toolCallResult{
		Content: []toolTextContent{{Type: "text", Text: string(b)}},
		IsError: true,
	}
}

func makeToolError(err error) toolCallResult {
	code := "error"
	hint := ""
	var conflictErr *store.UndoConflictError
	switch {
	case errors.Is(err, store.ErrUnsupportedActionOp):
		code = "forbidden_action"
		hint = "Permanent deletion ops are forbidden via AI primitives. Use supported non-destructive ops or tickgo_undo_batch."
	case errors.Is(err, store.ErrActionValidation):
		code = "validation_error"
	case errors.As(err, &conflictErr):
		code = "undo_conflict"
		hint = "Entities were modified after this batch. Inspect conflicts or call tickgo_undo_batch with force=true to override."
	case errors.Is(err, store.ErrNoUndoableBatch), errors.Is(err, store.ErrBatchNotFound):
		code = "not_found"
	case errors.Is(err, store.ErrBatchAlreadyUndone):
		code = "already_undone"
	}
	payload := map[string]any{"error": err.Error(), "code": code}
	if hint != "" {
		payload["hint"] = hint
	}
	if conflictErr != nil {
		payload["batchId"] = conflictErr.BatchID
		conflicts := conflictErr.Conflicts
		if conflicts == nil {
			conflicts = []store.UndoConflictItem{}
		}
		payload["conflicts"] = conflicts
	}
	b, _ := json.Marshal(payload)
	return toolCallResult{
		Content: []toolTextContent{{Type: "text", Text: string(b)}},
		IsError: true,
	}
}
