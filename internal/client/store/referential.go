package store

import (
	"github.com/egoist/mygo/plugins/sqlite"
	"github.com/futuretea/tickgo/internal/domain"
	"github.com/futuretea/tickgo/internal/syncproto"
)

const activeListJoinSQL = "LEFT JOIN lists l ON l.id = t.list_id AND l.deleted_at_ms IS NULL"

func (s *Store) taskSelectColsWithActiveList() string {
	return taskSelectColsWithActiveListFor(s.hasTimeBlockCols)
}

func taskSelectColsWithActiveListFor(hasTimeBlock bool) string {
	return taskSelectColsWithExpr("t.", "l.id", hasTimeBlock)
}

func ensureActiveListIDTx(tx *sqlite.Tx, listID *string) error {
	if listID == nil || *listID == "" {
		return nil
	}
	_, err := getListTx(tx, *listID)
	return err
}

func ensureActiveTagIDsTx(tx *sqlite.Tx, tagIDs []string) error {
	seen := make(map[string]bool, len(tagIDs))
	for _, id := range tagIDs {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		if _, err := getTagTx(tx, id); err != nil {
			return err
		}
	}
	return nil
}

func softDeleteTaskCascadeTx(tx *sqlite.Tx, s *Store, task domain.Task) ([]string, error) {
	subRows, err := tx.Query(
		`SELECT id, task_id, title, done, sort_order, updated_at_ms, updated_by_device, deleted_at_ms, server_seq
		FROM subtasks WHERE task_id = ? AND deleted_at_ms IS NULL ORDER BY sort_order ASC, id ASC`,
		task.ID,
	)
	if err != nil {
		return nil, err
	}
	deletedSubIDs := make([]string, 0, len(subRows.Values))
	for _, r := range subRows.Values {
		sub := scanSubtask(r)
		if err := softDeleteSubtaskTx(tx, s, sub); err != nil {
			return nil, err
		}
		deletedSubIDs = append(deletedSubIDs, sub.ID)
	}
	if err := setTaskTagsTx(tx, s, task.ID, nil); err != nil {
		return nil, err
	}
	now := domain.NextMonotonicMs(s.nextTimestampMs(), task.UpdatedAtMs)
	task.DeletedAtMs = &now
	task.UpdatedAtMs = now
	task.UpdatedByDevice = s.deviceID
	if _, err := tx.Execute(
		`UPDATE tasks SET deleted_at_ms = ?, updated_at_ms = ?, updated_by_device = ? WHERE id = ?`,
		now, task.UpdatedAtMs, task.UpdatedByDevice, task.ID,
	); err != nil {
		return nil, err
	}
	if _, err := tx.Execute(`DELETE FROM tasks_fts WHERE task_id = ?`, task.ID); err != nil {
		return nil, err
	}
	if err := enqueueOutboxTx(tx, syncproto.EntityTask, task.ID, task.UpdatedAtMs, task.UpdatedByDevice, task.DeletedAtMs, task); err != nil {
		return nil, err
	}
	return deletedSubIDs, nil
}
