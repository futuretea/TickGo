package store

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strings"

	"github.com/egoist/mygo/plugins/sqlite"
	"github.com/futuretea/tickgo/internal/domain"
	"github.com/futuretea/tickgo/internal/syncproto"
)

// UndoActionBatch atomically reverses a recorded batch (or the latest non-undone batch when batchID is empty).
func (s *Store) UndoActionBatch(ctx context.Context, batchID string, force bool) (UndoResult, error) {
	var res UndoResult
	err := s.db.TransactionFunc(ctx, func(tx *sqlite.Tx) error {
		id, summary, payload, err := loadBatchForUndoTx(tx, strings.TrimSpace(batchID))
		if err != nil {
			return err
		}
		if !force {
			conflicts, err := checkUndoConflictsTx(tx, payload)
			if err != nil {
				return err
			}
			if len(conflicts) > 0 {
				return &UndoConflictError{BatchID: id, Conflicts: conflicts}
			}
		}
		res = UndoResult{
			BatchID:          id,
			Summary:          summary,
			Forced:           force,
			RestoredTasks:    []string{},
			RestoredSubtasks: []string{},
			DeletedTasks:     []string{},
			DeletedSubtasks:  []string{},
			DeletedLists:     []string{},
		}
		if err := applyUndoPayloadTx(tx, s, payload, &res); err != nil {
			return err
		}
		now := s.nextTimestampMs()
		_, err = tx.Execute(`UPDATE ai_action_batches SET undone_at_ms = ? WHERE id = ?`, now, id)
		return err
	})
	if err != nil {
		return UndoResult{}, err
	}
	return res, nil
}

func loadBatchForUndoTx(tx *sqlite.Tx, batchID string) (string, string, undoPayload, error) {
	var rows sqlite.Rows
	var err error
	if batchID == "" {
		rows, err = tx.Query(`
			SELECT id, summary, undo_json, undone_at_ms
			FROM ai_action_batches
			WHERE undone_at_ms IS NULL
			ORDER BY created_at_ms DESC, id DESC
			LIMIT 1
		`)
		if err != nil {
			return "", "", undoPayload{}, err
		}
		if len(rows.Values) == 0 {
			return "", "", undoPayload{}, ErrNoUndoableBatch
		}
	} else {
		rows, err = tx.Query(`SELECT id, summary, undo_json, undone_at_ms FROM ai_action_batches WHERE id = ?`, batchID)
		if err != nil {
			return "", "", undoPayload{}, err
		}
		if len(rows.Values) == 0 {
			return "", "", undoPayload{}, fmt.Errorf("%w: %s", ErrBatchNotFound, batchID)
		}
	}
	r := rows.Values[0]
	if r[3] != nil {
		return "", "", undoPayload{}, fmt.Errorf("%w: %s", ErrBatchAlreadyUndone, asString(r[0]))
	}
	var payload undoPayload
	if err := json.Unmarshal([]byte(asString(r[2])), &payload); err != nil {
		return "", "", undoPayload{}, fmt.Errorf("decode undo payload: %w", err)
	}
	return asString(r[0]), asString(r[1]), payload, nil
}

func checkUndoConflictsTx(tx *sqlite.Tx, p undoPayload) ([]UndoConflictItem, error) {
	conflicts := make([]UndoConflictItem, 0)
	var err error
	if conflicts, err = checkModifiedTasksConflictsTx(tx, p.ModifiedTasks, conflicts); err != nil {
		return nil, err
	}
	if conflicts, err = checkSubtaskUndoConflictsTx(tx, p.ModifiedSubtasks, p.CreatedSubtasks, conflicts); err != nil {
		return nil, err
	}
	allCreated := append(append([]undoCreatedTask{}, p.CreatedTasks...), p.SpawnedTasks...)
	if conflicts, err = checkCreatedTasksConflictsTx(tx, allCreated, conflicts); err != nil {
		return nil, err
	}
	return checkCreatedListsConflictsTx(tx, p, conflicts)
}

func checkModifiedTasksConflictsTx(tx *sqlite.Tx, items []undoModifiedTask, out []UndoConflictItem) ([]UndoConflictItem, error) {
	for _, m := range items {
		curr, err := getTaskTx(tx, m.TaskID)
		if err != nil {
			if !isRowNotFoundErr(err) {
				return nil, err
			}
			out = append(out, UndoConflictItem{EntityType: "task", EntityID: m.TaskID, Reason: "task deleted after batch"})
			continue
		}
		if curr.UpdatedAtMs != m.PostTaskUpdatedAtMs {
			out = append(out, UndoConflictItem{EntityType: "task", EntityID: m.TaskID, Reason: "task modified after batch"})
		}
		if m.TagsTouched {
			currTags, err := queryActiveTaskTagVersionsTx(tx, m.TaskID)
			if err != nil {
				return nil, err
			}
			if !maps.Equal(currTags, m.PostTagVersions) {
				out = append(out, UndoConflictItem{EntityType: "task_tags", EntityID: m.TaskID, Reason: "task tags modified after batch"})
			}
		}
		if m.PreTask.ListID != nil {
			if _, err := getListTx(tx, *m.PreTask.ListID); err != nil {
				if !isRowNotFoundErr(err) {
					return nil, err
				}
				out = append(out, UndoConflictItem{EntityType: "list", EntityID: *m.PreTask.ListID, Reason: "original list deleted after batch"})
			}
		}
	}
	return out, nil
}

func checkSubtaskUndoConflictsTx(
	tx *sqlite.Tx,
	modified []undoModifiedSubtask,
	created []undoCreatedSubtask,
	out []UndoConflictItem,
) ([]UndoConflictItem, error) {
	for _, m := range modified {
		curr, err := getSubtaskTx(tx, m.SubtaskID)
		if err != nil {
			if !isRowNotFoundErr(err) {
				return nil, err
			}
			out = append(out, UndoConflictItem{EntityType: "subtask", EntityID: m.SubtaskID, Reason: "subtask deleted after batch"})
			continue
		}
		if curr.UpdatedAtMs != m.PostUpdatedAtMs {
			out = append(out, UndoConflictItem{EntityType: "subtask", EntityID: m.SubtaskID, Reason: "subtask modified after batch"})
		}
	}
	for _, c := range created {
		curr, err := getSubtaskTx(tx, c.SubtaskID)
		if err != nil {
			if !isRowNotFoundErr(err) {
				return nil, err
			}
			out = append(out, UndoConflictItem{EntityType: "subtask", EntityID: c.SubtaskID, Reason: "created subtask deleted after batch"})
			continue
		}
		if curr.UpdatedAtMs != c.PostUpdatedAtMs {
			out = append(out, UndoConflictItem{EntityType: "subtask", EntityID: c.SubtaskID, Reason: "created subtask modified after batch"})
		}
	}
	return out, nil
}

func checkCreatedTasksConflictsTx(tx *sqlite.Tx, items []undoCreatedTask, out []UndoConflictItem) ([]UndoConflictItem, error) {
	for _, c := range items {
		curr, err := getTaskTx(tx, c.TaskID)
		if err != nil {
			if !isRowNotFoundErr(err) {
				return nil, err
			}
			out = append(out, UndoConflictItem{EntityType: "task", EntityID: c.TaskID, Reason: "created task deleted after batch"})
			continue
		}
		if curr.UpdatedAtMs != c.PostTaskUpdatedAtMs {
			out = append(out, UndoConflictItem{EntityType: "task", EntityID: c.TaskID, Reason: "created task modified after batch"})
		}
		currSubs, err := queryActiveSubtaskVersionsTx(tx, c.TaskID)
		if err != nil {
			return nil, err
		}
		if !maps.Equal(currSubs, c.SubtaskVersions) {
			out = append(out, UndoConflictItem{EntityType: "subtasks", EntityID: c.TaskID, Reason: "subtasks on created task changed after batch"})
		}
		currTags, err := queryActiveTaskTagVersionsTx(tx, c.TaskID)
		if err != nil {
			return nil, err
		}
		if !maps.Equal(currTags, c.TagVersions) {
			out = append(out, UndoConflictItem{EntityType: "task_tags", EntityID: c.TaskID, Reason: "tags on created task changed after batch"})
		}
	}
	return out, nil
}

func checkCreatedListsConflictsTx(tx *sqlite.Tx, p undoPayload, out []UndoConflictItem) ([]UndoConflictItem, error) {
	if len(p.CreatedLists) == 0 {
		return out, nil
	}
	willVacate := map[string]bool{}
	for _, c := range p.CreatedTasks {
		willVacate[c.TaskID] = true
	}
	for _, c := range p.SpawnedTasks {
		willVacate[c.TaskID] = true
	}
	for _, m := range p.ModifiedTasks {
		willVacate[m.TaskID] = true
	}
	for _, l := range p.CreatedLists {
		curr, err := getListTx(tx, l.ListID)
		if err != nil {
			if !isRowNotFoundErr(err) {
				return nil, err
			}
			out = append(out, UndoConflictItem{EntityType: "list", EntityID: l.ListID, Reason: "created list deleted after batch"})
			continue
		}
		if curr.UpdatedAtMs != l.PostUpdatedAtMs {
			out = append(out, UndoConflictItem{EntityType: "list", EntityID: l.ListID, Reason: "created list modified after batch"})
		}
		rows, err := tx.Query(`SELECT id FROM tasks WHERE list_id = ? AND deleted_at_ms IS NULL`, l.ListID)
		if err != nil {
			return nil, err
		}
		for _, r := range rows.Values {
			tid := asString(r[0])
			if !willVacate[tid] {
				out = append(out, UndoConflictItem{EntityType: "list", EntityID: l.ListID, Reason: fmt.Sprintf("list contains post-batch task %s", tid)})
				break
			}
		}
	}
	return out, nil
}

func applyUndoPayloadTx(tx *sqlite.Tx, s *Store, p undoPayload, res *UndoResult) error {
	if err := undoModifiedTasksTx(tx, s, p.ModifiedTasks, res); err != nil {
		return err
	}
	if err := undoModifiedSubtasksTx(tx, s, p.ModifiedSubtasks, res); err != nil {
		return err
	}
	if err := undoCreatedSubtasksTx(tx, s, p.CreatedSubtasks, res); err != nil {
		return err
	}
	allCreated := append(append([]undoCreatedTask{}, p.CreatedTasks...), p.SpawnedTasks...)
	if err := undoCreatedTasksTx(tx, s, allCreated, res); err != nil {
		return err
	}
	return undoCreatedListsTx(tx, s, p.CreatedLists, res)
}

func undoModifiedTasksTx(tx *sqlite.Tx, s *Store, items []undoModifiedTask, res *UndoResult) error {
	for _, m := range items {
		curr, err := getTaskTx(tx, m.TaskID)
		if err != nil {
			if !isRowNotFoundErr(err) {
				return err
			}
			continue // Deleted under force=true
		}
		restored := m.PreTask
		if restored.ListID != nil {
			if _, err := getListTx(tx, *restored.ListID); err != nil {
				if !isRowNotFoundErr(err) {
					return err
				}
				restored.ListID = nil // Fallback to Inbox to prevent orphan task
			}
		}
		now := domain.NextMonotonicMs(s.nextTimestampMs(), curr.UpdatedAtMs)
		restored.UpdatedAtMs = now
		restored.UpdatedByDevice = s.deviceID
		if err := updateTaskTx(tx, restored); err != nil {
			return err
		}
		if m.TagsTouched {
			activePreTags := make([]string, 0, len(m.PreTagIDs))
			for _, tid := range m.PreTagIDs {
				if _, err := getTagTx(tx, tid); err == nil {
					activePreTags = append(activePreTags, tid)
				} else if !isRowNotFoundErr(err) {
					return err
				}
			}
			if err := setTaskTagsTx(tx, s, restored.ID, activePreTags); err != nil {
				return err
			}
		}
		res.RestoredTasks = append(res.RestoredTasks, restored.ID)
	}
	return nil
}

func undoModifiedSubtasksTx(tx *sqlite.Tx, s *Store, items []undoModifiedSubtask, res *UndoResult) error {
	for _, m := range items {
		curr, err := getSubtaskTx(tx, m.SubtaskID)
		if err != nil {
			if !isRowNotFoundErr(err) {
				return err
			}
			continue
		}
		restored := m.PreSubtask
		restored.UpdatedAtMs = domain.NextMonotonicMs(s.nextTimestampMs(), curr.UpdatedAtMs)
		restored.UpdatedByDevice = s.deviceID
		if _, err := tx.Execute(
			`UPDATE subtasks SET done = ?, title = ?, updated_at_ms = ?, updated_by_device = ? WHERE id = ? AND deleted_at_ms IS NULL`,
			boolInt(restored.Done), restored.Title, restored.UpdatedAtMs, restored.UpdatedByDevice, restored.ID,
		); err != nil {
			return err
		}
		if err := enqueueOutboxTx(tx, syncproto.EntitySubtask, restored.ID, restored.UpdatedAtMs, restored.UpdatedByDevice, nil, restored); err != nil {
			return err
		}
		res.RestoredSubtasks = append(res.RestoredSubtasks, restored.ID)
	}
	return nil
}

func undoCreatedSubtasksTx(tx *sqlite.Tx, s *Store, items []undoCreatedSubtask, res *UndoResult) error {
	for _, c := range items {
		sub, err := getSubtaskTx(tx, c.SubtaskID)
		if err != nil {
			if !isRowNotFoundErr(err) {
				return err
			}
			continue
		}
		if err := softDeleteSubtaskTx(tx, s, sub); err != nil {
			return err
		}
		res.DeletedSubtasks = append(res.DeletedSubtasks, sub.ID)
	}
	return nil
}

func undoCreatedTasksTx(tx *sqlite.Tx, s *Store, items []undoCreatedTask, res *UndoResult) error {
	for _, c := range items {
		task, err := getTaskTx(tx, c.TaskID)
		if err != nil {
			if !isRowNotFoundErr(err) {
				return err
			}
			continue
		}
		subRows, err := tx.Query(
			`SELECT id, task_id, title, done, sort_order, updated_at_ms, updated_by_device, deleted_at_ms, server_seq
			FROM subtasks WHERE task_id = ? AND deleted_at_ms IS NULL`,
			task.ID,
		)
		if err != nil {
			return err
		}
		for _, r := range subRows.Values {
			sub := scanSubtask(r)
			if err := softDeleteSubtaskTx(tx, s, sub); err != nil {
				return err
			}
			res.DeletedSubtasks = append(res.DeletedSubtasks, sub.ID)
		}
		if err := setTaskTagsTx(tx, s, task.ID, nil); err != nil {
			return err
		}
		now := domain.NextMonotonicMs(s.nextTimestampMs(), task.UpdatedAtMs)
		task.DeletedAtMs = &now
		task.UpdatedAtMs = now
		task.UpdatedByDevice = s.deviceID
		if _, err := tx.Execute(
			`UPDATE tasks SET deleted_at_ms = ?, updated_at_ms = ?, updated_by_device = ? WHERE id = ?`,
			now, task.UpdatedAtMs, task.UpdatedByDevice, task.ID,
		); err != nil {
			return err
		}
		if _, err := tx.Execute(`DELETE FROM tasks_fts WHERE task_id = ?`, task.ID); err != nil {
			return err
		}
		if err := enqueueOutboxTx(tx, syncproto.EntityTask, task.ID, task.UpdatedAtMs, task.UpdatedByDevice, task.DeletedAtMs, task); err != nil {
			return err
		}
		res.DeletedTasks = append(res.DeletedTasks, task.ID)
	}
	return nil
}

func undoCreatedListsTx(tx *sqlite.Tx, s *Store, items []undoCreatedList, res *UndoResult) error {
	for _, l := range items {
		existing, err := getListTx(tx, l.ListID)
		if err != nil {
			if !isRowNotFoundErr(err) {
				return err
			}
			continue
		}
		taskRows, err := tx.Query(`
			SELECT
				id, list_id, title, notes, status, priority,
				due_at_ms, due_all_day, due_tz, remind_at_ms, recurrence_rule,
				completed_at_ms, sort_order, created_at_ms,
				updated_at_ms, updated_by_device, deleted_at_ms, server_seq
			FROM tasks WHERE list_id = ? AND deleted_at_ms IS NULL
		`, l.ListID)
		if err != nil {
			return err
		}
		for _, r := range taskRows.Values {
			t := scanTask(r)
			t.ListID = nil
			t.UpdatedAtMs = domain.NextMonotonicMs(s.nextTimestampMs(), t.UpdatedAtMs)
			t.UpdatedByDevice = s.deviceID
			if _, err := tx.Execute(
				`UPDATE tasks SET list_id = NULL, updated_at_ms = ?, updated_by_device = ? WHERE id = ?`,
				t.UpdatedAtMs, t.UpdatedByDevice, t.ID,
			); err != nil {
				return err
			}
			if err := enqueueOutboxTx(tx, syncproto.EntityTask, t.ID, t.UpdatedAtMs, t.UpdatedByDevice, nil, t); err != nil {
				return err
			}
		}
		now := domain.NextMonotonicMs(s.nextTimestampMs(), existing.UpdatedAtMs)
		existing.DeletedAtMs = &now
		existing.UpdatedAtMs = now
		existing.UpdatedByDevice = s.deviceID
		if _, err := tx.Execute(
			`UPDATE lists SET deleted_at_ms = ?, updated_at_ms = ?, updated_by_device = ? WHERE id = ?`,
			now, existing.UpdatedAtMs, existing.UpdatedByDevice, existing.ID,
		); err != nil {
			return err
		}
		if err := enqueueOutboxTx(tx, syncproto.EntityList, existing.ID, existing.UpdatedAtMs, existing.UpdatedByDevice, existing.DeletedAtMs, existing); err != nil {
			return err
		}
		res.DeletedLists = append(res.DeletedLists, existing.ID)
	}
	return nil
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
