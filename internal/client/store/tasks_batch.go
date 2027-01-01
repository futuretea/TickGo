package store

import (
	"context"
	"fmt"
	"strings"

	"github.com/egoist/mygo/plugins/sqlite"
	"github.com/futuretea/tickgo/internal/domain"
)

// BatchTaskPatch describes a single conditional task update inside BatchUpdateTasks.
type BatchTaskPatch struct {
	ID                  string          `json:"id"`
	Patch               TaskUpdateInput `json:"patch"`
	RequireTodo         bool            `json:"requireTodo,omitempty"`
	ExpectedUpdatedAtMs *int64          `json:"expectedUpdatedAtMs,omitempty"`
}

// BatchUpdateResult reports tasks updated in a batch and task IDs skipped by conditional guards.
type BatchUpdateResult struct {
	Updated    []domain.Task `json:"updated"`
	SkippedIDs []string      `json:"skippedIds"`
}

// BatchUpdateTasks applies conditional partial updates to multiple tasks atomically in one transaction.
// Missing, soft-deleted, non-todo (when RequireTodo is set), or version-mismatched rows are recorded
// in SkippedIDs without aborting remaining items; validation or database errors roll back the batch.
func (s *Store) BatchUpdateTasks(ctx context.Context, patches []BatchTaskPatch) (BatchUpdateResult, error) {
	res := BatchUpdateResult{
		Updated:    []domain.Task{},
		SkippedIDs: []string{},
	}
	if len(patches) == 0 {
		return res, nil
	}

	err := s.db.TransactionFunc(ctx, func(tx *sqlite.Tx) error {
		updated := make([]domain.Task, 0, len(patches))
		skipped := make([]string, 0)

		for _, item := range patches {
			if strings.TrimSpace(item.ID) == "" {
				return fmt.Errorf("task id is required")
			}
			task, found, err := findActiveTaskTx(tx, item.ID)
			if err != nil {
				return err
			}
			if !found || shouldSkipBatchItem(task, item) {
				skipped = append(skipped, item.ID)
				continue
			}
			if err := applyTaskPatch(&task, item.Patch); err != nil {
				return err
			}
			if err := ensureActiveListIDTx(tx, task.ListID); err != nil {
				return err
			}
			now := domain.NextMonotonicMs(s.nextTimestampMs(), task.UpdatedAtMs)
			task.UpdatedAtMs = now
			task.UpdatedByDevice = s.deviceID

			if err := updateTaskTx(tx, task); err != nil {
				return err
			}
			updated = append(updated, task)
		}

		res.Updated = updated
		res.SkippedIDs = skipped
		return nil
	})
	if err != nil {
		return BatchUpdateResult{}, fmt.Errorf("batch update tasks: %w", err)
	}
	return res, nil
}

func shouldSkipBatchItem(task domain.Task, item BatchTaskPatch) bool {
	if item.RequireTodo && task.Status != domain.StatusTodo {
		return true
	}
	if item.ExpectedUpdatedAtMs != nil && task.UpdatedAtMs != *item.ExpectedUpdatedAtMs {
		return true
	}
	return false
}
