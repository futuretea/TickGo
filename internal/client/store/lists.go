package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
	"github.com/futuretea/tickgo/internal/domain"
	"github.com/futuretea/tickgo/internal/syncproto"
)

// ListInput carries fields for creating or updating a user list.
type ListInput struct {
	Name      string `json:"name"`
	Color     string `json:"color,omitempty"`
	Icon      string `json:"icon,omitempty"`
	SortOrder *int64 `json:"sortOrder,omitempty"`
	Archived  *bool  `json:"archived,omitempty"`
}

// ListLists returns all non-deleted lists ordered by sort_order, then name.
func (s *Store) ListLists(ctx context.Context) ([]domain.List, error) {
	rows, err := s.db.Query(ctx, `
		SELECT
			id, name, color, icon, sort_order, archived,
			updated_at_ms, updated_by_device, deleted_at_ms, server_seq
		FROM lists
		WHERE deleted_at_ms IS NULL
		ORDER BY sort_order ASC, name COLLATE NOCASE ASC
	`)
	if err != nil {
		return nil, fmt.Errorf("list lists: %w", err)
	}
	out := make([]domain.List, 0, len(rows.Values))
	for _, r := range rows.Values {
		out = append(out, scanList(r))
	}
	return out, nil
}

// CreateList inserts a new custom list and enqueues it in sync_outbox.
func (s *Store) CreateList(ctx context.Context, in ListInput) (domain.List, error) {
	name, err := domain.ValidateListName(in.Name)
	if err != nil {
		return domain.List{}, err
	}
	now := s.nextTimestampMs()
	sortOrder := now
	if in.SortOrder != nil {
		sortOrder = *in.SortOrder
	}
	color := in.Color
	if color == "" {
		color = "#6366f1"
	}
	list := domain.List{
		ID:        domain.NewIDAt(time.UnixMilli(now)),
		Name:      name,
		Color:     color,
		Icon:      in.Icon,
		SortOrder: sortOrder,
		SyncEnvelope: domain.SyncEnvelope{
			UpdatedAtMs:     now,
			UpdatedByDevice: s.deviceID,
		},
	}

	err = s.db.TransactionFunc(ctx, func(tx *sqlite.Tx) error {
		if _, err := tx.Execute(
			`INSERT INTO lists (
				id, name, color, icon, sort_order, archived,
				updated_at_ms, updated_by_device, deleted_at_ms, server_seq
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			list.ID, list.Name, list.Color, list.Icon, list.SortOrder, boolInt(list.Archived),
			list.UpdatedAtMs, list.UpdatedByDevice, nil, list.ServerSeq,
		); err != nil {
			return err
		}
		return enqueueOutboxTx(tx, syncproto.EntityList, list.ID, list.UpdatedAtMs, list.UpdatedByDevice, nil, list)
	})
	if err != nil {
		return domain.List{}, fmt.Errorf("create list: %w", err)
	}
	return list, nil
}

// UpdateList updates an existing non-deleted list and records an outbox entry.
func (s *Store) UpdateList(ctx context.Context, id string, in ListInput) (domain.List, error) {
	name, err := domain.ValidateListName(in.Name)
	if err != nil {
		return domain.List{}, err
	}
	var updated domain.List
	err = s.db.TransactionFunc(ctx, func(tx *sqlite.Tx) error {
		existing, err := getListTx(tx, id)
		if err != nil {
			return err
		}
		now := s.nextTimestampMs()
		existing.Name = name
		if in.Color != "" {
			existing.Color = in.Color
		}
		existing.Icon = in.Icon
		if in.SortOrder != nil {
			existing.SortOrder = *in.SortOrder
		}
		if in.Archived != nil {
			existing.Archived = *in.Archived
		}
		existing.UpdatedAtMs = domain.NextMonotonicMs(now, existing.UpdatedAtMs)
		existing.UpdatedByDevice = s.deviceID

		if _, err := tx.Execute(
			`UPDATE lists
			SET name = ?, color = ?, icon = ?, sort_order = ?, archived = ?,
				updated_at_ms = ?, updated_by_device = ?
			WHERE id = ? AND deleted_at_ms IS NULL`,
			existing.Name, existing.Color, existing.Icon, existing.SortOrder, boolInt(existing.Archived),
			existing.UpdatedAtMs, existing.UpdatedByDevice, existing.ID,
		); err != nil {
			return err
		}
		updated = existing
		return enqueueOutboxTx(tx, syncproto.EntityList, existing.ID, existing.UpdatedAtMs, existing.UpdatedByDevice, nil, existing)
	})
	if err != nil {
		return domain.List{}, fmt.Errorf("update list: %w", err)
	}
	return updated, nil
}

// DeleteList soft-deletes a list and moves its active tasks back to the Inbox (list_id = NULL).
func (s *Store) DeleteList(ctx context.Context, id string) error {
	return s.db.TransactionFunc(ctx, func(tx *sqlite.Tx) error {
		existing, err := getListTx(tx, id)
		if err != nil {
			return err
		}
		now := domain.NextMonotonicMs(s.nextTimestampMs(), existing.UpdatedAtMs)
		existing.DeletedAtMs = &now
		existing.UpdatedAtMs = now
		existing.UpdatedByDevice = s.deviceID

		// Move tasks in this list back to Inbox and enqueue their updated state for sync.
		taskRows, err := tx.Query(
			`SELECT
				id, list_id, title, notes, status, priority,
				due_at_ms, due_all_day, due_tz, remind_at_ms, recurrence_rule,
				completed_at_ms, sort_order, created_at_ms,
				updated_at_ms, updated_by_device, deleted_at_ms, server_seq
			FROM tasks WHERE list_id = ? AND deleted_at_ms IS NULL`,
			id,
		)
		if err != nil {
			return err
		}
		for _, r := range taskRows.Values {
			task := scanTask(r)
			task.ListID = nil
			task.UpdatedAtMs = domain.NextMonotonicMs(s.nextTimestampMs(), task.UpdatedAtMs)
			task.UpdatedByDevice = s.deviceID
			if _, err := tx.Execute(
				`UPDATE tasks SET list_id = NULL, updated_at_ms = ?, updated_by_device = ? WHERE id = ?`,
				task.UpdatedAtMs, task.UpdatedByDevice, task.ID,
			); err != nil {
				return err
			}
			if err := enqueueOutboxTx(tx, syncproto.EntityTask, task.ID, task.UpdatedAtMs, task.UpdatedByDevice, nil, task); err != nil {
				return err
			}
		}

		if _, err := tx.Execute(
			`UPDATE lists SET deleted_at_ms = ?, updated_at_ms = ?, updated_by_device = ? WHERE id = ?`,
			now, existing.UpdatedAtMs, existing.UpdatedByDevice, id,
		); err != nil {
			return err
		}
		return enqueueOutboxTx(tx, syncproto.EntityList, existing.ID, existing.UpdatedAtMs, existing.UpdatedByDevice, existing.DeletedAtMs, existing)
	})
}

func getListTx(tx *sqlite.Tx, id string) (domain.List, error) {
	rows, err := tx.Query(
		`SELECT
			id, name, color, icon, sort_order, archived,
			updated_at_ms, updated_by_device, deleted_at_ms, server_seq
		FROM lists WHERE id = ? AND deleted_at_ms IS NULL`,
		id,
	)
	if err != nil {
		return domain.List{}, err
	}
	if len(rows.Values) == 0 {
		return domain.List{}, fmt.Errorf("list %q not found", id)
	}
	return scanList(rows.Values[0]), nil
}

func scanList(r []any) domain.List {
	return domain.List{
		ID:        asString(r[0]),
		Name:      asString(r[1]),
		Color:     asString(r[2]),
		Icon:      asString(r[3]),
		SortOrder: asInt64(r[4]),
		Archived:  asInt64(r[5]) != 0,
		SyncEnvelope: domain.SyncEnvelope{
			UpdatedAtMs:     asInt64(r[6]),
			UpdatedByDevice: asString(r[7]),
			DeletedAtMs:     asInt64Ptr(r[8]),
			ServerSeq:       asInt64(r[9]),
		},
	}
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

func boolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}
