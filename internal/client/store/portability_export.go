package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
	"github.com/futuretea/tickgo/internal/domain"
)

const (
	// ExportSnapshotVersion identifies the portable TickGo JSON backup schema version.
	ExportSnapshotVersion = 1
	// MaxImportSnapshotBytes caps imported JSON backup size (32 MiB) to guard memory usage.
	MaxImportSnapshotBytes = 32 << 20
)

// ErrInvalidSnapshot indicates an imported backup payload failed schema or integrity validation.
var ErrInvalidSnapshot = errors.New("invalid backup snapshot")

// ImportConflictMode controls how ImportSnapshot handles entities whose ID already exists locally.
type ImportConflictMode string

const (
	// ImportConflictSkip preserves existing active local entities (default, idempotent merge).
	ImportConflictSkip ImportConflictMode = "skip"
	// ImportConflictOverwrite updates matching active local entities with imported fields without deleting unrelated local rows.
	ImportConflictOverwrite ImportConflictMode = "overwrite"
)

// DataSnapshot is the portable, credential-free JSON backup format for a local TickGo workspace.
type DataSnapshot struct {
	Version       int                   `json:"version"`
	ExportedAtMs  int64                 `json:"exportedAtMs"`
	AppVersion    string                `json:"appVersion,omitempty"`
	Lists         []domain.List         `json:"lists"`
	Tags          []domain.Tag          `json:"tags"`
	Tasks         []domain.Task         `json:"tasks"`
	Subtasks      []domain.Subtask      `json:"subtasks"`
	TaskTags      []TaskTagPayload      `json:"taskTags"`
	FocusSessions []domain.FocusSession `json:"focusSessions"`
}

// ExportResult returns the serialized JSON backup along with exported entity counts.
type ExportResult struct {
	Version       int    `json:"version"`
	ExportedAtMs  int64  `json:"exportedAtMs"`
	ListsCount    int    `json:"listsCount"`
	TagsCount     int    `json:"tagsCount"`
	TasksCount    int    `json:"tasksCount"`
	SubtasksCount int    `json:"subtasksCount"`
	TaskTagsCount int    `json:"taskTagsCount"`
	FocusCount    int    `json:"focusCount"`
	JSON          string `json:"json"`
}

// ImportResult reports how many entities were imported vs skipped during ImportSnapshot.
type ImportResult struct {
	Mode             ImportConflictMode `json:"mode"`
	ListsImported    int                `json:"listsImported"`
	ListsSkipped     int                `json:"listsSkipped"`
	TagsImported     int                `json:"tagsImported"`
	TagsSkipped      int                `json:"tagsSkipped"`
	TasksImported    int                `json:"tasksImported"`
	TasksSkipped     int                `json:"tasksSkipped"`
	SubtasksImported int                `json:"subtasksImported"`
	SubtasksSkipped  int                `json:"subtasksSkipped"`
	TaskTagsImported int                `json:"taskTagsImported"`
	TaskTagsSkipped  int                `json:"taskTagsSkipped"`
	FocusImported    int                `json:"focusImported"`
	FocusSkipped     int                `json:"focusSkipped"`
}

// TotalImported returns the total number of created or updated records across all entity tables.
func (r ImportResult) TotalImported() int {
	return r.ListsImported + r.TagsImported + r.TasksImported +
		r.SubtasksImported + r.TaskTagsImported + r.FocusImported
}

// ExportSnapshot produces a point-in-time portable JSON backup of all active domain entities.
// Secrets, sync tokens, AI API keys, sync_meta, sync_outbox, and local AI undo batches are never exported.
func (s *Store) ExportSnapshot(ctx context.Context, appVersion string) (ExportResult, error) {
	nowMs := time.Now().UnixMilli()
	snap := DataSnapshot{
		Version:       ExportSnapshotVersion,
		ExportedAtMs:  nowMs,
		AppVersion:    appVersion,
		Lists:         []domain.List{},
		Tags:          []domain.Tag{},
		Tasks:         []domain.Task{},
		Subtasks:      []domain.Subtask{},
		TaskTags:      []TaskTagPayload{},
		FocusSessions: []domain.FocusSession{},
	}

	err := s.db.TransactionFunc(ctx, func(tx *sqlite.Tx) error {
		var err error
		if snap.Lists, err = queryActiveListsExportTx(tx); err != nil {
			return err
		}
		if snap.Tags, err = queryActiveTagsExportTx(tx); err != nil {
			return err
		}
		if snap.Tasks, err = queryActiveTasksExportTx(tx, s.hasTimeBlockCols); err != nil {
			return err
		}
		if snap.Subtasks, err = queryActiveSubtasksExportTx(tx); err != nil {
			return err
		}
		if snap.TaskTags, err = queryActiveTaskTagsExportTx(tx); err != nil {
			return err
		}
		snap.FocusSessions, err = queryActiveFocusExportTx(tx)
		return err
	})
	if err != nil {
		return ExportResult{}, fmt.Errorf("export snapshot: %w", err)
	}

	raw, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return ExportResult{}, fmt.Errorf("marshal export snapshot: %w", err)
	}
	raw = append(raw, '\n')

	return ExportResult{
		Version:       snap.Version,
		ExportedAtMs:  snap.ExportedAtMs,
		ListsCount:    len(snap.Lists),
		TagsCount:     len(snap.Tags),
		TasksCount:    len(snap.Tasks),
		SubtasksCount: len(snap.Subtasks),
		TaskTagsCount: len(snap.TaskTags),
		FocusCount:    len(snap.FocusSessions),
		JSON:          string(raw),
	}, nil
}

func queryActiveListsExportTx(tx *sqlite.Tx) ([]domain.List, error) {
	rows, err := tx.Query(`
		SELECT id, name, color, icon, sort_order, archived,
		       updated_at_ms, updated_by_device, deleted_at_ms, server_seq
		FROM lists
		WHERE deleted_at_ms IS NULL
		ORDER BY sort_order ASC, id ASC
	`)
	if err != nil {
		return nil, err
	}
	out := make([]domain.List, 0, len(rows.Values))
	for _, r := range rows.Values {
		item := scanList(r)
		item.DeletedAtMs = nil
		item.ServerSeq = 0
		out = append(out, item)
	}
	return out, nil
}

func queryActiveTagsExportTx(tx *sqlite.Tx) ([]domain.Tag, error) {
	rows, err := tx.Query(`
		SELECT id, name, color, updated_at_ms, updated_by_device, deleted_at_ms, server_seq
		FROM tags
		WHERE deleted_at_ms IS NULL
		ORDER BY normalized_name ASC, id ASC
	`)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Tag, 0, len(rows.Values))
	for _, r := range rows.Values {
		item := scanTag(r)
		item.DeletedAtMs = nil
		item.ServerSeq = 0
		out = append(out, item)
	}
	return out, nil
}

func queryActiveTasksExportTx(tx *sqlite.Tx, hasTimeBlock bool) ([]domain.Task, error) {
	rows, err := tx.Query(`
		SELECT ` + taskSelectColsWithActiveListFor(hasTimeBlock) + `
		FROM tasks t
		` + activeListJoinSQL + `
		WHERE t.deleted_at_ms IS NULL
		ORDER BY t.created_at_ms ASC, t.id ASC
	`)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Task, 0, len(rows.Values))
	for _, r := range rows.Values {
		item := scanTask(r)
		item.DeletedAtMs = nil
		item.ServerSeq = 0
		out = append(out, item)
	}
	return out, nil
}

func queryActiveSubtasksExportTx(tx *sqlite.Tx) ([]domain.Subtask, error) {
	rows, err := tx.Query(`
		SELECT s.id, s.task_id, s.title, s.done, s.sort_order,
		       s.updated_at_ms, s.updated_by_device, s.deleted_at_ms, s.server_seq
		FROM subtasks s
		JOIN tasks t ON t.id = s.task_id
		WHERE s.deleted_at_ms IS NULL AND t.deleted_at_ms IS NULL
		ORDER BY s.task_id ASC, s.sort_order ASC, s.id ASC
	`)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Subtask, 0, len(rows.Values))
	for _, r := range rows.Values {
		item := scanSubtask(r)
		item.DeletedAtMs = nil
		item.ServerSeq = 0
		out = append(out, item)
	}
	return out, nil
}

func queryActiveTaskTagsExportTx(tx *sqlite.Tx) ([]TaskTagPayload, error) {
	rows, err := tx.Query(`
		SELECT tt.task_id, tt.tag_id
		FROM task_tags tt
		JOIN tasks t ON t.id = tt.task_id
		JOIN tags g ON g.id = tt.tag_id
		WHERE tt.deleted_at_ms IS NULL AND t.deleted_at_ms IS NULL AND g.deleted_at_ms IS NULL
		ORDER BY tt.task_id ASC, tt.tag_id ASC
	`)
	if err != nil {
		return nil, err
	}
	out := make([]TaskTagPayload, 0, len(rows.Values))
	for _, r := range rows.Values {
		out = append(out, TaskTagPayload{
			TaskID: asString(r[0]),
			TagID:  asString(r[1]),
		})
	}
	return out, nil
}

func queryActiveFocusExportTx(tx *sqlite.Tx) ([]domain.FocusSession, error) {
	rows, err := tx.Query(`
		SELECT f.id, t.id, f.mode, f.planned_sec, f.actual_sec,
		       f.started_at_ms, f.ended_at_ms, f.status, f.note,
		       f.updated_at_ms, f.updated_by_device, f.deleted_at_ms, f.server_seq
		FROM focus_sessions f
		LEFT JOIN tasks t ON t.id = f.task_id AND t.deleted_at_ms IS NULL
		WHERE f.deleted_at_ms IS NULL
		ORDER BY f.started_at_ms ASC, f.id ASC
	`)
	if err != nil {
		return nil, err
	}
	out := make([]domain.FocusSession, 0, len(rows.Values))
	for _, r := range rows.Values {
		item := scanFocusSession(r)
		item.DeletedAtMs = nil
		item.ServerSeq = 0
		out = append(out, item)
	}
	return out, nil
}
