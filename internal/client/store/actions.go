package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
	"github.com/futuretea/tickgo/internal/domain"
)

var errDryRunRollback = errors.New("dry-run rollback")

// PreviewActionBatch validates and dry-runs a batch inside a rolled-back SQLite transaction.
func (s *Store) PreviewActionBatch(ctx context.Context, in ActionBatchInput) (BatchResult, error) {
	return s.runActionBatch(ctx, in, true)
}

// ApplyActionBatch validates and atomically commits a batch along with its local undo ledger.
func (s *Store) ApplyActionBatch(ctx context.Context, in ActionBatchInput) (BatchResult, error) {
	return s.runActionBatch(ctx, in, false)
}

// ListActionBatches returns recent local AI/CLI batches ordered newest first.
func (s *Store) ListActionBatches(ctx context.Context, limit int) ([]ActionBatchSummary, error) {
	return s.listRecentBatchesSafe(ctx, clampInt(limit, 20, 1, MaxActionBatchHistory))
}

type typedRef struct {
	kind string // "list" or "task"
	id   string
}

type batchExecState struct {
	store            *Store
	nowMs            int64
	tzName           string
	refs             map[string]typedRef
	undo             undoPayload
	createdLists     map[string]int
	createdTasks     map[string]int
	spawnedTasks     map[string]int
	createdSubtasks  map[string]int
	modifiedTasks    map[string]int
	modifiedSubtasks map[string]int
}

func newBatchExecState(s *Store, nowMs int64, tzName string) *batchExecState {
	return &batchExecState{
		store:  s,
		nowMs:  nowMs,
		tzName: tzName,
		refs:   map[string]typedRef{},
		undo: undoPayload{
			ModifiedTasks:    []undoModifiedTask{},
			ModifiedSubtasks: []undoModifiedSubtask{},
			CreatedTasks:     []undoCreatedTask{},
			SpawnedTasks:     []undoCreatedTask{},
			CreatedSubtasks:  []undoCreatedSubtask{},
			CreatedLists:     []undoCreatedList{},
		},
		createdLists:     map[string]int{},
		createdTasks:     map[string]int{},
		spawnedTasks:     map[string]int{},
		createdSubtasks:  map[string]int{},
		modifiedTasks:    map[string]int{},
		modifiedSubtasks: map[string]int{},
	}
}

func (s *Store) runActionBatch(ctx context.Context, in ActionBatchInput, dryRun bool) (BatchResult, error) {
	summary := strings.TrimSpace(in.Summary)
	if err := validateActionBatchInput(in, summary); err != nil {
		return BatchResult{}, err
	}
	source := strings.TrimSpace(in.Source)
	if source == "" {
		source = "cli"
	}
	nowMs, tzName, _ := resolveClock(in.NowMs, in.Timezone)

	var result BatchResult
	err := s.db.TransactionFunc(ctx, func(tx *sqlite.Tx) error {
		st := newBatchExecState(s, nowMs, tzName)
		effects := make([]ActionEffect, 0, len(in.Ops))
		for i, op := range in.Ops {
			eff, err := executeActionOpTx(tx, st, i, op)
			if err != nil {
				return fmt.Errorf("op[%d] (%s): %w", i, op.Op, err)
			}
			effects = append(effects, eff)
		}
		result = BatchResult{
			DryRun:  dryRun,
			Summary: summary,
			OpCount: len(in.Ops),
			Effects: effects,
		}
		if dryRun {
			return errDryRunRollback
		}
		batchID, err := persistActionBatchTx(tx, s, source, summary, in.Ops, st.undo)
		if err != nil {
			return err
		}
		result.BatchID = batchID
		return nil
	})
	if errors.Is(err, errDryRunRollback) {
		return result, nil
	}
	if err != nil {
		return BatchResult{}, err
	}
	return result, nil
}

func validateActionBatchInput(in ActionBatchInput, summary string) error {
	if summary == "" {
		return fmt.Errorf("%w: summary cannot be empty", ErrActionValidation)
	}
	if len(in.Ops) == 0 {
		return fmt.Errorf("%w: ops cannot be empty", ErrActionValidation)
	}
	if len(in.Ops) > MaxBatchOps {
		return fmt.Errorf("%w: batch has %d ops (max %d)", ErrActionValidation, len(in.Ops), MaxBatchOps)
	}
	seenRefs := map[string]bool{}
	for i, op := range in.Ops {
		if err := validateSingleActionOp(op, in.Timezone, seenRefs); err != nil {
			return fmt.Errorf("op[%d]: %w", i, err)
		}
	}
	return nil
}

func validateSingleActionOp(op ActionOp, tzName string, seenRefs map[string]bool) error {
	switch op.Op {
	case OpCreateList, OpCreateTask, OpQuickAdd, OpUpdateTask, OpCompleteTask, OpAddSubtasks, OpSetSubtaskDone:
	default:
		return fmt.Errorf("%w: %q", ErrUnsupportedActionOp, op.Op)
	}
	if ref := strings.TrimSpace(op.Ref); ref != "" {
		if strings.HasPrefix(ref, "@") {
			return fmt.Errorf("%w: ref %q must not start with @", ErrActionValidation, ref)
		}
		if seenRefs[ref] {
			return fmt.Errorf("%w: duplicate ref %q", ErrActionValidation, ref)
		}
		seenRefs[ref] = true
	}
	if err := validateScheduleInputs(op, tzName); err != nil {
		return err
	}
	if op.Op == OpUpdateTask {
		return validateUpdateOpStatic(op)
	}
	return nil
}

func validateScheduleInputs(op ActionOp, tzName string) error {
	if op.ClearDue && (op.DueDate != nil || op.DueAtMs != nil) {
		return fmt.Errorf("%w: clearDue cannot be combined with dueDate or dueAtMs", ErrActionValidation)
	}
	if op.DueDate != nil && op.DueAtMs != nil {
		return fmt.Errorf("%w: dueDate and dueAtMs are mutually exclusive", ErrActionValidation)
	}
	if op.DueDate != nil {
		if _, _, err := domain.ParseLocalDueInput(*op.DueDate, tzName); err != nil {
			return fmt.Errorf("%w: %v", ErrActionValidation, err)
		}
	}
	return nil
}

func validateUpdateOpStatic(op ActionOp) error {
	if op.Status != nil && *op.Status == domain.StatusDone {
		return fmt.Errorf("%w: update_task cannot set status=done; use complete_task instead", ErrActionValidation)
	}
	if op.ClearList && op.ListID != nil && strings.TrimSpace(*op.ListID) != "" {
		return fmt.Errorf("%w: clearList cannot be combined with listId", ErrActionValidation)
	}
	if op.ClearTags && (len(op.SetTagIDs) > 0 || len(op.SetTagNames) > 0) {
		return fmt.Errorf("%w: clearTags cannot be combined with setTagIds or setTagNames", ErrActionValidation)
	}
	return nil
}

func persistActionBatchTx(
	tx *sqlite.Tx,
	s *Store,
	source, summary string,
	ops []ActionOp,
	undo undoPayload,
) (string, error) {
	opsJSON, err := json.Marshal(ops)
	if err != nil {
		return "", fmt.Errorf("marshal ops_json: %w", err)
	}
	undoJSON, err := json.Marshal(undo)
	if err != nil {
		return "", fmt.Errorf("marshal undo_json: %w", err)
	}
	now := s.nextTimestampMs()
	batchID := domain.NewIDAt(time.UnixMilli(now))
	if _, err := tx.Execute(
		`INSERT INTO ai_action_batches (
			id, source, summary, op_count, ops_json, undo_json, created_at_ms, undone_at_ms
		) VALUES (?, ?, ?, ?, ?, ?, ?, NULL)`,
		batchID, source, summary, len(ops), string(opsJSON), string(undoJSON), now,
	); err != nil {
		return "", fmt.Errorf("insert ai_action_batches: %w", err)
	}
	if _, err := tx.Execute(`
		DELETE FROM ai_action_batches
		WHERE id NOT IN (
			SELECT id FROM ai_action_batches
			ORDER BY created_at_ms DESC, id DESC
			LIMIT ?
		)
	`, MaxActionBatchHistory); err != nil {
		return "", fmt.Errorf("prune ai_action_batches: %w", err)
	}
	return batchID, nil
}

func (s *Store) listRecentBatchesSafe(ctx context.Context, limit int) ([]ActionBatchSummary, error) {
	exists, err := s.hasTable(ctx, "ai_action_batches")
	if err != nil || !exists {
		return []ActionBatchSummary{}, err
	}
	rows, err := s.db.Query(ctx, `
		SELECT id, source, summary, op_count, created_at_ms, undone_at_ms
		FROM ai_action_batches
		ORDER BY created_at_ms DESC, id DESC
		LIMIT ?
	`, limit)
	if err != nil {
		return nil, fmt.Errorf("list recent action batches: %w", err)
	}
	out := make([]ActionBatchSummary, 0, len(rows.Values))
	for _, r := range rows.Values {
		out = append(out, ActionBatchSummary{
			ID:          asString(r[0]),
			Source:      asString(r[1]),
			Summary:     asString(r[2]),
			OpCount:     int(asInt64(r[3])),
			CreatedAtMs: asInt64(r[4]),
			UndoneAtMs:  asInt64Ptr(r[5]),
		})
	}
	return out, nil
}

func (s *Store) hasTable(ctx context.Context, name string) (bool, error) {
	rows, err := s.db.Query(ctx, `SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = ?`, name)
	if err != nil {
		return false, err
	}
	return len(rows.Values) > 0, nil
}

func resolveClock(nowMs int64, tzName string) (int64, string, *time.Location) {
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	loc := domain.ResolveLocation(tzName)
	resolvedTZ := tzName
	if strings.TrimSpace(resolvedTZ) == "" {
		resolvedTZ = loc.String()
	}
	return nowMs, resolvedTZ, loc
}

func clampInt(val, def, minV, maxV int) int {
	if val <= 0 {
		return def
	}
	return max(minV, min(val, maxV))
}
