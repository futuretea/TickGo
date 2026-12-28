package store

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/futuretea/tickgo/internal/domain"
	"github.com/futuretea/tickgo/internal/syncproto"
)

// ParseAndValidateSnapshot decodes and validates a portable JSON backup before any DB writes occur.
// Validation enforces sync wire limits (ID length, composite task_tags key safety, per-record payload size)
// so imported rows can never poison sync_outbox on cloud push.
func ParseAndValidateSnapshot(raw []byte) (DataSnapshot, error) {
	if len(raw) == 0 {
		return DataSnapshot{}, fmt.Errorf("%w: empty snapshot", ErrInvalidSnapshot)
	}
	if len(raw) > MaxImportSnapshotBytes {
		return DataSnapshot{}, fmt.Errorf("%w: snapshot exceeds %d bytes", ErrInvalidSnapshot, MaxImportSnapshotBytes)
	}
	var snap DataSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return DataSnapshot{}, fmt.Errorf("%w: decode JSON: %v", ErrInvalidSnapshot, err)
	}
	if snap.Version != ExportSnapshotVersion {
		return DataSnapshot{}, fmt.Errorf("%w: unsupported snapshot version %d (expected %d)", ErrInvalidSnapshot, snap.Version, ExportSnapshotVersion)
	}
	if err := validateSnapshotEntities(&snap); err != nil {
		return DataSnapshot{}, err
	}
	return snap, nil
}

func validateEntityID(kind string, idx int, raw string, forbidColon bool) (string, error) {
	id := strings.TrimSpace(raw)
	if id == "" {
		return "", fmt.Errorf("%w: %s[%d] requires non-empty id", ErrInvalidSnapshot, kind, idx)
	}
	if len(id) > syncproto.MaxEntityIDLen {
		return "", fmt.Errorf("%w: %s[%d] id exceeds %d bytes", ErrInvalidSnapshot, kind, idx, syncproto.MaxEntityIDLen)
	}
	if forbidColon && strings.ContainsRune(id, ':') {
		return "", fmt.Errorf("%w: %s[%d] id %q cannot contain ':'", ErrInvalidSnapshot, kind, idx, id)
	}
	return id, nil
}

func validatePayloadSize(kind, id string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("%w: marshal %s %q: %v", ErrInvalidSnapshot, kind, id, err)
	}
	if len(b) > syncproto.MaxRecordPayloadBytes {
		return fmt.Errorf("%w: %s %q payload exceeds %d bytes", ErrInvalidSnapshot, kind, id, syncproto.MaxRecordPayloadBytes)
	}
	return nil
}

func trimOptionalIDPtr(p *string) *string {
	if p == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*p)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func validateSnapshotEntities(snap *DataSnapshot) error {
	if err := validateSnapshotLists(snap.Lists); err != nil {
		return err
	}
	if err := validateSnapshotTags(snap.Tags); err != nil {
		return err
	}
	if err := validateSnapshotTasks(snap.Tasks); err != nil {
		return err
	}
	if err := validateSnapshotSubtasks(snap.Subtasks); err != nil {
		return err
	}
	if err := validateSnapshotTaskTags(snap.TaskTags); err != nil {
		return err
	}
	return validateSnapshotFocusSessions(snap.FocusSessions)
}

func validateSnapshotLists(lists []domain.List) error {
	seen := make(map[string]struct{}, len(lists))
	for i := range lists {
		id, err := validateEntityID("list", i, lists[i].ID, false)
		if err != nil {
			return err
		}
		name, err := domain.ValidateListName(lists[i].Name)
		if err != nil {
			return fmt.Errorf("%w: list[%d]: %v", ErrInvalidSnapshot, i, err)
		}
		if _, dup := seen[id]; dup {
			return fmt.Errorf("%w: duplicate list id %q", ErrInvalidSnapshot, id)
		}
		seen[id] = struct{}{}
		lists[i].ID = id
		lists[i].Name = name
		if err := validatePayloadSize("list", id, lists[i]); err != nil {
			return err
		}
	}
	return nil
}

func validateSnapshotTags(tags []domain.Tag) error {
	seen := make(map[string]struct{}, len(tags))
	for i := range tags {
		id, err := validateEntityID("tag", i, tags[i].ID, true)
		if err != nil {
			return err
		}
		display, _, err := domain.ValidateTagName(tags[i].Name)
		if err != nil {
			return fmt.Errorf("%w: tag[%d]: %v", ErrInvalidSnapshot, i, err)
		}
		if _, dup := seen[id]; dup {
			return fmt.Errorf("%w: duplicate tag id %q", ErrInvalidSnapshot, id)
		}
		seen[id] = struct{}{}
		tags[i].ID = id
		tags[i].Name = display
		if err := validatePayloadSize("tag", id, tags[i]); err != nil {
			return err
		}
	}
	return nil
}

func validateSnapshotTaskFields(t *domain.Task) error {
	title, err := domain.ValidateTaskTitle(t.Title)
	if err != nil {
		return fmt.Errorf("%w: task %q: %v", ErrInvalidSnapshot, t.ID, err)
	}
	t.Title = title
	t.ListID = trimOptionalIDPtr(t.ListID)
	if !t.Status.Valid() {
		return fmt.Errorf("%w: task %q has invalid status %q", ErrInvalidSnapshot, t.ID, t.Status)
	}
	if !t.Priority.Valid() {
		return fmt.Errorf("%w: task %q has invalid priority %d", ErrInvalidSnapshot, t.ID, t.Priority)
	}
	if _, err := domain.ParseRecurrence(t.RecurrenceRule); err != nil {
		return fmt.Errorf("%w: task %q invalid recurrence: %v", ErrInvalidSnapshot, t.ID, err)
	}
	if err := domain.ValidateTimeBlock(t.StartAtMs, t.DurationMin); err != nil {
		return fmt.Errorf("%w: task %q invalid time block: %v", ErrInvalidSnapshot, t.ID, err)
	}
	if t.StartAtMs != nil {
		t.DueAllDay = false
		if t.DueAtMs == nil {
			endMs := domain.TimeBlockDueAtMs(*t.StartAtMs, t.DurationMin, t.DueTZ)
			t.DueAtMs = &endMs
		}
	}
	return validatePayloadSize("task", t.ID, *t)
}

func validateSnapshotTasks(tasks []domain.Task) error {
	seen := make(map[string]struct{}, len(tasks))
	for i := range tasks {
		id, err := validateEntityID("task", i, tasks[i].ID, true)
		if err != nil {
			return err
		}
		if _, dup := seen[id]; dup {
			return fmt.Errorf("%w: duplicate task id %q", ErrInvalidSnapshot, id)
		}
		seen[id] = struct{}{}
		tasks[i].ID = id
		if err := validateSnapshotTaskFields(&tasks[i]); err != nil {
			return err
		}
	}
	return nil
}

func validateSnapshotSubtasks(subs []domain.Subtask) error {
	seen := make(map[string]struct{}, len(subs))
	for i := range subs {
		id, err := validateEntityID("subtask", i, subs[i].ID, false)
		if err != nil {
			return err
		}
		taskID := strings.TrimSpace(subs[i].TaskID)
		title, err := domain.ValidateSubtaskTitle(subs[i].Title)
		if err != nil || taskID == "" {
			return fmt.Errorf("%w: subtask[%d] requires non-empty taskId and title", ErrInvalidSnapshot, i)
		}
		if _, dup := seen[id]; dup {
			return fmt.Errorf("%w: duplicate subtask id %q", ErrInvalidSnapshot, id)
		}
		seen[id] = struct{}{}
		subs[i].ID = id
		subs[i].TaskID = taskID
		subs[i].Title = title
		if err := validatePayloadSize("subtask", id, subs[i]); err != nil {
			return err
		}
	}
	return nil
}

func validateSnapshotTaskTags(items []TaskTagPayload) error {
	for i := range items {
		tid := strings.TrimSpace(items[i].TaskID)
		tagID := strings.TrimSpace(items[i].TagID)
		if tid == "" || tagID == "" {
			return fmt.Errorf("%w: taskTags[%d] requires non-empty taskId and tagId", ErrInvalidSnapshot, i)
		}
		if strings.ContainsRune(tid, ':') || strings.ContainsRune(tagID, ':') {
			return fmt.Errorf("%w: taskTags[%d] IDs cannot contain ':'", ErrInvalidSnapshot, i)
		}
		if len(taskTagKey(tid, tagID)) > syncproto.MaxEntityIDLen {
			return fmt.Errorf("%w: taskTags[%d] composite key exceeds %d bytes", ErrInvalidSnapshot, i, syncproto.MaxEntityIDLen)
		}
		items[i].TaskID = tid
		items[i].TagID = tagID
	}
	return nil
}

func validateSnapshotFocusSessions(sessions []domain.FocusSession) error {
	seen := make(map[string]struct{}, len(sessions))
	for i := range sessions {
		f := &sessions[i]
		id, err := validateEntityID("focusSession", i, f.ID, false)
		if err != nil {
			return err
		}
		if _, dup := seen[id]; dup {
			return fmt.Errorf("%w: duplicate focus session id %q", ErrInvalidSnapshot, id)
		}
		seen[id] = struct{}{}
		f.ID = id
		f.TaskID = trimOptionalIDPtr(f.TaskID)
		if f.Mode != domain.FocusModePomodoro && f.Mode != domain.FocusModeStopwatch {
			return fmt.Errorf("%w: focus session %q has invalid mode %q", ErrInvalidSnapshot, id, f.Mode)
		}
		if f.Status != domain.FocusStatusCompleted && f.Status != domain.FocusStatusAborted {
			return fmt.Errorf("%w: focus session %q has invalid status %q", ErrInvalidSnapshot, id, f.Status)
		}
		if f.PlannedSec < 0 || f.ActualSec < 0 {
			return fmt.Errorf("%w: focus session %q durations cannot be negative", ErrInvalidSnapshot, id)
		}
		if err := validatePayloadSize("focusSession", id, *f); err != nil {
			return err
		}
	}
	return nil
}
