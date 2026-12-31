package store

import (
	"context"
	"fmt"

	"github.com/egoist/mygo/plugins/sqlite"
	"github.com/futuretea/tickgo/internal/domain"
)

// UndoCompleteResult reports the restored task and whether an auto-spawned recurring
// occurrence was safely removed or retained due to subsequent edits.
type UndoCompleteResult struct {
	Task            domain.Task `json:"task"`
	SpawnedDeleted  bool        `json:"spawnedDeleted"`
	SpawnedRetained bool        `json:"spawnedRetained"`
}

// UndoTaskComplete atomically restores a task to its prior incomplete status (todo or wont_do)
// and cascade-soft-deletes an auto-spawned recurring occurrence only when that occurrence
// and all of its subtasks, tag links, and focus sessions remain unmodified since creation.
func (s *Store) UndoTaskComplete(
	ctx context.Context,
	taskID string,
	spawnedTaskID string,
	expectedSpawnedUpdatedAtMs int64,
	priorStatus domain.TaskStatus,
) (UndoCompleteResult, error) {
	if priorStatus != domain.StatusTodo && priorStatus != domain.StatusWontDo {
		return UndoCompleteResult{}, fmt.Errorf("invalid prior status %q", priorStatus)
	}
	var res UndoCompleteResult
	err := s.db.TransactionFunc(ctx, func(tx *sqlite.Tx) error {
		task, err := getTaskTx(tx, taskID)
		if err != nil {
			return err
		}
		now := domain.NextMonotonicMs(s.nextTimestampMs(), task.UpdatedAtMs)
		task.Status = priorStatus
		if priorStatus == domain.StatusTodo {
			task.CompletedAtMs = nil
		} else if task.CompletedAtMs == nil {
			completed := now
			task.CompletedAtMs = &completed
		}
		task.UpdatedAtMs = now
		task.UpdatedByDevice = s.deviceID

		if err := updateTaskTx(tx, task); err != nil {
			return err
		}
		res.Task = task

		if spawnedTaskID == "" || spawnedTaskID == taskID {
			return nil
		}
		deleted, retained, err := s.undoSpawnedOccurrenceTx(tx, spawnedTaskID, expectedSpawnedUpdatedAtMs)
		if err != nil {
			return err
		}
		res.SpawnedDeleted = deleted
		res.SpawnedRetained = retained
		return nil
	})
	if err != nil {
		return UndoCompleteResult{}, fmt.Errorf("undo task complete: %w", err)
	}
	return res, nil
}

func (s *Store) undoSpawnedOccurrenceTx(tx *sqlite.Tx, spawnedTaskID string, expectedUpdatedAtMs int64) (deleted, retained bool, err error) {
	spawned, found, err := findActiveTaskTx(tx, spawnedTaskID)
	if err != nil || !found {
		return false, false, err
	}
	if spawned.Status != domain.StatusTodo || expectedUpdatedAtMs <= 0 || spawned.UpdatedAtMs != expectedUpdatedAtMs {
		return false, true, nil
	}
	modified, err := hasSpawnedChildrenModifiedTx(tx, spawned.ID, expectedUpdatedAtMs, spawned.UpdatedByDevice)
	if err != nil {
		return false, false, err
	}
	if modified {
		return false, true, nil
	}
	if _, err := softDeleteTaskCascadeTx(tx, s, spawned); err != nil {
		return false, false, err
	}
	return true, false, nil
}

func findActiveTaskTx(tx *sqlite.Tx, id string) (domain.Task, bool, error) {
	rows, err := tx.Query(
		`SELECT `+taskSelectColsWithActiveListFor(true)+`
		FROM tasks t
		`+activeListJoinSQL+`
		WHERE t.id = ? AND t.deleted_at_ms IS NULL`,
		id,
	)
	if err != nil {
		return domain.Task{}, false, err
	}
	if len(rows.Values) == 0 {
		return domain.Task{}, false, nil
	}
	return scanTask(rows.Values[0]), true, nil
}

func hasSpawnedChildrenModifiedTx(tx *sqlite.Tx, taskID string, stampMs int64, deviceID string) (bool, error) {
	subRows, err := tx.Query(
		`SELECT 1 FROM subtasks
		WHERE task_id = ? AND (deleted_at_ms IS NOT NULL OR done != 0 OR updated_at_ms != ? OR updated_by_device != ?)
		LIMIT 1`,
		taskID, stampMs, deviceID,
	)
	if err != nil || len(subRows.Values) > 0 {
		return len(subRows.Values) > 0, err
	}
	tagRows, err := tx.Query(
		`SELECT 1 FROM task_tags
		WHERE task_id = ? AND (deleted_at_ms IS NOT NULL OR updated_at_ms != ? OR updated_by_device != ?)
		LIMIT 1`,
		taskID, stampMs, deviceID,
	)
	if err != nil || len(tagRows.Values) > 0 {
		return len(tagRows.Values) > 0, err
	}
	focusRows, err := tx.Query(
		`SELECT 1 FROM focus_sessions
		WHERE task_id = ? AND deleted_at_ms IS NULL
		LIMIT 1`,
		taskID,
	)
	if err != nil {
		return false, err
	}
	return len(focusRows.Values) > 0, nil
}
