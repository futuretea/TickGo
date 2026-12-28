package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/egoist/mygo/plugins/sqlite"
	"github.com/futuretea/tickgo/internal/syncproto"
)

// OutboxAck identifies a pushed outbox entry and the timestamp snapshot that was transmitted.
type OutboxAck struct {
	EntityType  syncproto.EntityType
	EntityID    string
	UpdatedAtMs int64
}

// GetMeta reads a local metadata value from sync_meta, returning "" if absent.
func (s *Store) GetMeta(ctx context.Context, key string) (string, error) {
	rows, err := s.db.Query(ctx, "SELECT value FROM sync_meta WHERE key = ?", key)
	if err != nil {
		return "", err
	}
	if len(rows.Values) == 0 || len(rows.Values[0]) == 0 {
		return "", nil
	}
	return asString(rows.Values[0][0]), nil
}

// SetMeta upserts a local metadata key/value pair in sync_meta.
func (s *Store) SetMeta(ctx context.Context, key, value string) error {
	_, err := s.db.Execute(
		ctx,
		`INSERT INTO sync_meta (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		key, value,
	)
	return err
}

// DeleteMeta removes a key from sync_meta.
func (s *Store) DeleteMeta(ctx context.Context, key string) error {
	_, err := s.db.Execute(ctx, "DELETE FROM sync_meta WHERE key = ?", key)
	return err
}

// LastServerSeq returns the client's persisted incremental pull cursor.
func (s *Store) LastServerSeq(ctx context.Context) (int64, error) {
	raw, err := s.GetMeta(ctx, "last_server_seq")
	if err != nil || raw == "" {
		return 0, err
	}
	return strconv.ParseInt(raw, 10, 64)
}

// ReadOutbox returns up to limit pending local mutations ordered parent-before-child, then oldest first.
func (s *Store) ReadOutbox(ctx context.Context, limit int) ([]syncproto.ChangeRecord, error) {
	if limit <= 0 {
		limit = 200
	}
	rows, err := s.db.Query(ctx, `
		SELECT entity_type, entity_id, updated_at_ms, updated_by_device, deleted_at_ms, payload_json
		FROM sync_outbox
		ORDER BY
			CASE entity_type
				WHEN 'list' THEN 1
				WHEN 'tag' THEN 2
				WHEN 'task' THEN 3
				WHEN 'subtask' THEN 4
				WHEN 'task_tag' THEN 5
				WHEN 'focus_session' THEN 6
				ELSE 99
			END ASC,
			created_at_ms ASC
		LIMIT ?
	`, int64(limit))
	if err != nil {
		return nil, fmt.Errorf("read sync_outbox: %w", err)
	}
	out := make([]syncproto.ChangeRecord, 0, len(rows.Values))
	for _, r := range rows.Values {
		rec := syncproto.ChangeRecord{
			EntityType:      syncproto.EntityType(asString(r[0])),
			EntityID:        asString(r[1]),
			UpdatedAtMs:     asInt64(r[2]),
			UpdatedByDevice: asString(r[3]),
			DeletedAtMs:     asInt64Ptr(r[4]),
		}
		if payload := asString(r[5]); payload != "" {
			rec.Payload = json.RawMessage(payload)
		}
		out = append(out, rec)
	}
	return out, nil
}

// AckOutbox removes acknowledged entries only when no newer local edit superseded them in-flight.
func (s *Store) AckOutbox(ctx context.Context, acks []OutboxAck) error {
	if len(acks) == 0 {
		return nil
	}
	return s.db.TransactionFunc(ctx, func(tx *sqlite.Tx) error {
		for _, ack := range acks {
			if _, err := tx.Execute(
				`DELETE FROM sync_outbox
				WHERE entity_type = ? AND entity_id = ? AND updated_at_ms <= ?`,
				string(ack.EntityType), ack.EntityID, ack.UpdatedAtMs,
			); err != nil {
				return err
			}
		}
		return nil
	})
}

// EnqueueAllForInitialSync populates sync_outbox with all existing local rows so offline
// data created before signing in is uploaded without loss.
func (s *Store) EnqueueAllForInitialSync(ctx context.Context) error {
	return s.db.TransactionFunc(ctx, func(tx *sqlite.Tx) error {
		if err := enqueueListsTx(tx); err != nil {
			return err
		}
		if err := enqueueTagsTx(tx); err != nil {
			return err
		}
		if err := enqueueTasksTx(tx); err != nil {
			return err
		}
		if err := enqueueSubtasksTx(tx); err != nil {
			return err
		}
		if err := enqueueTaskTagsTx(tx); err != nil {
			return err
		}
		return enqueueFocusSessionsTx(tx)
	})
}

func enqueueListsTx(tx *sqlite.Tx) error {
	rows, err := tx.Query(`SELECT id, name, color, icon, sort_order, archived, updated_at_ms, updated_by_device, deleted_at_ms, server_seq FROM lists`)
	if err != nil {
		return err
	}
	for _, r := range rows.Values {
		l := scanList(r)
		if err := enqueueOutboxTx(tx, syncproto.EntityList, l.ID, l.UpdatedAtMs, l.UpdatedByDevice, l.DeletedAtMs, l); err != nil {
			return err
		}
	}
	return nil
}

func enqueueTagsTx(tx *sqlite.Tx) error {
	rows, err := tx.Query(`SELECT id, name, color, updated_at_ms, updated_by_device, deleted_at_ms, server_seq FROM tags`)
	if err != nil {
		return err
	}
	for _, r := range rows.Values {
		tg := scanTag(r)
		if err := enqueueOutboxTx(tx, syncproto.EntityTag, tg.ID, tg.UpdatedAtMs, tg.UpdatedByDevice, tg.DeletedAtMs, tg); err != nil {
			return err
		}
	}
	return nil
}

func enqueueTasksTx(tx *sqlite.Tx) error {
	rows, err := tx.Query(`SELECT id, list_id, title, notes, status, priority, due_at_ms, due_all_day, due_tz, remind_at_ms, recurrence_rule, completed_at_ms, sort_order, created_at_ms, updated_at_ms, updated_by_device, deleted_at_ms, server_seq FROM tasks`)
	if err != nil {
		return err
	}
	for _, r := range rows.Values {
		t := scanTask(r)
		if err := enqueueOutboxTx(tx, syncproto.EntityTask, t.ID, t.UpdatedAtMs, t.UpdatedByDevice, t.DeletedAtMs, t); err != nil {
			return err
		}
	}
	return nil
}

func enqueueSubtasksTx(tx *sqlite.Tx) error {
	rows, err := tx.Query(`SELECT id, task_id, title, done, sort_order, updated_at_ms, updated_by_device, deleted_at_ms, server_seq FROM subtasks`)
	if err != nil {
		return err
	}
	for _, r := range rows.Values {
		sub := scanSubtask(r)
		if err := enqueueOutboxTx(tx, syncproto.EntitySubtask, sub.ID, sub.UpdatedAtMs, sub.UpdatedByDevice, sub.DeletedAtMs, sub); err != nil {
			return err
		}
	}
	return nil
}

func enqueueTaskTagsTx(tx *sqlite.Tx) error {
	rows, err := tx.Query(`SELECT task_id, tag_id, updated_at_ms, updated_by_device, deleted_at_ms FROM task_tags`)
	if err != nil {
		return err
	}
	for _, r := range rows.Values {
		tid, tagID := asString(r[0]), asString(r[1])
		if err := enqueueOutboxTx(tx, syncproto.EntityTaskTag, taskTagKey(tid, tagID), asInt64(r[2]), asString(r[3]), asInt64Ptr(r[4]), TaskTagPayload{TaskID: tid, TagID: tagID}); err != nil {
			return err
		}
	}
	return nil
}

func enqueueFocusSessionsTx(tx *sqlite.Tx) error {
	rows, err := tx.Query(`SELECT id, task_id, mode, planned_sec, actual_sec, started_at_ms, ended_at_ms, status, note, updated_at_ms, updated_by_device, deleted_at_ms, server_seq FROM focus_sessions`)
	if err != nil {
		return err
	}
	for _, r := range rows.Values {
		fs := scanFocusSession(r)
		if err := enqueueOutboxTx(tx, syncproto.EntityFocusSession, fs.ID, fs.UpdatedAtMs, fs.UpdatedByDevice, fs.DeletedAtMs, fs); err != nil {
			return err
		}
	}
	return nil
}

func enqueueOutboxTx(
	tx *sqlite.Tx,
	entityType syncproto.EntityType,
	entityID string,
	updatedAtMs int64,
	updatedByDevice string,
	deletedAtMs *int64,
	payload any,
) error {
	var payloadJSON any
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return fmt.Errorf("marshal outbox payload: %w", err)
		}
		payloadJSON = string(b)
	}
	var delArg any
	if deletedAtMs != nil {
		delArg = *deletedAtMs
	}
	_, err := tx.Execute(
		`INSERT INTO sync_outbox (
			entity_type, entity_id, updated_at_ms, updated_by_device,
			deleted_at_ms, payload_json, created_at_ms
		) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(entity_type, entity_id) DO UPDATE SET
			updated_at_ms = excluded.updated_at_ms,
			updated_by_device = excluded.updated_by_device,
			deleted_at_ms = excluded.deleted_at_ms,
			payload_json = excluded.payload_json`,
		string(entityType), entityID, updatedAtMs, updatedByDevice, delArg, payloadJSON, updatedAtMs,
	)
	return err
}
