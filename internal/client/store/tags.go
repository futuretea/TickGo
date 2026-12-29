package store

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
	"github.com/futuretea/tickgo/internal/domain"
	"github.com/futuretea/tickgo/internal/syncproto"
)

// TagInput holds fields for creating or renaming a tag.
type TagInput struct {
	Name  string `json:"name"`
	Color string `json:"color,omitempty"`
}

// TaskTagPayload is the sync payload for a task-tag association row.
type TaskTagPayload struct {
	TaskID string `json:"taskId"`
	TagID  string `json:"tagId"`
}

// ListTags returns all active tags sorted alphabetically.
func (s *Store) ListTags(ctx context.Context) ([]domain.Tag, error) {
	rows, err := s.db.Query(ctx, `
		SELECT id, name, color, updated_at_ms, updated_by_device, deleted_at_ms, server_seq
		FROM tags
		WHERE deleted_at_ms IS NULL
		ORDER BY normalized_name ASC
	`)
	if err != nil {
		return nil, fmt.Errorf("list tags: %w", err)
	}
	out := make([]domain.Tag, 0, len(rows.Values))
	for _, r := range rows.Values {
		out = append(out, scanTag(r))
	}
	return out, nil
}

// CreateTag creates a tag or returns the existing active tag with the same normalized name.
func (s *Store) CreateTag(ctx context.Context, in TagInput) (domain.Tag, error) {
	var result domain.Tag
	err := s.db.TransactionFunc(ctx, func(tx *sqlite.Tx) error {
		tag, err := createTagTx(tx, s, in)
		if err != nil {
			return err
		}
		result = tag
		return nil
	})
	if err != nil {
		return domain.Tag{}, fmt.Errorf("create tag: %w", err)
	}
	return result, nil
}

func createTagTx(tx *sqlite.Tx, s *Store, in TagInput) (domain.Tag, error) {
	display, norm, err := domain.ValidateTagName(in.Name)
	if err != nil {
		return domain.Tag{}, err
	}
	color := in.Color
	if color == "" {
		color = "#0ea5e9"
	}
	existingRows, err := tx.Query(
		`SELECT id, name, color, updated_at_ms, updated_by_device, deleted_at_ms, server_seq
		FROM tags WHERE normalized_name = ? AND deleted_at_ms IS NULL`,
		norm,
	)
	if err != nil {
		return domain.Tag{}, err
	}
	if len(existingRows.Values) > 0 {
		return scanTag(existingRows.Values[0]), nil
	}

	now := s.nextTimestampMs()
	tag := domain.Tag{
		ID:    domain.NewIDAt(time.UnixMilli(now)),
		Name:  display,
		Color: color,
		SyncEnvelope: domain.SyncEnvelope{
			UpdatedAtMs:     now,
			UpdatedByDevice: s.deviceID,
		},
	}
	if _, err := tx.Execute(
		`INSERT INTO tags (
			id, name, normalized_name, color,
			updated_at_ms, updated_by_device, deleted_at_ms, server_seq
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		tag.ID, tag.Name, norm, tag.Color,
		tag.UpdatedAtMs, tag.UpdatedByDevice, nil, tag.ServerSeq,
	); err != nil {
		return domain.Tag{}, err
	}
	if err := enqueueOutboxTx(tx, syncproto.EntityTag, tag.ID, tag.UpdatedAtMs, tag.UpdatedByDevice, nil, tag); err != nil {
		return domain.Tag{}, err
	}
	return tag, nil
}

// UpdateTag renames or recolors an existing active tag.
func (s *Store) UpdateTag(ctx context.Context, id string, in TagInput) (domain.Tag, error) {
	display, norm, err := domain.ValidateTagName(in.Name)
	if err != nil {
		return domain.Tag{}, err
	}
	var updated domain.Tag
	err = s.db.TransactionFunc(ctx, func(tx *sqlite.Tx) error {
		existing, err := getTagTx(tx, id)
		if err != nil {
			return err
		}
		now := domain.NextMonotonicMs(s.nextTimestampMs(), existing.UpdatedAtMs)
		existing.Name = display
		if in.Color != "" {
			existing.Color = in.Color
		}
		existing.UpdatedAtMs = now
		existing.UpdatedByDevice = s.deviceID

		if _, err := tx.Execute(
			`UPDATE tags SET name = ?, normalized_name = ?, color = ?, updated_at_ms = ?, updated_by_device = ?
			WHERE id = ? AND deleted_at_ms IS NULL`,
			existing.Name, norm, existing.Color, existing.UpdatedAtMs, existing.UpdatedByDevice, id,
		); err != nil {
			return err
		}
		updated = existing
		return enqueueOutboxTx(tx, syncproto.EntityTag, existing.ID, existing.UpdatedAtMs, existing.UpdatedByDevice, nil, existing)
	})
	if err != nil {
		return domain.Tag{}, fmt.Errorf("update tag: %w", err)
	}
	return updated, nil
}

// DeleteTag soft-deletes a tag and all of its task_tags associations.
func (s *Store) DeleteTag(ctx context.Context, id string) error {
	return s.db.TransactionFunc(ctx, func(tx *sqlite.Tx) error {
		existing, err := getTagTx(tx, id)
		if err != nil {
			return err
		}
		now := domain.NextMonotonicMs(s.nextTimestampMs(), existing.UpdatedAtMs)
		existing.DeletedAtMs = &now
		existing.UpdatedAtMs = now
		existing.UpdatedByDevice = s.deviceID

		assocRows, err := tx.Query(
			`SELECT task_id, updated_at_ms FROM task_tags WHERE tag_id = ? AND deleted_at_ms IS NULL`,
			id,
		)
		if err != nil {
			return err
		}
		for _, r := range assocRows.Values {
			taskID := asString(r[0])
			ts := domain.NextMonotonicMs(s.nextTimestampMs(), asInt64(r[1]))
			if _, err := tx.Execute(
				`UPDATE task_tags SET deleted_at_ms = ?, updated_at_ms = ?, updated_by_device = ?
				WHERE task_id = ? AND tag_id = ?`,
				ts, ts, s.deviceID, taskID, id,
			); err != nil {
				return err
			}
			del := ts
			if err := enqueueOutboxTx(tx, syncproto.EntityTaskTag, taskTagKey(taskID, id), ts, s.deviceID, &del, TaskTagPayload{TaskID: taskID, TagID: id}); err != nil {
				return err
			}
		}

		if _, err := tx.Execute(
			`UPDATE tags SET deleted_at_ms = ?, updated_at_ms = ?, updated_by_device = ? WHERE id = ?`,
			now, existing.UpdatedAtMs, existing.UpdatedByDevice, id,
		); err != nil {
			return err
		}
		return enqueueOutboxTx(tx, syncproto.EntityTag, existing.ID, existing.UpdatedAtMs, existing.UpdatedByDevice, existing.DeletedAtMs, existing)
	})
}

// SetTaskTags reconciles a task's assigned tag IDs using per-association upserts and tombstones.
func (s *Store) SetTaskTags(ctx context.Context, taskID string, tagIDs []string) error {
	desired := slices.Clone(tagIDs)
	slices.Sort(desired)
	desired = slices.Compact(desired)

	return s.db.TransactionFunc(ctx, func(tx *sqlite.Tx) error {
		if _, err := getTaskTx(tx, taskID); err != nil {
			return err
		}
		return setTaskTagsTx(tx, s, taskID, desired)
	})
}

type taskTagState struct {
	updatedAt int64
	deleted   bool
}

func setTaskTagsTx(tx *sqlite.Tx, s *Store, taskID string, desired []string) error {
	if err := ensureActiveTagIDsTx(tx, desired); err != nil {
		return err
	}
	existingRows, err := tx.Query(
		`SELECT tag_id, updated_at_ms, deleted_at_ms FROM task_tags WHERE task_id = ?`,
		taskID,
	)
	if err != nil {
		return err
	}
	current := make(map[string]taskTagState, len(existingRows.Values))
	for _, r := range existingRows.Values {
		current[asString(r[0])] = taskTagState{
			updatedAt: asInt64(r[1]),
			deleted:   r[2] != nil,
		}
	}

	desiredSet := make(map[string]bool, len(desired))
	for _, tagID := range desired {
		if tagID == "" {
			continue
		}
		desiredSet[tagID] = true
		st, exists := current[tagID]
		if exists && !st.deleted {
			continue
		}
		ts := domain.NextMonotonicMs(s.nextTimestampMs(), st.updatedAt)
		if _, err := tx.Execute(
			`INSERT INTO task_tags (task_id, tag_id, updated_at_ms, updated_by_device, deleted_at_ms, server_seq)
			VALUES (?, ?, ?, ?, NULL, 0)
			ON CONFLICT(task_id, tag_id) DO UPDATE SET
				updated_at_ms = excluded.updated_at_ms,
				updated_by_device = excluded.updated_by_device,
				deleted_at_ms = NULL`,
			taskID, tagID, ts, s.deviceID,
		); err != nil {
			return err
		}
		if err := enqueueOutboxTx(tx, syncproto.EntityTaskTag, taskTagKey(taskID, tagID), ts, s.deviceID, nil, TaskTagPayload{TaskID: taskID, TagID: tagID}); err != nil {
			return err
		}
	}

	return tombstoneRemovedTaskTagsTx(tx, s, taskID, current, desiredSet)
}

func tombstoneRemovedTaskTagsTx(tx *sqlite.Tx, s *Store, taskID string, current map[string]taskTagState, desiredSet map[string]bool) error {
	for tagID, st := range current {
		if desiredSet[tagID] || st.deleted {
			continue
		}
		ts := domain.NextMonotonicMs(s.nextTimestampMs(), st.updatedAt)
		if _, err := tx.Execute(
			`UPDATE task_tags SET deleted_at_ms = ?, updated_at_ms = ?, updated_by_device = ?
			WHERE task_id = ? AND tag_id = ?`,
			ts, ts, s.deviceID, taskID, tagID,
		); err != nil {
			return err
		}
		del := ts
		if err := enqueueOutboxTx(tx, syncproto.EntityTaskTag, taskTagKey(taskID, tagID), ts, s.deviceID, &del, TaskTagPayload{TaskID: taskID, TagID: tagID}); err != nil {
			return err
		}
	}
	return nil
}

func taskTagKey(taskID, tagID string) string {
	return taskID + ":" + tagID
}

func getTagTx(tx *sqlite.Tx, id string) (domain.Tag, error) {
	rows, err := tx.Query(
		`SELECT id, name, color, updated_at_ms, updated_by_device, deleted_at_ms, server_seq
		FROM tags WHERE id = ? AND deleted_at_ms IS NULL`,
		id,
	)
	if err != nil {
		return domain.Tag{}, err
	}
	if len(rows.Values) == 0 {
		return domain.Tag{}, fmt.Errorf("tag %q not found", id)
	}
	return scanTag(rows.Values[0]), nil
}

func scanTag(r []any) domain.Tag {
	return domain.Tag{
		ID:    asString(r[0]),
		Name:  asString(r[1]),
		Color: asString(r[2]),
		SyncEnvelope: domain.SyncEnvelope{
			UpdatedAtMs:     asInt64(r[3]),
			UpdatedByDevice: asString(r[4]),
			DeletedAtMs:     asInt64Ptr(r[5]),
			ServerSeq:       asInt64(r[6]),
		},
	}
}
