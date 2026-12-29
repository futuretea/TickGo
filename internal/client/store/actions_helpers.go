package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
	"github.com/futuretea/tickgo/internal/domain"
	"github.com/futuretea/tickgo/internal/syncproto"
)

func execAddSubtasksTx(tx *sqlite.Tx, st *batchExecState, idx int, op ActionOp) (ActionEffect, error) {
	if len(op.Titles) == 0 {
		return ActionEffect{}, fmt.Errorf("%w: titles cannot be empty", ErrActionValidation)
	}
	taskID, err := resolveTaskRef(st, op.TaskID)
	if err != nil {
		return ActionEffect{}, err
	}
	if _, err := getTaskTx(tx, taskID); err != nil {
		return ActionEffect{}, err
	}
	createdIDs, err := insertSubtaskTitlesTx(tx, st.store, taskID, op.Titles)
	if err != nil {
		return ActionEffect{}, err
	}
	if err := trackAddedSubtasksTx(tx, st, taskID, createdIDs); err != nil {
		return ActionEffect{}, err
	}
	return ActionEffect{
		Index:      idx,
		Op:         op.Op,
		TargetType: "task",
		TargetID:   taskID,
		Summary:    fmt.Sprintf("Add %d subtask(s)", len(createdIDs)),
		CreatedIDs: createdIDs,
	}, nil
}

func trackAddedSubtasksTx(tx *sqlite.Tx, st *batchExecState, taskID string, createdIDs []string) error {
	if idx, ok := st.createdTasks[taskID]; ok {
		return refreshCreatedTaskSubMapTx(tx, &st.undo.CreatedTasks[idx])
	}
	if idx, ok := st.spawnedTasks[taskID]; ok {
		return refreshCreatedTaskSubMapTx(tx, &st.undo.SpawnedTasks[idx])
	}
	for _, subID := range createdIDs {
		sub, err := getSubtaskTx(tx, subID)
		if err != nil {
			return err
		}
		st.createdSubtasks[subID] = len(st.undo.CreatedSubtasks)
		st.undo.CreatedSubtasks = append(st.undo.CreatedSubtasks, undoCreatedSubtask{
			SubtaskID:       subID,
			TaskID:          taskID,
			PostUpdatedAtMs: sub.UpdatedAtMs,
		})
	}
	return nil
}

func execSetSubtaskDoneTx(tx *sqlite.Tx, st *batchExecState, idx int, op ActionOp) (ActionEffect, error) {
	if strings.TrimSpace(op.SubtaskID) == "" || op.Done == nil {
		return ActionEffect{}, fmt.Errorf("%w: subtaskId and done are required", ErrActionValidation)
	}
	sub, err := getSubtaskTx(tx, op.SubtaskID)
	if err != nil {
		return ActionEffect{}, err
	}
	if sub.Done == *op.Done {
		return ActionEffect{
			Index:      idx,
			Op:         op.Op,
			TargetType: "subtask",
			TargetID:   sub.ID,
			Summary:    fmt.Sprintf("Subtask %q already done=%v", sub.Title, *op.Done),
			Noop:       true,
		}, nil
	}
	trackModifiedSubtask(st, sub)
	sub.Done = *op.Done
	sub.UpdatedAtMs = domain.NextMonotonicMs(st.store.nextTimestampMs(), sub.UpdatedAtMs)
	sub.UpdatedByDevice = st.store.deviceID
	if _, err := tx.Execute(
		`UPDATE subtasks SET done = ?, updated_at_ms = ?, updated_by_device = ? WHERE id = ? AND deleted_at_ms IS NULL`,
		boolInt(sub.Done), sub.UpdatedAtMs, sub.UpdatedByDevice, sub.ID,
	); err != nil {
		return ActionEffect{}, err
	}
	if err := enqueueOutboxTx(tx, syncproto.EntitySubtask, sub.ID, sub.UpdatedAtMs, sub.UpdatedByDevice, nil, sub); err != nil {
		return ActionEffect{}, err
	}
	if err := updateSubtaskPostVersion(tx, st, sub); err != nil {
		return ActionEffect{}, err
	}
	return ActionEffect{
		Index:      idx,
		Op:         op.Op,
		TargetType: "subtask",
		TargetID:   sub.ID,
		Summary:    fmt.Sprintf("Set subtask %q done=%v", sub.Title, sub.Done),
	}, nil
}

func trackModifiedSubtask(st *batchExecState, sub domain.Subtask) {
	if _, ok := st.createdSubtasks[sub.ID]; ok {
		return
	}
	if _, ok := st.createdTasks[sub.TaskID]; ok {
		return
	}
	if _, ok := st.spawnedTasks[sub.TaskID]; ok {
		return
	}
	if _, exists := st.modifiedSubtasks[sub.ID]; exists {
		return
	}
	st.modifiedSubtasks[sub.ID] = len(st.undo.ModifiedSubtasks)
	st.undo.ModifiedSubtasks = append(st.undo.ModifiedSubtasks, undoModifiedSubtask{
		SubtaskID:  sub.ID,
		PreSubtask: sub,
	})
}

func applyBatchTaskUpdateTx(tx *sqlite.Tx, st *batchExecState, task *domain.Task, op ActionOp) error {
	if op.ClearList {
		task.ListID = nil
	} else if op.ListID != nil {
		listID, err := resolveActiveListIDTx(tx, st, op.ListID)
		if err != nil {
			return err
		}
		task.ListID = listID
	}
	if op.Title != nil {
		title, err := domain.ValidateTaskTitle(*op.Title)
		if err != nil {
			return fmt.Errorf("%w: %v", ErrActionValidation, err)
		}
		task.Title = title
	}
	if op.Notes != nil {
		task.Notes = *op.Notes
	}
	if op.Priority != nil {
		p, err := validateOptionalPriority(op.Priority)
		if err != nil {
			return err
		}
		task.Priority = p
	}
	if err := applyBatchStatusPatch(task, st, op.Status); err != nil {
		return err
	}
	return applyBatchSchedulePatch(task, op, st.tzName)
}

func applyBatchStatusPatch(task *domain.Task, st *batchExecState, status *domain.TaskStatus) error {
	if status == nil {
		return nil
	}
	if *status != domain.StatusTodo && *status != domain.StatusWontDo {
		return fmt.Errorf("%w: unsupported status %q in update_task", ErrActionValidation, *status)
	}
	task.Status = *status
	if *status == domain.StatusWontDo && task.CompletedAtMs == nil {
		archivedAt := st.nowMs
		if archivedAt <= 0 {
			archivedAt = st.store.nextTimestampMs()
		}
		task.CompletedAtMs = &archivedAt
	} else if *status == domain.StatusTodo {
		task.CompletedAtMs = nil
	}
	return nil
}

func applyBatchSchedulePatch(task *domain.Task, op ActionOp, tzName string) error {
	if op.ClearDue {
		task.DueAtMs = nil
		task.DueAllDay = false
		task.StartAtMs = nil
		task.DurationMin = 0
	} else if op.DueDate != nil || op.DueAtMs != nil {
		ms, allDay, err := resolveDueValues(op, tzName)
		if err != nil {
			return err
		}
		if op.DueDate != nil && op.DueAllDay == nil && allDay && shiftTaskTimeBlockToDate(task, *op.DueDate, tzName) {
			// Preserved existing time block shifted to the new calendar date.
		} else {
			task.DueAtMs = ms
			task.DueAllDay = allDay
			task.DueTZ = tzName
			task.StartAtMs = nil
			task.DurationMin = 0
		}
	} else if op.DueAllDay != nil {
		task.DueAllDay = *op.DueAllDay
		if *op.DueAllDay {
			task.StartAtMs = nil
			task.DurationMin = 0
		}
	}
	if op.RecurrenceRule != nil {
		recur, err := validateOptionalRecurrence(op.RecurrenceRule)
		if err != nil {
			return err
		}
		task.RecurrenceRule = recur
	}
	return nil
}

func shiftTaskTimeBlockToDate(task *domain.Task, rawDate, fallbackTZ string) bool {
	if task.StartAtMs == nil || task.DurationMin <= 0 {
		return false
	}
	effTZ := strings.TrimSpace(task.DueTZ)
	if effTZ == "" {
		effTZ = strings.TrimSpace(fallbackTZ)
	}
	loc := domain.ResolveLocation(effTZ)
	targetDate, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(rawDate), loc)
	if err != nil {
		return false
	}
	origStart := time.UnixMilli(*task.StartAtMs).In(loc)
	shiftedStart := time.Date(
		targetDate.Year(), targetDate.Month(), targetDate.Day(),
		origStart.Hour(), origStart.Minute(), origStart.Second(), origStart.Nanosecond(), loc,
	).UnixMilli()
	dueMs := domain.TimeBlockDueAtMs(shiftedStart, task.DurationMin, effTZ)
	task.StartAtMs = &shiftedStart
	task.DueAtMs = &dueMs
	task.DueAllDay = false
	if effTZ != "" {
		task.DueTZ = effTZ
	}
	return true
}

func applyBatchTagReplacementTx(tx *sqlite.Tx, s *Store, taskID string, op ActionOp) error {
	var desired []string
	if !op.ClearTags {
		var err error
		desired, err = resolveBatchTagsTx(tx, s, op.SetTagIDs, op.SetTagNames)
		if err != nil {
			return err
		}
	}
	return setTaskTagsTx(tx, s, taskID, desired)
}

func validateOptionalPriority(p *domain.Priority) (domain.Priority, error) {
	if p == nil {
		return domain.PriorityNone, nil
	}
	if !p.Valid() {
		return domain.PriorityNone, fmt.Errorf("%w: invalid priority %d", ErrActionValidation, *p)
	}
	return *p, nil
}

func validateOptionalRecurrence(r *string) (string, error) {
	if r == nil {
		return "", nil
	}
	if _, err := domain.ParseRecurrence(*r); err != nil {
		return "", fmt.Errorf("%w: %v", ErrActionValidation, err)
	}
	return *r, nil
}

func resolveDueValues(op ActionOp, tzName string) (*int64, bool, error) {
	if op.DueDate != nil {
		ms, allDay, err := domain.ParseLocalDueInput(*op.DueDate, tzName)
		if err != nil {
			return nil, false, fmt.Errorf("%w: %v", ErrActionValidation, err)
		}
		if op.DueAllDay != nil {
			allDay = *op.DueAllDay
		}
		return &ms, allDay, nil
	}
	if op.DueAtMs != nil {
		v := *op.DueAtMs
		allDay := op.DueAllDay != nil && *op.DueAllDay
		return &v, allDay, nil
	}
	return nil, false, nil
}

func resolveActiveListIDTx(tx *sqlite.Tx, st *batchExecState, raw *string) (*string, error) {
	if raw == nil || strings.TrimSpace(*raw) == "" {
		return nil, nil
	}
	id, err := resolveTypedRef(st, strings.TrimSpace(*raw), "list")
	if err != nil {
		return nil, err
	}
	if _, err := getListTx(tx, id); err != nil {
		return nil, wrapActionValidation(err)
	}
	return &id, nil
}

func resolveTaskRef(st *batchExecState, raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", fmt.Errorf("%w: taskId is required", ErrActionValidation)
	}
	return resolveTypedRef(st, s, "task")
}

func resolveTypedRef(st *batchExecState, raw, wantKind string) (string, error) {
	if !strings.HasPrefix(raw, "@") {
		return raw, nil
	}
	name := strings.TrimPrefix(raw, "@")
	ref, ok := st.refs[name]
	if !ok {
		return "", fmt.Errorf("%w: unknown ref %q", ErrActionValidation, raw)
	}
	if ref.kind != wantKind {
		return "", fmt.Errorf("%w: ref %q is a %s, expected %s", ErrActionValidation, raw, ref.kind, wantKind)
	}
	return ref.id, nil
}

func registerRef(st *batchExecState, rawRef, kind, id string) {
	if ref := strings.TrimSpace(rawRef); ref != "" {
		st.refs[ref] = typedRef{kind: kind, id: id}
	}
}

func resolveBatchTagsTx(tx *sqlite.Tx, s *Store, tagIDs, tagNames []string) ([]string, error) {
	out := make([]string, 0, len(tagIDs)+len(tagNames))
	seen := map[string]bool{}
	for _, rawID := range tagIDs {
		id := strings.TrimSpace(rawID)
		if id == "" || seen[id] {
			continue
		}
		if _, err := getTagTx(tx, id); err != nil {
			return nil, wrapActionValidation(err)
		}
		seen[id] = true
		out = append(out, id)
	}
	for _, name := range tagNames {
		tag, err := createTagTx(tx, s, TagInput{Name: name})
		if err != nil {
			return nil, wrapActionValidation(err)
		}
		if !seen[tag.ID] {
			seen[tag.ID] = true
			out = append(out, tag.ID)
		}
	}
	slices.Sort(out)
	return out, nil
}

func insertSubtaskTitlesTx(tx *sqlite.Tx, s *Store, taskID string, titles []string) ([]string, error) {
	created := make([]string, 0, len(titles))
	for _, raw := range titles {
		title, err := domain.ValidateSubtaskTitle(raw)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrActionValidation, err)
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
			) VALUES (?, ?, ?, 0, ?, ?, ?, NULL, 0)`,
			sub.ID, sub.TaskID, sub.Title, sub.SortOrder, sub.UpdatedAtMs, sub.UpdatedByDevice,
		); err != nil {
			return nil, err
		}
		if err := enqueueOutboxTx(tx, syncproto.EntitySubtask, sub.ID, sub.UpdatedAtMs, sub.UpdatedByDevice, nil, sub); err != nil {
			return nil, err
		}
		created = append(created, sub.ID)
	}
	return created, nil
}

func trackCreatedTaskTx(tx *sqlite.Tx, st *batchExecState, taskID string, postUpdatedAtMs int64, isSpawned bool) error {
	subMap, err := queryActiveSubtaskVersionsTx(tx, taskID)
	if err != nil {
		return err
	}
	tagMap, err := queryActiveTaskTagVersionsTx(tx, taskID)
	if err != nil {
		return err
	}
	entry := undoCreatedTask{
		TaskID:              taskID,
		PostTaskUpdatedAtMs: postUpdatedAtMs,
		SubtaskVersions:     subMap,
		TagVersions:         tagMap,
	}
	if isSpawned {
		st.spawnedTasks[taskID] = len(st.undo.SpawnedTasks)
		st.undo.SpawnedTasks = append(st.undo.SpawnedTasks, entry)
		return nil
	}
	st.createdTasks[taskID] = len(st.undo.CreatedTasks)
	st.undo.CreatedTasks = append(st.undo.CreatedTasks, entry)
	return nil
}

func ensureModifiedTaskTrackedTx(tx *sqlite.Tx, st *batchExecState, task domain.Task, touchesTags bool) error {
	if _, ok := st.createdTasks[task.ID]; ok {
		return nil
	}
	if _, ok := st.spawnedTasks[task.ID]; ok {
		return nil
	}
	if idx, exists := st.modifiedTasks[task.ID]; exists {
		if touchesTags {
			st.undo.ModifiedTasks[idx].TagsTouched = true
		}
		return nil
	}
	preTags, err := queryActiveTaskTagIDsTx(tx, task.ID)
	if err != nil {
		return err
	}
	st.modifiedTasks[task.ID] = len(st.undo.ModifiedTasks)
	st.undo.ModifiedTasks = append(st.undo.ModifiedTasks, undoModifiedTask{
		TaskID:      task.ID,
		PreTask:     task,
		PreTagIDs:   preTags,
		TagsTouched: touchesTags,
	})
	return nil
}

func refreshTaskPostVersionsTx(tx *sqlite.Tx, st *batchExecState, taskID string, updatedAtMs int64) error {
	if idx, ok := st.createdTasks[taskID]; ok {
		st.undo.CreatedTasks[idx].PostTaskUpdatedAtMs = updatedAtMs
		tags, err := queryActiveTaskTagVersionsTx(tx, taskID)
		if err != nil {
			return err
		}
		st.undo.CreatedTasks[idx].TagVersions = tags
		return nil
	}
	if idx, ok := st.spawnedTasks[taskID]; ok {
		st.undo.SpawnedTasks[idx].PostTaskUpdatedAtMs = updatedAtMs
		tags, err := queryActiveTaskTagVersionsTx(tx, taskID)
		if err != nil {
			return err
		}
		st.undo.SpawnedTasks[idx].TagVersions = tags
		return nil
	}
	if idx, ok := st.modifiedTasks[taskID]; ok {
		st.undo.ModifiedTasks[idx].PostTaskUpdatedAtMs = updatedAtMs
		if st.undo.ModifiedTasks[idx].TagsTouched {
			tags, err := queryActiveTaskTagVersionsTx(tx, taskID)
			if err != nil {
				return err
			}
			st.undo.ModifiedTasks[idx].PostTagVersions = tags
		}
	}
	return nil
}

func refreshCreatedTaskSubMapTx(tx *sqlite.Tx, entry *undoCreatedTask) error {
	subs, err := queryActiveSubtaskVersionsTx(tx, entry.TaskID)
	if err != nil {
		return err
	}
	entry.SubtaskVersions = subs
	return nil
}

func updateSubtaskPostVersion(tx *sqlite.Tx, st *batchExecState, sub domain.Subtask) error {
	if idx, ok := st.createdSubtasks[sub.ID]; ok {
		st.undo.CreatedSubtasks[idx].PostUpdatedAtMs = sub.UpdatedAtMs
		return nil
	}
	if idx, ok := st.modifiedSubtasks[sub.ID]; ok {
		st.undo.ModifiedSubtasks[idx].PostUpdatedAtMs = sub.UpdatedAtMs
		return nil
	}
	if idx, ok := st.createdTasks[sub.TaskID]; ok {
		return refreshCreatedTaskSubMapTx(tx, &st.undo.CreatedTasks[idx])
	}
	if idx, ok := st.spawnedTasks[sub.TaskID]; ok {
		return refreshCreatedTaskSubMapTx(tx, &st.undo.SpawnedTasks[idx])
	}
	return nil
}

func isStorageOrContextErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, sqlite.ErrClosed) || errors.Is(err, sqlite.ErrTxDone) {
		return true
	}
	var sqlErr *sqlite.Error
	return errors.As(err, &sqlErr)
}

func wrapActionValidation(err error) error {
	if err == nil || isStorageOrContextErr(err) {
		return err
	}
	return fmt.Errorf("%w: %v", ErrActionValidation, err)
}

func isRowNotFoundErr(err error) bool {
	return err != nil && !isStorageOrContextErr(err) && strings.Contains(err.Error(), "not found")
}

func queryActiveTaskTagIDsTx(tx *sqlite.Tx, taskID string) ([]string, error) {
	rows, err := tx.Query(`
		SELECT tt.tag_id
		FROM task_tags tt
		JOIN tags g ON g.id = tt.tag_id AND g.deleted_at_ms IS NULL
		WHERE tt.task_id = ? AND tt.deleted_at_ms IS NULL
		ORDER BY tt.tag_id ASC
	`, taskID)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(rows.Values))
	for _, r := range rows.Values {
		out = append(out, asString(r[0]))
	}
	return out, nil
}

func queryActiveTaskTagVersionsTx(tx *sqlite.Tx, taskID string) (map[string]int64, error) {
	rows, err := tx.Query(`
		SELECT tt.tag_id, tt.updated_at_ms
		FROM task_tags tt
		JOIN tags g ON g.id = tt.tag_id AND g.deleted_at_ms IS NULL
		WHERE tt.task_id = ? AND tt.deleted_at_ms IS NULL
	`, taskID)
	if err != nil {
		return nil, err
	}
	out := make(map[string]int64, len(rows.Values))
	for _, r := range rows.Values {
		out[asString(r[0])] = asInt64(r[1])
	}
	return out, nil
}

func queryActiveSubtaskVersionsTx(tx *sqlite.Tx, taskID string) (map[string]int64, error) {
	rows, err := tx.Query(`SELECT id, updated_at_ms FROM subtasks WHERE task_id = ? AND deleted_at_ms IS NULL`, taskID)
	if err != nil {
		return nil, err
	}
	out := make(map[string]int64, len(rows.Values))
	for _, r := range rows.Values {
		out[asString(r[0])] = asInt64(r[1])
	}
	return out, nil
}
