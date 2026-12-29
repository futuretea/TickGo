package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"charm.land/fantasy"
	"github.com/futuretea/tickgo/internal/client/analytics"
	"github.com/futuretea/tickgo/internal/client/store"
)

const (
	maxCaptureInputBytes = 32 << 10
	maxExtraInputBytes   = 4 << 10
)

var (
	// ErrAIDisabled is returned when an inference workflow is called while AI is disabled.
	ErrAIDisabled = errors.New("AI assistant is disabled; enable it in AI Settings first")
	// ErrInvalidAIInput is returned when request input violates bounds or requirements.
	ErrInvalidAIInput = errors.New("invalid AI request input")
)

// CaptureRequest asks AI to convert raw messy notes into structured TickGo tasks.
type CaptureRequest struct {
	RawText  string  `json:"rawText"`
	Timezone string  `json:"timezone,omitempty"`
	ListID   *string `json:"listId,omitempty"`
}

// ScheduleRequest asks AI to plan overdue/unscheduled tasks against upcoming calendar load.
type ScheduleRequest struct {
	HorizonDays int    `json:"horizonDays,omitempty"`
	Timezone    string `json:"timezone,omitempty"`
	ListID      string `json:"listId,omitempty"`
	Goal        string `json:"goal,omitempty"`
}

// BreakdownRequest asks AI to break a task into actionable subtasks with Pomodoro guidance.
type BreakdownRequest struct {
	TaskID       string `json:"taskId"`
	Timezone     string `json:"timezone,omitempty"`
	ExtraContext string `json:"extraContext,omitempty"`
}

// ReviewRequest asks AI to generate a narrative review and optional follow-up action proposal.
type ReviewRequest struct {
	Days     int    `json:"days,omitempty"`
	Timezone string `json:"timezone,omitempty"`
	ListID   string `json:"listId,omitempty"`
}

// ProposalItemView presents field-level diff details and high-impact warnings for one planned op.
type ProposalItemView struct {
	Index              int                `json:"index"`
	Op                 store.ActionOpKind `json:"op"`
	Badge              string             `json:"badge"`
	TargetTitle        string             `json:"targetTitle"`
	Details            []string           `json:"details"`
	HighImpactWarnings []string           `json:"highImpactWarnings,omitempty"`
}

// BreakdownAdvice provides bounded Pomodoro duration guidance for ProposeBreakdown.
type BreakdownAdvice struct {
	RecommendedFocusMinutes int    `json:"recommendedFocusMinutes"`
	EstimatedPomodoros      int    `json:"estimatedPomodoros"`
	FocusTip                string `json:"focusTip,omitempty"`
}

// AIProposal is a stateless, PreviewActionBatch-validated change proposal awaiting user confirmation.
type AIProposal struct {
	Kind             string                 `json:"kind"`
	AssistantMessage string                 `json:"assistantMessage"`
	Summary          string                 `json:"summary"`
	Reasoning        string                 `json:"reasoning,omitempty"`
	Items            []ProposalItemView     `json:"items"`
	Plan             store.ActionBatchInput `json:"plan"`
	Preview          store.BatchResult      `json:"preview"`
	BreakdownAdvice  *BreakdownAdvice       `json:"breakdownAdvice,omitempty"`
}

// AIReviewReport summarizes recent completions, Pomodoro focus, procrastination signals, and optional actions.
type AIReviewReport struct {
	PeriodStartDate       string      `json:"periodStartDate"`
	PeriodEndDate         string      `json:"periodEndDate"`
	Headline              string      `json:"headline"`
	Reasoning             string      `json:"reasoning,omitempty"`
	Highlights            []string    `json:"highlights"`
	ProcrastinationNotes  []string    `json:"procrastinationNotes"`
	NextActions           []string    `json:"nextActions"`
	SuggestedProposal     *AIProposal `json:"suggestedProposal,omitempty"`
	SuggestedProposalNote string      `json:"suggestedProposalNote,omitempty"`
}

// UndoBatchOutcome carries either a successful undo result or a structured post-batch conflict across MyGo IPC.
type UndoBatchOutcome struct {
	Undone   bool                     `json:"undone"`
	Result   *store.UndoResult        `json:"result,omitempty"`
	Conflict *store.UndoConflictError `json:"conflict,omitempty"`
}

// Engine coordinates AI configuration, charm.land/fantasy provider calls, and Slice 1 Store primitives.
type Engine struct {
	store      *store.Store
	secrets    SecretStore
	httpClient *http.Client
	cfgMu      sync.Mutex
}

// NewEngine constructs an AI Engine with redirect-disabled, bounded HTTP transport.
func NewEngine(st *store.Store, secrets SecretStore, httpClient *http.Client) *Engine {
	if httpClient == nil {
		httpClient = newSafeHTTPClient()
	}
	return &Engine{store: st, secrets: secrets, httpClient: httpClient}
}

// TestConnection validates endpoint settings via the selected provider's native SDK without leaking keys across origins.
func (e *Engine) TestConnection(ctx context.Context, in ConnectionTestInput) (ConnectionTestResult, error) {
	if !in.Preset.Valid() {
		return ConnectionTestResult{}, fmt.Errorf("%w: invalid provider preset %q", ErrInvalidAIInput, in.Preset)
	}
	normURL, origin, err := ValidateBaseURL(in.BaseURL)
	if err != nil {
		return ConnectionTestResult{}, err
	}
	modelID := strings.TrimSpace(in.Model)
	if modelID == "" {
		return ConnectionTestResult{}, fmt.Errorf("%w: model name cannot be empty", ErrInvalidAIInput)
	}

	e.cfgMu.Lock()
	saved, loadErr := e.loadStoredConfig(ctx)
	e.cfgMu.Unlock()
	if loadErr != nil {
		return ConnectionTestResult{}, loadErr
	}
	apiKey, err := e.resolveAPIKeyForOrigin(saved, in.Preset, origin, in.APIKey)
	if err != nil {
		return ConnectionTestResult{}, err
	}

	testCtx, cancel := context.WithTimeout(ctx, connectionTestTimeout)
	defer cancel()
	httpClient := newPinnedHTTPClient(e.httpClient, in.Preset, origin, apiKey, MaxResponseBytes, connectionTestTimeout)
	model, err := buildLanguageModel(testCtx, in.Preset, normURL, modelID, apiKey, httpClient)
	if err != nil {
		if errors.Is(err, ErrInvalidAIInput) {
			return ConnectionTestResult{}, err
		}
		return ConnectionTestResult{}, fmt.Errorf("initialize provider: %s", sanitizeErrorMessage(err, apiKey))
	}

	start := time.Now()
	maxTok := int64(16)
	_, err = model.Generate(testCtx, fantasy.Call{
		Prompt: fantasy.Prompt{
			fantasy.NewSystemMessage("Reply with ok."),
			fantasy.NewUserMessage("ping"),
		},
		MaxOutputTokens: &maxTok,
	})
	if err != nil {
		return ConnectionTestResult{}, fmt.Errorf("AI connection test failed: %s", sanitizeErrorMessage(err, apiKey))
	}
	return ConnectionTestResult{
		OK:        true,
		Model:     modelID,
		LatencyMs: time.Since(start).Milliseconds(),
		Message:   "连接成功",
	}, nil
}

// ProposeCapture converts messy text into a PreviewActionBatch-validated proposal without mutating SQLite.
func (e *Engine) ProposeCapture(ctx context.Context, req CaptureRequest) (AIProposal, error) {
	return e.ProposeCaptureStream(ctx, req, nil)
}

// ProposeCaptureStream streams progress/reasoning events while producing a PreviewActionBatch-validated capture proposal.
func (e *Engine) ProposeCaptureStream(ctx context.Context, req CaptureRequest, emit StreamSink) (AIProposal, error) {
	rawText := strings.TrimSpace(req.RawText)
	if rawText == "" {
		return AIProposal{}, fmt.Errorf("%w: rawText cannot be empty", ErrInvalidAIInput)
	}
	if len(rawText) > maxCaptureInputBytes {
		return AIProposal{}, fmt.Errorf("%w: rawText exceeds %d bytes", ErrInvalidAIInput, maxCaptureInputBytes)
	}
	ep, err := e.requireEnabledEndpoint(ctx)
	if err != nil {
		return AIProposal{}, err
	}
	wsCtx, err := analytics.BuildWorkspaceContext(ctx, e.store, analytics.ContextOptions{Timezone: req.Timezone, HorizonDays: 7, MaxPerBucket: 5})
	if err != nil {
		return AIProposal{}, err
	}
	sys, user := buildCapturePrompts(wsCtx, rawText, req.ListID)
	payload, reasoning, err := e.streamStructuredCall(ctx, ep.preset, ep.normURL, ep.origin, ep.model, ep.apiKey, sys, user, proposalFunctionTool(), emit)
	if err != nil {
		return AIProposal{}, err
	}
	return e.decodeAndPreviewProposal(ctx, "capture", req.Timezone, payload, reasoning, false)
}

// ProposeSchedule generates a balanced schedule proposal across overdue, today, and unscheduled tasks.
func (e *Engine) ProposeSchedule(ctx context.Context, req ScheduleRequest) (AIProposal, error) {
	return e.ProposeScheduleStream(ctx, req, nil)
}

// ProposeScheduleStream streams progress/reasoning events while producing a validated schedule proposal.
func (e *Engine) ProposeScheduleStream(ctx context.Context, req ScheduleRequest, emit StreamSink) (AIProposal, error) {
	if len(req.Goal) > maxExtraInputBytes {
		return AIProposal{}, fmt.Errorf("%w: goal exceeds %d bytes", ErrInvalidAIInput, maxExtraInputBytes)
	}
	ep, err := e.requireEnabledEndpoint(ctx)
	if err != nil {
		return AIProposal{}, err
	}
	wsCtx, err := analytics.BuildWorkspaceContext(ctx, e.store, analytics.ContextOptions{
		Timezone:     req.Timezone,
		HorizonDays:  req.HorizonDays,
		ListID:       req.ListID,
		MaxPerBucket: 30,
	})
	if err != nil {
		return AIProposal{}, err
	}
	sys, user := buildSchedulePrompts(wsCtx, req.Goal)
	payload, reasoning, err := e.streamStructuredCall(ctx, ep.preset, ep.normURL, ep.origin, ep.model, ep.apiKey, sys, user, proposalFunctionTool(), emit)
	if err != nil {
		return AIProposal{}, err
	}
	return e.decodeAndPreviewProposal(ctx, "schedule", req.Timezone, payload, reasoning, false)
}

// ProposeBreakdown breaks an existing task into actionable subtasks with bounded Pomodoro advice.
func (e *Engine) ProposeBreakdown(ctx context.Context, req BreakdownRequest) (AIProposal, error) {
	return e.ProposeBreakdownStream(ctx, req, nil)
}

// ProposeBreakdownStream streams progress/reasoning events while producing a task breakdown proposal.
func (e *Engine) ProposeBreakdownStream(ctx context.Context, req BreakdownRequest, emit StreamSink) (AIProposal, error) {
	taskID := strings.TrimSpace(req.TaskID)
	if taskID == "" {
		return AIProposal{}, fmt.Errorf("%w: taskId is required", ErrInvalidAIInput)
	}
	if len(req.ExtraContext) > maxExtraInputBytes {
		return AIProposal{}, fmt.Errorf("%w: extraContext exceeds %d bytes", ErrInvalidAIInput, maxExtraInputBytes)
	}
	ep, err := e.requireEnabledEndpoint(ctx)
	if err != nil {
		return AIProposal{}, err
	}
	detail, err := e.store.GetTaskDetail(ctx, taskID)
	if err != nil {
		return AIProposal{}, err
	}
	wsCtx, err := analytics.BuildWorkspaceContext(ctx, e.store, analytics.ContextOptions{Timezone: req.Timezone, HorizonDays: 1, MaxPerBucket: 1})
	if err != nil {
		return AIProposal{}, err
	}
	sys, user := buildBreakdownPrompts(detail, wsCtx.TodayDate, wsCtx.Timezone, req.ExtraContext)
	payload, reasoning, err := e.streamStructuredCall(ctx, ep.preset, ep.normURL, ep.origin, ep.model, ep.apiKey, sys, user, breakdownFunctionTool(), emit)
	if err != nil {
		return AIProposal{}, err
	}
	return e.decodeAndPreviewProposal(ctx, "breakdown", req.Timezone, payload, reasoning, true)
}

// GenerateReview synthesizes a narrative review report plus an optional PreviewActionBatch-validated follow-up proposal.
func (e *Engine) GenerateReview(ctx context.Context, req ReviewRequest) (AIReviewReport, error) {
	return e.GenerateReviewStream(ctx, req, nil)
}

// GenerateReviewStream streams progress/reasoning events while generating a rolling review report.
func (e *Engine) GenerateReviewStream(ctx context.Context, req ReviewRequest, emit StreamSink) (AIReviewReport, error) {
	ep, err := e.requireEnabledEndpoint(ctx)
	if err != nil {
		return AIReviewReport{}, err
	}
	rev, err := analytics.BuildReviewSummary(ctx, e.store, analytics.ReviewOptions{
		Timezone: req.Timezone,
		Days:     req.Days,
		ListID:   req.ListID,
	})
	if err != nil {
		return AIReviewReport{}, err
	}
	sys, user := buildReviewPrompts(rev)
	payload, reasoning, err := e.streamStructuredCall(ctx, ep.preset, ep.normURL, ep.origin, ep.model, ep.apiKey, sys, user, reviewFunctionTool(), emit)
	if err != nil {
		return AIReviewReport{}, err
	}
	return e.decodeReviewReport(ctx, rev, req.Timezone, payload, reasoning)
}

// ApplyProposal commits a previously confirmed plan atomically under source="ai".
func (e *Engine) ApplyProposal(ctx context.Context, plan store.ActionBatchInput) (store.BatchResult, error) {
	plan.Source = "ai"
	return e.store.ApplyActionBatch(ctx, plan)
}

// UndoBatch reverses a recorded batch and returns a structured UndoBatchOutcome for MyGo IPC.
func (e *Engine) UndoBatch(ctx context.Context, batchID string, force bool) (UndoBatchOutcome, error) {
	res, err := e.store.UndoActionBatch(ctx, batchID, force)
	if err != nil {
		var conflictErr *store.UndoConflictError
		if errors.As(err, &conflictErr) {
			return UndoBatchOutcome{Undone: false, Conflict: conflictErr}, nil
		}
		return UndoBatchOutcome{}, err
	}
	return UndoBatchOutcome{Undone: true, Result: &res}, nil
}

// ListRecentBatches returns recent local action batches ordered newest first.
func (e *Engine) ListRecentBatches(ctx context.Context, limit int) ([]store.ActionBatchSummary, error) {
	return e.store.ListActionBatches(ctx, limit)
}

type resolvedEndpoint struct {
	preset  ProviderPreset
	normURL *url.URL
	origin  string
	model   string
	apiKey  string
}

func (e *Engine) requireEnabledEndpoint(ctx context.Context) (resolvedEndpoint, error) {
	e.cfgMu.Lock()
	cfg, err := e.loadStoredConfig(ctx)
	e.cfgMu.Unlock()
	if err != nil {
		return resolvedEndpoint{}, err
	}
	if !cfg.Enabled {
		return resolvedEndpoint{}, ErrAIDisabled
	}
	normURL, origin, err := ValidateBaseURL(cfg.BaseURL)
	if err != nil {
		return resolvedEndpoint{}, err
	}
	model := strings.TrimSpace(cfg.Model)
	if model == "" {
		return resolvedEndpoint{}, fmt.Errorf("%w: model name is not configured", ErrInvalidAIInput)
	}
	apiKey, err := e.resolveAPIKeyForOrigin(cfg, cfg.Preset, origin, "")
	if err != nil {
		return resolvedEndpoint{}, err
	}
	return resolvedEndpoint{
		preset:  cfg.Preset,
		normURL: normURL,
		origin:  origin,
		model:   model,
		apiKey:  apiKey,
	}, nil
}

type llmProposalJSON struct {
	AssistantMessage        string           `json:"assistantMessage"`
	Summary                 string           `json:"summary"`
	Ops                     []store.ActionOp `json:"ops"`
	RecommendedFocusMinutes int              `json:"recommendedFocusMinutes"`
	EstimatedPomodoros      int              `json:"estimatedPomodoros"`
	FocusTip                string           `json:"focusTip"`
}

func (e *Engine) decodeAndPreviewProposal(
	ctx context.Context,
	kind, tzName, rawJSON, reasoning string,
	withBreakdownAdvice bool,
) (AIProposal, error) {
	var parsed llmProposalJSON
	if err := json.Unmarshal([]byte(rawJSON), &parsed); err != nil {
		return AIProposal{}, fmt.Errorf("parse AI proposal JSON: %w", err)
	}
	prop, err := e.buildValidatedProposal(ctx, kind, tzName, parsed, withBreakdownAdvice)
	if err != nil {
		return AIProposal{}, err
	}
	prop.Reasoning = reasoning
	return prop, nil
}

func (e *Engine) buildValidatedProposal(
	ctx context.Context,
	kind, tzName string,
	parsed llmProposalJSON,
	withBreakdownAdvice bool,
) (AIProposal, error) {
	summary := strings.TrimSpace(parsed.Summary)
	if summary == "" {
		summary = "AI 提案"
	}
	plan := store.ActionBatchInput{
		Source:   "ai",
		Summary:  summary,
		Timezone: tzName,
		Ops:      parsed.Ops,
	}
	preview, err := e.store.PreviewActionBatch(ctx, plan)
	if err != nil {
		return AIProposal{}, err
	}
	prop := AIProposal{
		Kind:             kind,
		AssistantMessage: strings.TrimSpace(parsed.AssistantMessage),
		Summary:          summary,
		Items:            buildProposalItems(ctx, e.store, plan, preview),
		Plan:             plan,
		Preview:          preview,
	}
	if withBreakdownAdvice {
		mins := parsed.RecommendedFocusMinutes
		if mins <= 0 {
			mins = 25
		}
		mins = max(5, min(mins, 120))
		pomos := parsed.EstimatedPomodoros
		if pomos <= 0 {
			pomos = 1
		}
		pomos = max(1, min(pomos, 12))
		prop.BreakdownAdvice = &BreakdownAdvice{
			RecommendedFocusMinutes: mins,
			EstimatedPomodoros:      pomos,
			FocusTip:                strings.TrimSpace(parsed.FocusTip),
		}
	}
	return prop, nil
}

func (e *Engine) decodeReviewReport(
	ctx context.Context,
	rev analytics.ReviewSummary,
	tzName, rawJSON, reasoning string,
) (AIReviewReport, error) {
	var parsed struct {
		Headline             string           `json:"headline"`
		Highlights           []string         `json:"highlights"`
		ProcrastinationNotes []string         `json:"procrastinationNotes"`
		NextActions          []string         `json:"nextActions"`
		SuggestedSummary     string           `json:"suggestedSummary"`
		SuggestedOps         []store.ActionOp `json:"suggestedOps"`
	}
	if err := json.Unmarshal([]byte(rawJSON), &parsed); err != nil {
		return AIReviewReport{}, fmt.Errorf("parse AI review JSON: %w", err)
	}
	report := AIReviewReport{
		PeriodStartDate:      rev.PeriodStartDate,
		PeriodEndDate:        rev.PeriodEndDate,
		Headline:             strings.TrimSpace(parsed.Headline),
		Reasoning:            reasoning,
		Highlights:           nonNilStrings(parsed.Highlights),
		ProcrastinationNotes: nonNilStrings(parsed.ProcrastinationNotes),
		NextActions:          nonNilStrings(parsed.NextActions),
	}
	if len(parsed.SuggestedOps) > 0 {
		prop, pErr := e.buildValidatedProposal(ctx, "review", tzName, llmProposalJSON{
			Summary: parsed.SuggestedSummary,
			Ops:     parsed.SuggestedOps,
		}, false)
		if pErr != nil {
			report.SuggestedProposalNote = fmt.Sprintf("模型附带的建议操作未通过安全校验（已自动忽略，仅保留复盘正文）：%v", pErr)
		} else {
			report.SuggestedProposal = &prop
		}
	}
	return report, nil
}

func nonNilStrings(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}
