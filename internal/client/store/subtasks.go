package store

import (
	"context"
	"fmt"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
	"github.com/futuretea/tickgo/internal/domain"
	"github.com/futuretea/tickgo/internal/syncproto"
)

// ListSubtasks returns active subtasks for an active taskID ordered by sort_order.
func (s *Store) ListSubtasks(ctx context.Context, taskID string) ([]domain.Subtask, error) {
	rows, err := s.db.Query(ctx, `
		SELECT s.id, s.task_id, s.title, s.done, s.sort_order, s.updated_at_ms, s.updated_by_device, s.deleted_at_ms, s.server_seq
		FROM subtasks s
		JOIN tasks t ON t.id = s.task_id
		WHERE s.task_id = ? AND s.deleted_at_ms IS NULL AND t.deleted_at_ms IS NULL
		ORDER BY s.sort_order ASC, s.id ASC
	`, taskID)
	if err != nil {
		return nil, fmt.Errorf("list subtasks: %w", err)
	}
	out := make([]domain.Subtask, 0, len(rows.Values))
	for _, r := range rows.Values {
		out = append(out, scanSubtask(r))
	}
	return out, nil
}

// CreateSubtask inserts a new checklist item belonging to taskID.
func (s *Store) CreateSubtask(ctx context.Context, taskID, rawTitle string) (domain.Subtask, error) {
	title, err := domain.ValidateSubtaskTitle(rawTitle)
	if err != nil {
		return domain.Subtask{}, err
	}
	var created domain.Subtask
	err = s.db.TransactionFunc(ctx, func(tx *sqlite.Tx) error {
		if _, err := getTaskTx(tx, taskID); err != nil {
			return err
		}
		now := s.nextTimestampMs()
		sub := domain.Subtask{
			ID:        domain.NewIDAt(time.UnixMilli(now)),
			TaskID:    taskID,
			Title:     title,
			SortOrder: now,
			SyncEnvelope: domain.SyncEnvelope{
				UpdatedAtMs:     now,
				UpdatedByDevice: s.deviceID,
			},
		}
		if _, err := tx.Execute(
			`INSERT INTO subtasks (
				id, task_id, title, done, sort_order,
				updated_at_ms, updated_by_device, deleted_at_ms, server_seq
			) VALUES (?, ?, ?, ?, ?, ?, ?, NULL, 0)`,
			sub.ID, sub.TaskID, sub.Title, int64(0), sub.SortOrder,
			sub.UpdatedAtMs, sub.UpdatedByDevice,
		); err != nil {
			return err
		}
		created = sub
		return enqueueOutboxTx(tx, syncproto.EntitySubtask, sub.ID, sub.UpdatedAtMs, sub.UpdatedByDevice, nil, sub)
	})
	if err != nil {
		return domain.Subtask{}, fmt.Errorf("create subtask: %w", err)
	}
	return created, nil
}

// ToggleSubtask flips a subtask's done state.
func (s *Store) ToggleSubtask(ctx context.Context, id string) (domain.Subtask, error) {
	var updated domain.Subtask
	err := s.db.TransactionFunc(ctx, func(tx *sqlite.Tx) error {
		sub, err := getSubtaskTx(tx, id)
		if err != nil {
			return err
		}
		sub.Done = !sub.Done
		sub.UpdatedAtMs = domain.NextMonotonicMs(s.nextTimestampMs(), sub.UpdatedAtMs)
		sub.UpdatedByDevice = s.deviceID
		if _, err := tx.Execute(
			`UPDATE subtasks SET done = ?, updated_at_ms = ?, updated_by_device = ? WHERE id = ?`,
			boolInt(sub.Done), sub.UpdatedAtMs, sub.UpdatedByDevice, id,
		); err != nil {
			return err
		}
		updated = sub
		return enqueueOutboxTx(tx, syncproto.EntitySubtask, sub.ID, sub.UpdatedAtMs, sub.UpdatedByDevice, nil, sub)
	})
	if err != nil {
		return domain.Subtask{}, fmt.Errorf("toggle subtask: %w", err)
	}
	return updated, nil
}

// UpdateSubtaskTitle renames an existing subtask.
func (s *Store) UpdateSubtaskTitle(ctx context.Context, id, rawTitle string) (domain.Subtask, error) {
	title, err := domain.ValidateSubtaskTitle(rawTitle)
	if err != nil {
		return domain.Subtask{}, err
	}
	var updated domain.Subtask
	err = s.db.TransactionFunc(ctx, func(tx *sqlite.Tx) error {
		sub, err := getSubtaskTx(tx, id)
		if err != nil {
			return err
		}
		sub.Title = title
		sub.UpdatedAtMs = domain.NextMonotonicMs(s.nextTimestampMs(), sub.UpdatedAtMs)
		sub.UpdatedByDevice = s.deviceID
		if _, err := tx.Execute(
			`UPDATE subtasks SET title = ?, updated_at_ms = ?, updated_by_device = ? WHERE id = ?`,
			sub.Title, sub.UpdatedAtMs, sub.UpdatedByDevice, id,
		); err != nil {
			return err
		}
		updated = sub
		return enqueueOutboxTx(tx, syncproto.EntitySubtask, sub.ID, sub.UpdatedAtMs, sub.UpdatedByDevice, nil, sub)
	})
	if err != nil {
		return domain.Subtask{}, fmt.Errorf("update subtask: %w", err)
	}
	return updated, nil
}

// DeleteSubtask soft-deletes a subtask and records a tombstone in sync_outbox.
func (s *Store) DeleteSubtask(ctx context.Context, id string) error {
	return s.db.TransactionFunc(ctx, func(tx *sqlite.Tx) error {
		sub, err := getSubtaskTx(tx, id)
		if err != nil {
			return err
		}
		return softDeleteSubtaskTx(tx, s, sub)
	})
}

func softDeleteSubtaskTx(tx *sqlite.Tx, s *Store, sub domain.Subtask) error {
	now := domain.NextMonotonicMs(s.nextTimestampMs(), sub.UpdatedAtMs)
	sub.DeletedAtMs = &now
	sub.UpdatedAtMs = now
	sub.UpdatedByDevice = s.deviceID
	if _, err := tx.Execute(
		`UPDATE subtasks SET deleted_at_ms = ?, updated_at_ms = ?, updated_by_device = ? WHERE id = ?`,
		now, sub.UpdatedAtMs, sub.UpdatedByDevice, sub.ID,
	); err != nil {
		return err
	}
	return enqueueOutboxTx(tx, syncproto.EntitySubtask, sub.ID, sub.UpdatedAtMs, sub.UpdatedByDevice, sub.DeletedAtMs, sub)
}

func getSubtaskTx(tx *sqlite.Tx, id string) (domain.Subtask, error) {
	rows, err := tx.Query(
		`SELECT s.id, s.task_id, s.title, s.done, s.sort_order, s.updated_at_ms, s.updated_by_device, s.deleted_at_ms, s.server_seq
		FROM subtasks s
		JOIN tasks t ON t.id = s.task_id
		WHERE s.id = ? AND s.deleted_at_ms IS NULL AND t.deleted_at_ms IS NULL`,
		id,
	)
	if err != nil {
		return domain.Subtask{}, err
	}
	if len(rows.Values) == 0 {
		return domain.Subtask{}, fmt.Errorf("subtask %q not found", id)
	}
	return scanSubtask(rows.Values[0]), nil
}

func scanSubtask(r []any) domain.Subtask {
	return domain.Subtask{
		ID:        asString(r[0]),
		TaskID:    asString(r[1]),
		Title:     asString(r[2]),
		Done:      asInt64(r[3]) != 0,
		SortOrder: asInt64(r[4]),
		SyncEnvelope: domain.SyncEnvelope{
			UpdatedAtMs:     asInt64(r[5]),
			UpdatedByDevice: asString(r[6]),
			DeletedAtMs:     asInt64Ptr(r[7]),
			ServerSeq:       asInt64(r[8]),
		},
	}
}
