package store

import (
	"context"
	"fmt"

	"github.com/egoist/mygo/plugins/sqlite"
	"github.com/futuretea/tickgo/internal/domain"
	"github.com/futuretea/tickgo/internal/syncproto"
)

// ImportSnapshot validates and atomically merges a JSON backup into the local SQLite store.
// Existing unrelated local records are never deleted; all imported rows are enqueued to sync_outbox.
func (s *Store) ImportSnapshot(ctx context.Context, raw []byte, mode ImportConflictMode) (ImportResult, error) {
	if mode == "" {
		mode = ImportConflictSkip
	}
	if mode != ImportConflictSkip && mode != ImportConflictOverwrite {
		return ImportResult{}, fmt.Errorf("%w: unsupported import conflict mode %q", ErrInvalidSnapshot, mode)
	}
	snap, err := ParseAndValidateSnapshot(raw)
	if err != nil {
		return ImportResult{}, err
	}

	res := ImportResult{Mode: mode}
	err = s.db.TransactionFunc(ctx, func(tx *sqlite.Tx) error {
		if err := importListsTx(tx, s, snap.Lists, mode, &res); err != nil {
			return err
		}
		tagRemap, err := importTagsTx(tx, s, snap.Tags, mode, &res)
		if err != nil {
			return err
		}
		if err := importTasksTx(tx, s, snap.Tasks, mode, &res); err != nil {
			return err
		}
		if err := importSubtasksTx(tx, s, snap.Subtasks, mode, &res); err != nil {
			return err
		}
		if err := importTaskTagsTx(tx, s, snap.TaskTags, tagRemap, &res); err != nil {
			return err
		}
		return importFocusSessionsTx(tx, s, snap.FocusSessions, mode, &res)
	})
	if err != nil {
		return ImportResult{}, fmt.Errorf("import snapshot: %w", err)
	}
	return res, nil
}

func lookupRowStateTx(tx *sqlite.Tx, table, id string) (exists bool, active bool, prevUpdated int64, err error) {
	rows, err := tx.Query(`SELECT deleted_at_ms, updated_at_ms FROM `+table+` WHERE id = ?`, id)
	if err != nil || len(rows.Values) == 0 {
		return false, false, 0, err
	}
	return true, rows.Values[0][0] == nil, asInt64(rows.Values[0][1]), nil
}

func importListsTx(tx *sqlite.Tx, s *Store, lists []domain.List, mode ImportConflictMode, res *ImportResult) error {
	for _, item := range lists {
		_, active, prevMs, err := lookupRowStateTx(tx, "lists", item.ID)
		if err != nil {
			return err
		}
		if active && mode == ImportConflictSkip {
			res.ListsSkipped++
			continue
		}
		now := domain.NextMonotonicMs(s.nextTimestampMs(), prevMs)
		item.UpdatedAtMs = now
		item.UpdatedByDevice = s.deviceID
		item.DeletedAtMs = nil
		item.ServerSeq = 0
		if _, err := tx.Execute(
			`INSERT INTO lists (
				id, name, color, icon, sort_order, archived,
				updated_at_ms, updated_by_device, deleted_at_ms, server_seq
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, NULL, 0)
			ON CONFLICT(id) DO UPDATE SET
				name = excluded.name, color = excluded.color, icon = excluded.icon,
				sort_order = excluded.sort_order, archived = excluded.archived,
				updated_at_ms = excluded.updated_at_ms, updated_by_device = excluded.updated_by_device,
				deleted_at_ms = NULL, server_seq = 0`,
			item.ID, item.Name, item.Color, item.Icon, item.SortOrder, boolInt(item.Archived),
			item.UpdatedAtMs, item.UpdatedByDevice,
		); err != nil {
			return err
		}
		if err := enqueueOutboxTx(tx, syncproto.EntityList, item.ID, item.UpdatedAtMs, item.UpdatedByDevice, nil, item); err != nil {
			return err
		}
		res.ListsImported++
	}
	return nil
}

func importTagsTx(tx *sqlite.Tx, s *Store, tags []domain.Tag, mode ImportConflictMode, res *ImportResult) (map[string]string, error) {
	remap := make(map[string]string, len(tags))
	for _, item := range tags {
		display, norm, err := domain.ValidateTagName(item.Name)
		if err != nil {
			return nil, err
		}
		item.Name = display
		_, active, prevMs, err := lookupRowStateTx(tx, "tags", item.ID)
		if err != nil {
			return nil, err
		}
		if active && mode == ImportConflictSkip {
			remap[item.ID] = item.ID
			res.TagsSkipped++
			continue
		}
		dupID, err := findActiveTagByNormTx(tx, norm, item.ID)
		if err != nil {
			return nil, err
		}
		if dupID != "" {
			// Reuse the existing active tag with the same canonical normalized name to avoid UNIQUE violations.
			remap[item.ID] = dupID
			res.TagsSkipped++
			continue
		}
		now := domain.NextMonotonicMs(s.nextTimestampMs(), prevMs)
		item.UpdatedAtMs = now
		item.UpdatedByDevice = s.deviceID
		item.DeletedAtMs = nil
		item.ServerSeq = 0
		if _, err := tx.Execute(
			`INSERT INTO tags (
				id, name, normalized_name, color,
				updated_at_ms, updated_by_device, deleted_at_ms, server_seq
			) VALUES (?, ?, ?, ?, ?, ?, NULL, 0)
			ON CONFLICT(id) DO UPDATE SET
				name = excluded.name, normalized_name = excluded.normalized_name, color = excluded.color,
				updated_at_ms = excluded.updated_at_ms, updated_by_device = excluded.updated_by_device,
				deleted_at_ms = NULL, server_seq = 0`,
			item.ID, item.Name, norm, item.Color, item.UpdatedAtMs, item.UpdatedByDevice,
		); err != nil {
			return nil, err
		}
		if err := enqueueOutboxTx(tx, syncproto.EntityTag, item.ID, item.UpdatedAtMs, item.UpdatedByDevice, nil, item); err != nil {
			return nil, err
		}
		remap[item.ID] = item.ID
		res.TagsImported++
	}
	return remap, nil
}

func findActiveTagByNormTx(tx *sqlite.Tx, norm, excludeID string) (string, error) {
	rows, err := tx.Query(
		`SELECT id FROM tags WHERE normalized_name = ? AND id != ? AND deleted_at_ms IS NULL LIMIT 1`,
		norm, excludeID,
	)
	if err != nil || len(rows.Values) == 0 {
		return "", err
	}
	return asString(rows.Values[0][0]), nil
}

func importTasksTx(tx *sqlite.Tx, s *Store, tasks []domain.Task, mode ImportConflictMode, res *ImportResult) error {
	for _, item := range tasks {
		_, active, prevMs, err := lookupRowStateTx(tx, "tasks", item.ID)
		if err != nil {
			return err
		}
		if active && mode == ImportConflictSkip {
			res.TasksSkipped++
			continue
		}
		if item.ListID != nil && *item.ListID != "" {
			if ok, err := activeRowExistsTx(tx, "lists", *item.ListID); err != nil {
				return err
			} else if !ok {
				item.ListID = nil
			}
		}
		now := domain.NextMonotonicMs(s.nextTimestampMs(), prevMs)
		if item.CreatedAtMs <= 0 {
			item.CreatedAtMs = now
		}
		item.UpdatedAtMs = now
		item.UpdatedByDevice = s.deviceID
		item.DeletedAtMs = nil
		item.ServerSeq = 0
		if err := upsertImportedTaskTx(tx, item); err != nil {
			return err
		}
		res.TasksImported++
	}
	return nil
}

func upsertImportedTaskTx(tx *sqlite.Tx, item domain.Task) error {
	if _, err := tx.Execute(
		`INSERT INTO tasks (
			id, list_id, title, notes, status, priority,
			due_at_ms, due_all_day, due_tz, start_at_ms, duration_min,
			remind_at_ms, recurrence_rule,
			completed_at_ms, sort_order, created_at_ms,
			updated_at_ms, updated_by_device, deleted_at_ms, server_seq
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL, 0)
		ON CONFLICT(id) DO UPDATE SET
			list_id = excluded.list_id, title = excluded.title, notes = excluded.notes,
			status = excluded.status, priority = excluded.priority,
			due_at_ms = excluded.due_at_ms, due_all_day = excluded.due_all_day, due_tz = excluded.due_tz,
			start_at_ms = excluded.start_at_ms, duration_min = excluded.duration_min,
			remind_at_ms = excluded.remind_at_ms, recurrence_rule = excluded.recurrence_rule,
			completed_at_ms = excluded.completed_at_ms, sort_order = excluded.sort_order,
			created_at_ms = excluded.created_at_ms,
			updated_at_ms = excluded.updated_at_ms, updated_by_device = excluded.updated_by_device,
			deleted_at_ms = NULL, server_seq = 0`,
		item.ID, nullableStringArg(item.ListID), item.Title, item.Notes, string(item.Status), int64(item.Priority),
		nullableInt64Arg(item.DueAtMs), boolInt(item.DueAllDay), item.DueTZ, nullableInt64Arg(item.StartAtMs), int64(item.DurationMin),
		nullableInt64Arg(item.RemindAtMs), item.RecurrenceRule,
		nullableInt64Arg(item.CompletedAtMs), item.SortOrder, item.CreatedAtMs,
		item.UpdatedAtMs, item.UpdatedByDevice,
	); err != nil {
		return err
	}
	if _, err := tx.Execute("DELETE FROM tasks_fts WHERE task_id = ?", item.ID); err != nil {
		return err
	}
	if _, err := tx.Execute("INSERT INTO tasks_fts (task_id, title, notes) VALUES (?, ?, ?)", item.ID, item.Title, item.Notes); err != nil {
		return err
	}
	return enqueueOutboxTx(tx, syncproto.EntityTask, item.ID, item.UpdatedAtMs, item.UpdatedByDevice, nil, item)
}

func importSubtasksTx(tx *sqlite.Tx, s *Store, subs []domain.Subtask, mode ImportConflictMode, res *ImportResult) error {
	for _, item := range subs {
		if ok, err := activeRowExistsTx(tx, "tasks", item.TaskID); err != nil {
			return err
		} else if !ok {
			res.SubtasksSkipped++
			continue
		}
		_, active, prevMs, err := lookupRowStateTx(tx, "subtasks", item.ID)
		if err != nil {
			return err
		}
		if active && mode == ImportConflictSkip {
			res.SubtasksSkipped++
			continue
		}
		now := domain.NextMonotonicMs(s.nextTimestampMs(), prevMs)
		item.UpdatedAtMs = now
		item.UpdatedByDevice = s.deviceID
		item.DeletedAtMs = nil
		item.ServerSeq = 0
		if _, err := tx.Execute(
			`INSERT INTO subtasks (
				id, task_id, title, done, sort_order,
				updated_at_ms, updated_by_device, deleted_at_ms, server_seq
			) VALUES (?, ?, ?, ?, ?, ?, ?, NULL, 0)
			ON CONFLICT(id) DO UPDATE SET
				task_id = excluded.task_id, title = excluded.title, done = excluded.done,
				sort_order = excluded.sort_order,
				updated_at_ms = excluded.updated_at_ms, updated_by_device = excluded.updated_by_device,
				deleted_at_ms = NULL, server_seq = 0`,
			item.ID, item.TaskID, item.Title, boolInt(item.Done), item.SortOrder,
			item.UpdatedAtMs, item.UpdatedByDevice,
		); err != nil {
			return err
		}
		if err := enqueueOutboxTx(tx, syncproto.EntitySubtask, item.ID, item.UpdatedAtMs, item.UpdatedByDevice, nil, item); err != nil {
			return err
		}
		res.SubtasksImported++
	}
	return nil
}

func importTaskTagsTx(tx *sqlite.Tx, s *Store, items []TaskTagPayload, tagRemap map[string]string, res *ImportResult) error {
	for _, item := range items {
		tagID := item.TagID
		if mapped, ok := tagRemap[tagID]; ok {
			tagID = mapped
		}
		key := taskTagKey(item.TaskID, tagID)
		if len(key) > syncproto.MaxEntityIDLen {
			return fmt.Errorf("%w: remapped task_tag key %q exceeds %d bytes", ErrInvalidSnapshot, key, syncproto.MaxEntityIDLen)
		}
		taskOK, err := activeRowExistsTx(tx, "tasks", item.TaskID)
		if err != nil {
			return err
		}
		tagOK, err := activeRowExistsTx(tx, "tags", tagID)
		if err != nil {
			return err
		}
		if !taskOK || !tagOK {
			res.TaskTagsSkipped++
			continue
		}
		rows, err := tx.Query(`SELECT deleted_at_ms, updated_at_ms FROM task_tags WHERE task_id = ? AND tag_id = ?`, item.TaskID, tagID)
		if err != nil {
			return err
		}
		var prevMs int64
		if len(rows.Values) > 0 {
			if rows.Values[0][0] == nil {
				res.TaskTagsSkipped++
				continue
			}
			prevMs = asInt64(rows.Values[0][1])
		}
		now := domain.NextMonotonicMs(s.nextTimestampMs(), prevMs)
		if _, err := tx.Execute(
			`INSERT INTO task_tags (task_id, tag_id, updated_at_ms, updated_by_device, deleted_at_ms, server_seq)
			VALUES (?, ?, ?, ?, NULL, 0)
			ON CONFLICT(task_id, tag_id) DO UPDATE SET
				updated_at_ms = excluded.updated_at_ms, updated_by_device = excluded.updated_by_device,
				deleted_at_ms = NULL, server_seq = 0`,
			item.TaskID, tagID, now, s.deviceID,
		); err != nil {
			return err
		}
		if err := enqueueOutboxTx(tx, syncproto.EntityTaskTag, key, now, s.deviceID, nil, TaskTagPayload{TaskID: item.TaskID, TagID: tagID}); err != nil {
			return err
		}
		res.TaskTagsImported++
	}
	return nil
}

func importFocusSessionsTx(tx *sqlite.Tx, s *Store, sessions []domain.FocusSession, mode ImportConflictMode, res *ImportResult) error {
	for _, item := range sessions {
		_, active, prevMs, err := lookupRowStateTx(tx, "focus_sessions", item.ID)
		if err != nil {
			return err
		}
		if active && mode == ImportConflictSkip {
			res.FocusSkipped++
			continue
		}
		if item.TaskID != nil && *item.TaskID != "" {
			if ok, err := activeRowExistsTx(tx, "tasks", *item.TaskID); err != nil {
				return err
			} else if !ok {
				item.TaskID = nil
			}
		}
		now := domain.NextMonotonicMs(s.nextTimestampMs(), prevMs)
		item.UpdatedAtMs = now
		item.UpdatedByDevice = s.deviceID
		item.DeletedAtMs = nil
		item.ServerSeq = 0
		if _, err := tx.Execute(
			`INSERT INTO focus_sessions (
				id, task_id, mode, planned_sec, actual_sec,
				started_at_ms, ended_at_ms, status, note,
				updated_at_ms, updated_by_device, deleted_at_ms, server_seq
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL, 0)
			ON CONFLICT(id) DO UPDATE SET
				task_id = excluded.task_id, mode = excluded.mode,
				planned_sec = excluded.planned_sec, actual_sec = excluded.actual_sec,
				started_at_ms = excluded.started_at_ms, ended_at_ms = excluded.ended_at_ms,
				status = excluded.status, note = excluded.note,
				updated_at_ms = excluded.updated_at_ms, updated_by_device = excluded.updated_by_device,
				deleted_at_ms = NULL, server_seq = 0`,
			item.ID, nullableStringArg(item.TaskID), string(item.Mode), item.PlannedSec, item.ActualSec,
			item.StartedAtMs, item.EndedAtMs, string(item.Status), item.Note,
			item.UpdatedAtMs, item.UpdatedByDevice,
		); err != nil {
			return err
		}
		if err := enqueueOutboxTx(tx, syncproto.EntityFocusSession, item.ID, item.UpdatedAtMs, item.UpdatedByDevice, nil, item); err != nil {
			return err
		}
		res.FocusImported++
	}
	return nil
}

func activeRowExistsTx(tx *sqlite.Tx, table, id string) (bool, error) {
	rows, err := tx.Query(`SELECT 1 FROM `+table+` WHERE id = ? AND deleted_at_ms IS NULL LIMIT 1`, id)
	if err != nil {
		return false, err
	}
	return len(rows.Values) > 0, nil
}
