package service

import (
	"context"

	"github.com/futuretea/tickgo/internal/client/ai"
	"github.com/futuretea/tickgo/internal/client/store"
)

// AIService exposes local-first BYOK/Ollama AI configuration, proposals, confirmed writes, and batch undo to the WebView.
type AIService struct {
	engine   *ai.Engine
	onMutate MutationNotifier
}

// NewAIService constructs an AIService wrapping an AI engine and mutation notifier.
func NewAIService(eng *ai.Engine, onMutate MutationNotifier) *AIService {
	return &AIService{engine: eng, onMutate: onMutate}
}

// GetConfig returns the non-secret AI configuration view without exposing any API key.
func (s *AIService) GetConfig(ctx context.Context) (ai.ConfigView, error) {
	return s.engine.GetConfig(ctx)
}

// SaveConfig persists non-secret settings to sync_meta and API keys strictly to OS Keychain.
// Local AI config is never synced, so this intentionally does not invoke onMutate.
func (s *AIService) SaveConfig(ctx context.Context, in ai.SaveConfigInput) (ai.ConfigView, error) {
	return s.engine.SaveConfig(ctx, in)
}

// TestConnection validates endpoint reachability without leaking saved keys across origins.
func (s *AIService) TestConnection(ctx context.Context, in ai.ConnectionTestInput) (ai.ConnectionTestResult, error) {
	return s.engine.TestConnection(ctx, in)
}

// ProposeCapture generates a PreviewActionBatch-validated capture proposal without writing to SQLite.
func (s *AIService) ProposeCapture(ctx context.Context, req ai.CaptureRequest) (ai.AIProposal, error) {
	return s.engine.ProposeCapture(ctx, req)
}

// ProposeSchedule generates a PreviewActionBatch-validated schedule proposal without writing to SQLite.
func (s *AIService) ProposeSchedule(ctx context.Context, req ai.ScheduleRequest) (ai.AIProposal, error) {
	return s.engine.ProposeSchedule(ctx, req)
}

// ProposeBreakdown generates a PreviewActionBatch-validated subtask breakdown with Pomodoro guidance.
func (s *AIService) ProposeBreakdown(ctx context.Context, req ai.BreakdownRequest) (ai.AIProposal, error) {
	return s.engine.ProposeBreakdown(ctx, req)
}

// GenerateReview creates a rolling completion/focus/procrastination review report with optional action proposal.
func (s *AIService) GenerateReview(ctx context.Context, req ai.ReviewRequest) (ai.AIReviewReport, error) {
	return s.engine.GenerateReview(ctx, req)
}

// ApplyProposal atomically commits a user-confirmed proposal and triggers workspace refresh + sync.
func (s *AIService) ApplyProposal(ctx context.Context, plan store.ActionBatchInput) (store.BatchResult, error) {
	res, err := s.engine.ApplyProposal(ctx, plan)
	if err != nil {
		return store.BatchResult{}, err
	}
	emitDataChanged("ai", s.onMutate)
	return res, nil
}

// UndoBatch reverses a recorded batch and broadcasts refresh only when undone=true.
func (s *AIService) UndoBatch(ctx context.Context, batchID string, force bool) (ai.UndoBatchOutcome, error) {
	outcome, err := s.engine.UndoBatch(ctx, batchID, force)
	if err != nil {
		return ai.UndoBatchOutcome{}, err
	}
	if outcome.Undone {
		emitDataChanged("ai", s.onMutate)
	}
	return outcome, nil
}

// ListRecentBatches returns recent local AI/CLI batches for one-click undo in the AI panel.
func (s *AIService) ListRecentBatches(ctx context.Context, limit int) ([]store.ActionBatchSummary, error) {
	return s.engine.ListRecentBatches(ctx, limit)
}
