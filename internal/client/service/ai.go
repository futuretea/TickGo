package service

import (
	"context"

	"github.com/egoist/mygo"
	"github.com/futuretea/tickgo/internal/client/ai"
	"github.com/futuretea/tickgo/internal/client/store"
)

// AIService exposes local-first multi-provider AI configuration, dynamic model discovery,
// streaming structured proposals, confirmed writes, and batch undo to the WebView.
type AIService struct {
	engine   *ai.Engine
	onMutate MutationNotifier
}

// NewAIService constructs an AIService wrapping an AI engine and mutation notifier.
func NewAIService(eng *ai.Engine, onMutate MutationNotifier) *AIService {
	return &AIService{engine: eng, onMutate: onMutate}
}

func makeStreamSink(ch *mygo.Channel[ai.StreamEvent]) ai.StreamSink {
	if ch == nil {
		return nil
	}
	return func(ev ai.StreamEvent) {
		_ = ch.Send(ev)
	}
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

// ListModels fetches live available models from the selected provider endpoint without cross-origin key leakage.
func (s *AIService) ListModels(ctx context.Context, in ai.ListModelsInput) ([]ai.ModelInfo, error) {
	return s.engine.ListModels(ctx, in)
}

// ProposeCapture streams reasoning/progress events and returns a PreviewActionBatch-validated capture proposal.
func (s *AIService) ProposeCapture(ctx context.Context, req ai.CaptureRequest, stream *mygo.Channel[ai.StreamEvent]) (ai.AIProposal, error) {
	return s.engine.ProposeCaptureStream(ctx, req, makeStreamSink(stream))
}

// ProposeSchedule streams reasoning/progress events and returns a validated schedule proposal.
func (s *AIService) ProposeSchedule(ctx context.Context, req ai.ScheduleRequest, stream *mygo.Channel[ai.StreamEvent]) (ai.AIProposal, error) {
	return s.engine.ProposeScheduleStream(ctx, req, makeStreamSink(stream))
}

// ProposeBreakdown streams reasoning/progress events and returns a subtask breakdown with Pomodoro guidance.
func (s *AIService) ProposeBreakdown(ctx context.Context, req ai.BreakdownRequest, stream *mygo.Channel[ai.StreamEvent]) (ai.AIProposal, error) {
	return s.engine.ProposeBreakdownStream(ctx, req, makeStreamSink(stream))
}

// GenerateReview streams reasoning/progress events and returns a rolling review report with optional proposal.
func (s *AIService) GenerateReview(ctx context.Context, req ai.ReviewRequest, stream *mygo.Channel[ai.StreamEvent]) (ai.AIReviewReport, error) {
	return s.engine.GenerateReviewStream(ctx, req, makeStreamSink(stream))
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
