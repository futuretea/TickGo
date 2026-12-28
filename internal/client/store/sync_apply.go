package store

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/plugins/sqlite"
	"github.com/futuretea/tickgo/internal/domain"
	"github.com/futuretea/tickgo/internal/syncproto"
)

// ApplyRemoteChanges merges pulled server records atomically using total-order LWW and updates last_server_seq.
// When fullSnapshot is true (initial pull or post-RESYNC_REQUIRED recovery), local previously-synced rows
// absent from the server's complete snapshot (and not pending in sync_outbox) are soft-deleted locally so
// server-GC'd tombstones do not survive as zombies.
func (s *Store) ApplyRemoteChanges(ctx context.Context, changes []syncproto.ChangeRecord, nextSeq, syncedAtMs int64, fullSnapshot bool) (int, error) {
	deduped := deduplicateChanges(changes)
	slices.SortStableFunc(deduped, func(a, b syncproto.ChangeRecord) int {
		ra, rb := entityDependencyRank(a.EntityType), entityDependencyRank(b.EntityType)
		if ra < rb {
			return -1
		}
		if ra > rb {
			return 1
		}
		return 0
	})

	applied := 0
	err := s.db.TransactionFunc(ctx, func(tx *sqlite.Tx) error {
		if _, err := tx.Execute("PRAGMA defer_foreign_keys = ON"); err != nil {
			return err
		}
		for _, c := range deduped {
			ok, err := applySingleRemoteTx(tx, c)
			if err != nil {
				return fmt.Errorf("apply %s/%s: %w", c.EntityType, c.EntityID, err)
			}
			if ok {
				applied++
				if _, err := tx.Execute(
					`DELETE FROM sync_outbox WHERE entity_type = ? AND entity_id = ? AND updated_at_ms <= ?`,
					string(c.EntityType), c.EntityID, c.UpdatedAtMs,
				); err != nil {
					return err
				}
			}
		}
		if fullSnapshot {
			pruned, err := pruneMissingSnapshotRowsTx(tx, deduped, syncedAtMs)
			if err != nil {
				return fmt.Errorf("reconcile full snapshot deletions: %w", err)
			}
			applied += pruned
		}
		if _, err := tx.Execute(
			`INSERT INTO sync_meta (key, value) VALUES ('last_server_seq', ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
			strconv.FormatInt(nextSeq, 10),
		); err != nil {
			return err
		}
		_, err := tx.Execute(
			`INSERT INTO sync_meta (key, value) VALUES ('last_sync_at_ms', ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
			strconv.FormatInt(syncedAtMs, 10),
		)
		return err
	})
	return applied, err
}

func deduplicateChanges(changes []syncproto.ChangeRecord) []syncproto.ChangeRecord {
	type key struct {
		et syncproto.EntityType
		id string
	}
	byKey := make(map[key]syncproto.ChangeRecord, len(changes))
	order := make([]key, 0, len(changes))
	for _, c := range changes {
		k := key{et: c.EntityType, id: c.EntityID}
		if prev, exists := byKey[k]; exists {
			if c.ServerSeq >= prev.ServerSeq {
				byKey[k] = c
			}
		} else {
			byKey[k] = c
			order = append(order, k)
		}
	}
	out := make([]syncproto.ChangeRecord, 0, len(order))
	for _, k := range order {
		out = append(out, byKey[k])
	}
	return out
}

func pruneMissingSnapshotRowsTx(tx *sqlite.Tx, snapshot []syncproto.ChangeRecord, nowMs int64) (int, error) {
	present := indexSnapshotEntities(snapshot)
	pending, err := loadPendingOutboxIndexTx(tx)
	if err != nil {
		return 0, err
	}

	pruned := 0
	// Prune children before parents so FK constraints remain satisfied.
	singleKeyTables := []struct {
		et    syncproto.EntityType
		table string
	}{
		{syncproto.EntityFocusSession, "focus_sessions"},
		{syncproto.EntitySubtask, "subtasks"},
		{syncproto.EntityTask, "tasks"},
		{syncproto.EntityTag, "tags"},
		{syncproto.EntityList, "lists"},
	}
	for _, spec := range singleKeyTables {
		n, err := pruneSingleKeyTableTx(tx, spec.et, spec.table, present[spec.et], pending[spec.et], nowMs)
		pruned += n
		if err != nil {
			return pruned, err
		}
	}

	ttPruned, err := pruneMissingTaskTagsTx(tx, present[syncproto.EntityTaskTag], pending[syncproto.EntityTaskTag], nowMs)
	return pruned + ttPruned, err
}

func indexSnapshotEntities(snapshot []syncproto.ChangeRecord) map[syncproto.EntityType]map[string]struct{} {
	present := make(map[syncproto.EntityType]map[string]struct{}, 6)
	for _, c := range snapshot {
		if present[c.EntityType] == nil {
			present[c.EntityType] = make(map[string]struct{})
		}
		present[c.EntityType][c.EntityID] = struct{}{}
	}
	return present
}

func loadPendingOutboxIndexTx(tx *sqlite.Tx) (map[syncproto.EntityType]map[string]struct{}, error) {
	outboxRows, err := tx.Query(`SELECT entity_type, entity_id FROM sync_outbox`)
	if err != nil {
		return nil, err
	}
	pending := make(map[syncproto.EntityType]map[string]struct{})
	for _, r := range outboxRows.Values {
		et := syncproto.EntityType(asString(r[0]))
		if pending[et] == nil {
			pending[et] = make(map[string]struct{})
		}
		pending[et][asString(r[1])] = struct{}{}
	}
	return pending, nil
}

func pruneSingleKeyTableTx(
	tx *sqlite.Tx,
	et syncproto.EntityType,
	table string,
	present, pending map[string]struct{},
	nowMs int64,
) (int, error) {
	rows, err := tx.Query(`SELECT id FROM ` + table + ` WHERE deleted_at_ms IS NULL`)
	if err != nil {
		return 0, err
	}
	pruned := 0
	for _, r := range rows.Values {
		id := asString(r[0])
		if _, ok := present[id]; ok {
			continue
		}
		if _, ok := pending[id]; ok {
			continue
		}
		if _, err := tx.Execute(`UPDATE `+table+` SET deleted_at_ms = ? WHERE id = ?`, nowMs, id); err != nil {
			return pruned, err
		}
		if et == syncproto.EntityTask {
			if _, err := tx.Execute(`DELETE FROM tasks_fts WHERE task_id = ?`, id); err != nil {
				return pruned, err
			}
		}
		pruned++
	}
	return pruned, nil
}

func pruneMissingTaskTagsTx(
	tx *sqlite.Tx,
	present, pending map[string]struct{},
	nowMs int64,
) (int, error) {
	ttRows, err := tx.Query(`SELECT task_id, tag_id FROM task_tags WHERE deleted_at_ms IS NULL`)
	if err != nil {
		return 0, err
	}
	pruned := 0
	for _, r := range ttRows.Values {
		tid, tagID := asString(r[0]), asString(r[1])
		k := taskTagKey(tid, tagID)
		if _, ok := present[k]; ok {
			continue
		}
		if _, ok := pending[k]; ok {
			continue
		}
		if _, err := tx.Execute(`UPDATE task_tags SET deleted_at_ms = ? WHERE task_id = ? AND tag_id = ?`, nowMs, tid, tagID); err != nil {
			return pruned, err
		}
		pruned++
	}
	return pruned, nil
}

func entityDependencyRank(t syncproto.EntityType) int {
	switch t {
	case syncproto.EntityList:
		return 1
	case syncproto.EntityTag:
		return 2
	case syncproto.EntityTask:
		return 3
	case syncproto.EntitySubtask:
		return 4
	case syncproto.EntityTaskTag:
		return 5
	case syncproto.EntityFocusSession:
		return 6
	default:
		return 99
	}
}

func shouldApplyRemoteTx(tx *sqlite.Tx, table, whereClause string, whereArgs []any, incomingMs int64, incomingDev string) (bool, error) {
	rows, err := tx.Query(
		`SELECT updated_at_ms, updated_by_device FROM `+table+` WHERE `+whereClause,
		whereArgs...,
	)
	if err != nil {
		return false, err
	}
	if len(rows.Values) == 0 {
		return true, nil
	}
	curMs := asInt64(rows.Values[0][0])
	curDev := asString(rows.Values[0][1])
	return domain.CompareVersion(incomingMs, incomingDev, curMs, curDev) > 0, nil
}

func applySingleRemoteTx(tx *sqlite.Tx, c syncproto.ChangeRecord) (bool, error) {
	switch c.EntityType {
	case syncproto.EntityList:
		return applyRemoteListTx(tx, c)
	case syncproto.EntityTag:
		return applyRemoteTagTx(tx, c)
	case syncproto.EntityTask:
		return applyRemoteTaskTx(tx, c)
	case syncproto.EntitySubtask:
		return applyRemoteSubtaskTx(tx, c)
	case syncproto.EntityTaskTag:
		return applyRemoteTaskTagTx(tx, c)
	case syncproto.EntityFocusSession:
		return applyRemoteFocusTx(tx, c)
	default:
		return false, nil
	}
}

func applyRemoteListTx(tx *sqlite.Tx, c syncproto.ChangeRecord) (bool, error) {
	ok, err := shouldApplyRemoteTx(tx, "lists", "id = ?", []any{c.EntityID}, c.UpdatedAtMs, c.UpdatedByDevice)
	if err != nil || !ok {
		return false, err
	}
	var item domain.List
	if len(c.Payload) > 0 {
		if err := json.Unmarshal(c.Payload, &item); err != nil {
			return false, err
		}
	}
	item.ID = c.EntityID
	_, err = tx.Execute(
		`INSERT INTO lists (
			id, name, color, icon, sort_order, archived,
			updated_at_ms, updated_by_device, deleted_at_ms, server_seq
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			name = excluded.name, color = excluded.color, icon = excluded.icon,
			sort_order = excluded.sort_order, archived = excluded.archived,
			updated_at_ms = excluded.updated_at_ms, updated_by_device = excluded.updated_by_device,
			deleted_at_ms = excluded.deleted_at_ms, server_seq = excluded.server_seq`,
		item.ID, item.Name, item.Color, item.Icon, item.SortOrder, boolInt(item.Archived),
		c.UpdatedAtMs, c.UpdatedByDevice, nullableInt64Arg(c.DeletedAtMs), c.ServerSeq,
	)
	return err == nil, err
}

func applyRemoteTagTx(tx *sqlite.Tx, c syncproto.ChangeRecord) (bool, error) {
	ok, err := shouldApplyRemoteTx(tx, "tags", "id = ?", []any{c.EntityID}, c.UpdatedAtMs, c.UpdatedByDevice)
	if err != nil || !ok {
		return false, err
	}
	var item domain.Tag
	if len(c.Payload) > 0 {
		if err := json.Unmarshal(c.Payload, &item); err != nil {
			return false, err
		}
	}
	item.ID = c.EntityID
	norm := strings.ToLower(strings.TrimSpace(item.Name))
	if norm == "" {
		norm = item.ID
	}
	if c.DeletedAtMs == nil {
		dupRows, err := tx.Query(`SELECT id FROM tags WHERE normalized_name = ? AND id != ? AND deleted_at_ms IS NULL`, norm, item.ID)
		if err != nil {
			return false, err
		}
		if len(dupRows.Values) > 0 {
			// Append full primary-key ID so UUIDv7 timestamp-prefix collisions can never violate uniqueness.
			norm = norm + "#" + item.ID
		}
	}
	_, err = tx.Execute(
		`INSERT INTO tags (
			id, name, normalized_name, color,
			updated_at_ms, updated_by_device, deleted_at_ms, server_seq
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			name = excluded.name, normalized_name = excluded.normalized_name, color = excluded.color,
			updated_at_ms = excluded.updated_at_ms, updated_by_device = excluded.updated_by_device,
			deleted_at_ms = excluded.deleted_at_ms, server_seq = excluded.server_seq`,
		item.ID, item.Name, norm, item.Color,
		c.UpdatedAtMs, c.UpdatedByDevice, nullableInt64Arg(c.DeletedAtMs), c.ServerSeq,
	)
	return err == nil, err
}

func normalizeRemoteTaskTimeBlock(item *domain.Task) {
	if item.StartAtMs == nil || *item.StartAtMs <= 0 {
		item.StartAtMs = nil
		item.DurationMin = 0
		return
	}
	if item.DurationMin < domain.MinTimeBlockMinutes || item.DurationMin > domain.MaxTimeBlockMinutes {
		item.DurationMin = domain.DefaultTimeBlockMinutes
	}
	item.DueAllDay = false
	if item.DueAtMs == nil {
		endMs := domain.TimeBlockDueAtMs(*item.StartAtMs, item.DurationMin, item.DueTZ)
		item.DueAtMs = &endMs
	}
}

func resolveRemoteTaskListIDTx(tx *sqlite.Tx, listID *string) (*string, error) {
	if listID == nil || *listID == "" {
		return nil, nil
	}
	lRows, err := tx.Query(`SELECT 1 FROM lists WHERE id = ?`, *listID)
	if err != nil {
		return nil, err
	}
	if len(lRows.Values) == 0 {
		return nil, nil
	}
	return listID, nil
}

func applyRemoteTaskTx(tx *sqlite.Tx, c syncproto.ChangeRecord) (bool, error) {
	ok, err := shouldApplyRemoteTx(tx, "tasks", "id = ?", []any{c.EntityID}, c.UpdatedAtMs, c.UpdatedByDevice)
	if err != nil || !ok {
		return false, err
	}
	var item domain.Task
	if len(c.Payload) > 0 {
		if err := json.Unmarshal(c.Payload, &item); err != nil {
			return false, err
		}
	}
	item.ID = c.EntityID
	if item.Status == "" {
		item.Status = domain.StatusTodo
	}
	item.ListID, err = resolveRemoteTaskListIDTx(tx, item.ListID)
	if err != nil {
		return false, err
	}
	normalizeRemoteTaskTimeBlock(&item)
	if _, err := tx.Execute(
		`INSERT INTO tasks (
			id, list_id, title, notes, status, priority,
			due_at_ms, due_all_day, due_tz, start_at_ms, duration_min,
			remind_at_ms, recurrence_rule,
			completed_at_ms, sort_order, created_at_ms,
			updated_at_ms, updated_by_device, deleted_at_ms, server_seq
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			list_id = excluded.list_id, title = excluded.title, notes = excluded.notes,
			status = excluded.status, priority = excluded.priority,
			due_at_ms = excluded.due_at_ms, due_all_day = excluded.due_all_day, due_tz = excluded.due_tz,
			start_at_ms = excluded.start_at_ms, duration_min = excluded.duration_min,
			remind_at_ms = excluded.remind_at_ms, recurrence_rule = excluded.recurrence_rule,
			completed_at_ms = excluded.completed_at_ms, sort_order = excluded.sort_order,
			updated_at_ms = excluded.updated_at_ms, updated_by_device = excluded.updated_by_device,
			deleted_at_ms = excluded.deleted_at_ms, server_seq = excluded.server_seq`,
		item.ID, nullableStringArg(item.ListID), item.Title, item.Notes, string(item.Status), int64(item.Priority),
		nullableInt64Arg(item.DueAtMs), boolInt(item.DueAllDay), item.DueTZ, nullableInt64Arg(item.StartAtMs), int64(item.DurationMin),
		nullableInt64Arg(item.RemindAtMs), item.RecurrenceRule,
		nullableInt64Arg(item.CompletedAtMs), item.SortOrder, item.CreatedAtMs,
		c.UpdatedAtMs, c.UpdatedByDevice, nullableInt64Arg(c.DeletedAtMs), c.ServerSeq,
	); err != nil {
		return false, err
	}
	if _, err := tx.Execute("DELETE FROM tasks_fts WHERE task_id = ?", item.ID); err != nil {
		return false, err
	}
	if c.DeletedAtMs == nil {
		if _, err := tx.Execute("INSERT INTO tasks_fts (task_id, title, notes) VALUES (?, ?, ?)", item.ID, item.Title, item.Notes); err != nil {
			return false, err
		}
	}
	return true, nil
}

func applyRemoteSubtaskTx(tx *sqlite.Tx, c syncproto.ChangeRecord) (bool, error) {
	ok, err := shouldApplyRemoteTx(tx, "subtasks", "id = ?", []any{c.EntityID}, c.UpdatedAtMs, c.UpdatedByDevice)
	if err != nil || !ok {
		return false, err
	}
	var item domain.Subtask
	if len(c.Payload) > 0 {
		if err := json.Unmarshal(c.Payload, &item); err != nil {
			return false, err
		}
	}
	item.ID = c.EntityID
	tRows, err := tx.Query(`SELECT 1 FROM tasks WHERE id = ?`, item.TaskID)
	if err != nil || len(tRows.Values) == 0 {
		return false, err
	}
	_, err = tx.Execute(
		`INSERT INTO subtasks (
			id, task_id, title, done, sort_order,
			updated_at_ms, updated_by_device, deleted_at_ms, server_seq
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			title = excluded.title, done = excluded.done, sort_order = excluded.sort_order,
			updated_at_ms = excluded.updated_at_ms, updated_by_device = excluded.updated_by_device,
			deleted_at_ms = excluded.deleted_at_ms, server_seq = excluded.server_seq`,
		item.ID, item.TaskID, item.Title, boolInt(item.Done), item.SortOrder,
		c.UpdatedAtMs, c.UpdatedByDevice, nullableInt64Arg(c.DeletedAtMs), c.ServerSeq,
	)
	return err == nil, err
}

func applyRemoteTaskTagTx(tx *sqlite.Tx, c syncproto.ChangeRecord) (bool, error) {
	var p TaskTagPayload
	if len(c.Payload) > 0 {
		_ = json.Unmarshal(c.Payload, &p)
	}
	if p.TaskID == "" || p.TagID == "" {
		var ok bool
		p.TaskID, p.TagID, ok = strings.Cut(c.EntityID, ":")
		if !ok || p.TaskID == "" || p.TagID == "" {
			return false, nil
		}
	}
	ok, err := shouldApplyRemoteTx(tx, "task_tags", "task_id = ? AND tag_id = ?", []any{p.TaskID, p.TagID}, c.UpdatedAtMs, c.UpdatedByDevice)
	if err != nil || !ok {
		return false, err
	}
	tRows, err := tx.Query(`SELECT 1 FROM tasks WHERE id = ?`, p.TaskID)
	if err != nil || len(tRows.Values) == 0 {
		return false, err
	}
	gRows, err := tx.Query(`SELECT 1 FROM tags WHERE id = ?`, p.TagID)
	if err != nil || len(gRows.Values) == 0 {
		return false, err
	}
	_, err = tx.Execute(
		`INSERT INTO task_tags (
			task_id, tag_id, updated_at_ms, updated_by_device, deleted_at_ms, server_seq
		) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(task_id, tag_id) DO UPDATE SET
			updated_at_ms = excluded.updated_at_ms, updated_by_device = excluded.updated_by_device,
			deleted_at_ms = excluded.deleted_at_ms, server_seq = excluded.server_seq`,
		p.TaskID, p.TagID, c.UpdatedAtMs, c.UpdatedByDevice, nullableInt64Arg(c.DeletedAtMs), c.ServerSeq,
	)
	return err == nil, err
}

func applyRemoteFocusTx(tx *sqlite.Tx, c syncproto.ChangeRecord) (bool, error) {
	ok, err := shouldApplyRemoteTx(tx, "focus_sessions", "id = ?", []any{c.EntityID}, c.UpdatedAtMs, c.UpdatedByDevice)
	if err != nil || !ok {
		return false, err
	}
	var item domain.FocusSession
	if len(c.Payload) > 0 {
		if err := json.Unmarshal(c.Payload, &item); err != nil {
			return false, err
		}
	}
	item.ID = c.EntityID
	if item.TaskID != nil && *item.TaskID != "" {
		tRows, err := tx.Query(`SELECT 1 FROM tasks WHERE id = ?`, *item.TaskID)
		if err != nil {
			return false, err
		}
		if len(tRows.Values) == 0 {
			item.TaskID = nil
		}
	}
	_, err = tx.Execute(
		`INSERT INTO focus_sessions (
			id, task_id, mode, planned_sec, actual_sec,
			started_at_ms, ended_at_ms, status, note,
			updated_at_ms, updated_by_device, deleted_at_ms, server_seq
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			task_id = excluded.task_id, mode = excluded.mode,
			planned_sec = excluded.planned_sec, actual_sec = excluded.actual_sec,
			started_at_ms = excluded.started_at_ms, ended_at_ms = excluded.ended_at_ms,
			status = excluded.status, note = excluded.note,
			updated_at_ms = excluded.updated_at_ms, updated_by_device = excluded.updated_by_device,
			deleted_at_ms = excluded.deleted_at_ms, server_seq = excluded.server_seq`,
		item.ID, nullableStringArg(item.TaskID), string(item.Mode), item.PlannedSec, item.ActualSec,
		item.StartedAtMs, item.EndedAtMs, string(item.Status), item.Note,
		c.UpdatedAtMs, c.UpdatedByDevice, nullableInt64Arg(c.DeletedAtMs), c.ServerSeq,
	)
	return err == nil, err
}
