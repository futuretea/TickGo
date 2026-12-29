package store

import (
	"context"
	"fmt"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
	"github.com/futuretea/tickgo/internal/domain"
	"github.com/futuretea/tickgo/internal/syncproto"
)

// TaskCreateInput carries parameters for creating a new task locally.
type TaskCreateInput struct {
	ListID         *string         `json:"listId,omitempty"`
	Title          string          `json:"title"`
	Notes          string          `json:"notes,omitempty"`
	Priority       domain.Priority `json:"priority"`
	DueAtMs        *int64          `json:"dueAtMs,omitempty"`
	DueAllDay      bool            `json:"dueAllDay"`
	DueTZ          string          `json:"dueTz,omitempty"`
	StartAtMs      *int64          `json:"startAtMs,omitempty"`
	DurationMin    int             `json:"durationMin,omitempty"`
	RemindAtMs     *int64          `json:"remindAtMs,omitempty"`
	RecurrenceRule string          `json:"recurrenceRule,omitempty"`
	TagIDs         []string        `json:"tagIds,omitempty"`
}

// TaskUpdateInput applies partial updates to an existing task.
type TaskUpdateInput struct {
	ListID         *string            `json:"listId,omitempty"`
	ClearList      bool               `json:"clearList,omitempty"`
	Title          *string            `json:"title,omitempty"`
	Notes          *string            `json:"notes,omitempty"`
	Status         *domain.TaskStatus `json:"status,omitempty"`
	Priority       *domain.Priority   `json:"priority,omitempty"`
	DueAtMs        *int64             `json:"dueAtMs,omitempty"`
	ClearDue       bool               `json:"clearDue,omitempty"`
	DueAllDay      *bool              `json:"dueAllDay,omitempty"`
	DueTZ          *string            `json:"dueTz,omitempty"`
	StartAtMs      *int64             `json:"startAtMs,omitempty"`
	DurationMin    *int               `json:"durationMin,omitempty"`
	ClearTimeBlock bool               `json:"clearTimeBlock,omitempty"`
	RemindAtMs     *int64             `json:"remindAtMs,omitempty"`
	ClearRemind    bool               `json:"clearRemind,omitempty"`
	RecurrenceRule *string            `json:"recurrenceRule,omitempty"`
	SortOrder      *int64             `json:"sortOrder,omitempty"`
}

// ToggleCompleteResult reports the toggled task and an optionally spawned next occurrence.
type ToggleCompleteResult struct {
	Task        domain.Task  `json:"task"`
	SpawnedTask *domain.Task `json:"spawnedTask,omitempty"`
}

// CreateTaskWithInput inserts a task, optional tag associations, FTS index row, and outbox entries.
func (s *Store) CreateTaskWithInput(ctx context.Context, in TaskCreateInput) (domain.Task, error) {
	title, err := domain.ValidateTaskTitle(in.Title)
	if err != nil {
		return domain.Task{}, err
	}
	if !in.Priority.Valid() {
		return domain.Task{}, fmt.Errorf("invalid priority %d", in.Priority)
	}
	if _, err := domain.ParseRecurrence(in.RecurrenceRule); err != nil {
		return domain.Task{}, err
	}
	durationMin := in.DurationMin
	if in.StartAtMs != nil && durationMin == 0 {
		durationMin = domain.DefaultTimeBlockMinutes
	}
	if err := domain.ValidateTimeBlock(in.StartAtMs, durationMin); err != nil {
		return domain.Task{}, err
	}
	dueAtMs, dueAllDay := in.DueAtMs, in.DueAllDay
	if in.StartAtMs != nil {
		if dueAtMs == nil {
			endMs := domain.TimeBlockDueAtMs(*in.StartAtMs, durationMin, in.DueTZ)
			dueAtMs = &endMs
		}
		dueAllDay = false
	}

	now := s.nextTimestampMs()
	task := domain.Task{
		ID:             domain.NewIDAt(time.UnixMilli(now)),
		ListID:         normalizeOptionalStringPtr(in.ListID),
		Title:          title,
		Notes:          in.Notes,
		Status:         domain.StatusTodo,
		Priority:       in.Priority,
		DueAtMs:        dueAtMs,
		DueAllDay:      dueAllDay,
		DueTZ:          in.DueTZ,
		StartAtMs:      cloneInt64Ptr(in.StartAtMs),
		DurationMin:    durationMin,
		RemindAtMs:     in.RemindAtMs,
		RecurrenceRule: in.RecurrenceRule,
		SortOrder:      now,
		CreatedAtMs:    now,
		SyncEnvelope: domain.SyncEnvelope{
			UpdatedAtMs:     now,
			UpdatedByDevice: s.deviceID,
		},
	}

	err = s.db.TransactionFunc(ctx, func(tx *sqlite.Tx) error {
		if err := insertTaskTx(tx, task); err != nil {
			return err
		}
		if len(in.TagIDs) > 0 {
			if err := setTaskTagsTx(tx, s, task.ID, in.TagIDs); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return domain.Task{}, fmt.Errorf("create task: %w", err)
	}
	return task, nil
}

// UpdateTask applies partial edits to an existing active task, updates FTS, and enqueues outbox.
func (s *Store) UpdateTask(ctx context.Context, id string, in TaskUpdateInput) (domain.Task, error) {
	var updated domain.Task
	err := s.db.TransactionFunc(ctx, func(tx *sqlite.Tx) error {
		task, err := getTaskTx(tx, id)
		if err != nil {
			return err
		}
		if err := applyTaskPatch(&task, in); err != nil {
			return err
		}
		now := domain.NextMonotonicMs(s.nextTimestampMs(), task.UpdatedAtMs)
		task.UpdatedAtMs = now
		task.UpdatedByDevice = s.deviceID

		if err := updateTaskTx(tx, task); err != nil {
			return err
		}
		updated = task
		return nil
	})
	if err != nil {
		return domain.Task{}, fmt.Errorf("update task: %w", err)
	}
	return updated, nil
}

// ToggleTaskComplete flips a task between todo and done. Completing a recurring task atomically
// spawns its next occurrence (carrying over tags and unchecked subtasks) in the same transaction.
func (s *Store) ToggleTaskComplete(ctx context.Context, id, fallbackTZ string) (ToggleCompleteResult, error) {
	var res ToggleCompleteResult
	err := s.db.TransactionFunc(ctx, func(tx *sqlite.Tx) error {
		task, err := getTaskTx(tx, id)
		if err != nil {
			return err
		}
		now := domain.NextMonotonicMs(s.nextTimestampMs(), task.UpdatedAtMs)
		wasDone := task.Status == domain.StatusDone

		if wasDone {
			task.Status = domain.StatusTodo
			task.CompletedAtMs = nil
		} else {
			task.Status = domain.StatusDone
			completed := now
			task.CompletedAtMs = &completed
		}
		task.UpdatedAtMs = now
		task.UpdatedByDevice = s.deviceID

		if err := updateTaskTx(tx, task); err != nil {
			return err
		}
		res.Task = task

		if !wasDone && task.RecurrenceRule != "" {
			spawned, err := s.spawnNextOccurrenceTx(tx, task, fallbackTZ)
			if err != nil {
				return err
			}
			res.SpawnedTask = spawned
		}
		return nil
	})
	if err != nil {
		return ToggleCompleteResult{}, fmt.Errorf("toggle task complete: %w", err)
	}
	return res, nil
}

// DeleteTask soft-deletes a task along with its active subtasks and tag links,
// removes it from FTS, and records tombstones in sync_outbox in one transaction.
func (s *Store) DeleteTask(ctx context.Context, id string) error {
	return s.db.TransactionFunc(ctx, func(tx *sqlite.Tx) error {
		task, err := getTaskTx(tx, id)
		if err != nil {
			return err
		}
		_, err = softDeleteTaskCascadeTx(tx, s, task)
		return err
	})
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

func (s *Store) spawnNextOccurrenceTx(tx *sqlite.Tx, completed domain.Task, fallbackTZ string) (*domain.Task, error) {
	rule, err := domain.ParseRecurrence(completed.RecurrenceRule)
	if err != nil || rule == nil {
		return nil, err
	}
	baseDue := completed.UpdatedAtMs
	if completed.DueAtMs != nil {
		baseDue = *completed.DueAtMs
	}
	tz := completed.DueTZ
	if tz == "" {
		tz = fallbackTZ
	}
	nextDue, ok := domain.NextOccurrence(baseDue, tz, *rule)
	if !ok {
		return nil, nil
	}

	var nextStart *int64
	nextDuration := 0
	if completed.StartAtMs != nil && completed.DurationMin > 0 {
		if ns, okStart := domain.NextOccurrence(*completed.StartAtMs, tz, *rule); okStart {
			nextStart = &ns
			nextDuration = completed.DurationMin
			nextDue = domain.TimeBlockDueAtMs(ns, nextDuration, tz)
		}
	}

	var nextRemind *int64
	if completed.RemindAtMs != nil {
		r := nextDue + (*completed.RemindAtMs - baseDue)
		nextRemind = &r
	}

	now := s.nextTimestampMs()
	nextTask := domain.Task{
		ID:             domain.NewIDAt(time.UnixMilli(now)),
		ListID:         completed.ListID,
		Title:          completed.Title,
		Notes:          completed.Notes,
		Status:         domain.StatusTodo,
		Priority:       completed.Priority,
		DueAtMs:        &nextDue,
		DueAllDay:      completed.DueAllDay,
		DueTZ:          tz,
		StartAtMs:      nextStart,
		DurationMin:    nextDuration,
		RemindAtMs:     nextRemind,
		RecurrenceRule: completed.RecurrenceRule,
		SortOrder:      completed.SortOrder,
		CreatedAtMs:    now,
		SyncEnvelope: domain.SyncEnvelope{
			UpdatedAtMs:     now,
			UpdatedByDevice: s.deviceID,
		},
	}
	if err := insertTaskTx(tx, nextTask); err != nil {
		return nil, err
	}
	if err := s.cloneTaskTagsTx(tx, completed.ID, nextTask.ID); err != nil {
		return nil, err
	}
	if err := s.cloneTaskSubtasksTx(tx, completed.ID, nextTask.ID); err != nil {
		return nil, err
	}
	return &nextTask, nil
}

func (s *Store) cloneTaskTagsTx(tx *sqlite.Tx, srcTaskID, dstTaskID string) error {
	tagRows, err := tx.Query(
		`SELECT tag_id FROM task_tags WHERE task_id = ? AND deleted_at_ms IS NULL`,
		srcTaskID,
	)
	if err != nil || len(tagRows.Values) == 0 {
		return err
	}
	tagIDs := make([]string, 0, len(tagRows.Values))
	for _, r := range tagRows.Values {
		tagIDs = append(tagIDs, asString(r[0]))
	}
	return setTaskTagsTx(tx, s, dstTaskID, tagIDs)
}

func (s *Store) cloneTaskSubtasksTx(tx *sqlite.Tx, srcTaskID, dstTaskID string) error {
	subRows, err := tx.Query(
		`SELECT title, sort_order FROM subtasks WHERE task_id = ? AND deleted_at_ms IS NULL ORDER BY sort_order ASC`,
		srcTaskID,
	)
	if err != nil {
		return err
	}
	for _, r := range subRows.Values {
		subNow := s.nextTimestampMs()
		sub := domain.Subtask{
			ID:        domain.NewIDAt(time.UnixMilli(subNow)),
			TaskID:    dstTaskID,
			Title:     asString(r[0]),
			Done:      false,
			SortOrder: asInt64(r[1]),
			SyncEnvelope: domain.SyncEnvelope{
				UpdatedAtMs:     subNow,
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
			return err
		}
		if err := enqueueOutboxTx(tx, syncproto.EntitySubtask, sub.ID, sub.UpdatedAtMs, sub.UpdatedByDevice, nil, sub); err != nil {
			return err
		}
	}
	return nil
}

func applyTaskPatch(task *domain.Task, in TaskUpdateInput) error {
	if in.ClearList {
		task.ListID = nil
	} else if in.ListID != nil {
		task.ListID = normalizeOptionalStringPtr(in.ListID)
	}
	if in.Title != nil {
		title, err := domain.ValidateTaskTitle(*in.Title)
		if err != nil {
			return err
		}
		task.Title = title
	}
	if in.Notes != nil {
		task.Notes = *in.Notes
	}
	if err := applyTaskStatusPatch(task, in.Status); err != nil {
		return err
	}
	if in.Priority != nil {
		if !in.Priority.Valid() {
			return fmt.Errorf("invalid priority %d", *in.Priority)
		}
		task.Priority = *in.Priority
	}
	if err := applyTaskSchedulePatch(task, in); err != nil {
		return err
	}
	if in.SortOrder != nil {
		task.SortOrder = *in.SortOrder
	}
	return nil
}

func applyTaskStatusPatch(task *domain.Task, status *domain.TaskStatus) error {
	if status == nil {
		return nil
	}
	if !status.Valid() {
		return fmt.Errorf("invalid status %q", *status)
	}
	task.Status = *status
	if (*status == domain.StatusDone || *status == domain.StatusWontDo) && task.CompletedAtMs == nil {
		now := time.Now().UnixMilli()
		task.CompletedAtMs = &now
	} else if *status == domain.StatusTodo {
		task.CompletedAtMs = nil
	}
	return nil
}

func applyTaskSchedulePatch(task *domain.Task, in TaskUpdateInput) error {
	if in.ClearDue {
		task.DueAtMs = nil
		task.DueAllDay = false
		task.StartAtMs = nil
		task.DurationMin = 0
	} else if in.DueAtMs != nil {
		v := *in.DueAtMs
		task.DueAtMs = &v
		if in.StartAtMs == nil && in.DurationMin == nil {
			task.StartAtMs = nil
			task.DurationMin = 0
		}
	}
	if in.DueAllDay != nil {
		task.DueAllDay = *in.DueAllDay
		if *in.DueAllDay && in.StartAtMs == nil {
			task.StartAtMs = nil
			task.DurationMin = 0
		}
	}
	if in.DueTZ != nil {
		task.DueTZ = *in.DueTZ
	}
	if err := applyTaskTimeBlockPatch(task, in); err != nil {
		return err
	}
	if in.ClearRemind {
		task.RemindAtMs = nil
	} else if in.RemindAtMs != nil {
		v := *in.RemindAtMs
		task.RemindAtMs = &v
	}
	if in.RecurrenceRule != nil {
		if _, err := domain.ParseRecurrence(*in.RecurrenceRule); err != nil {
			return err
		}
		task.RecurrenceRule = *in.RecurrenceRule
	}
	return nil
}

func applyTaskTimeBlockPatch(task *domain.Task, in TaskUpdateInput) error {
	if in.ClearDue || in.ClearTimeBlock {
		task.StartAtMs = nil
		task.DurationMin = 0
		return nil
	}
	if in.StartAtMs == nil && in.DurationMin == nil {
		return nil
	}
	if in.StartAtMs != nil {
		v := *in.StartAtMs
		task.StartAtMs = &v
		if task.DurationMin == 0 && in.DurationMin == nil {
			task.DurationMin = domain.DefaultTimeBlockMinutes
		}
	}
	if in.DurationMin != nil {
		task.DurationMin = *in.DurationMin
	}
	if err := domain.ValidateTimeBlock(task.StartAtMs, task.DurationMin); err != nil {
		return err
	}
	if task.StartAtMs != nil {
		task.DueAllDay = false
		if in.DueAtMs == nil {
			endMs := domain.TimeBlockDueAtMs(*task.StartAtMs, task.DurationMin, task.DueTZ)
			task.DueAtMs = &endMs
		}
	}
	return nil
}

func insertTaskTx(tx *sqlite.Tx, task domain.Task) error {
	if _, err := tx.Execute(
		`INSERT INTO tasks (
			id, list_id, title, notes, status, priority,
			due_at_ms, due_all_day, due_tz, start_at_ms, duration_min,
			remind_at_ms, recurrence_rule,
			completed_at_ms, sort_order, created_at_ms,
			updated_at_ms, updated_by_device, deleted_at_ms, server_seq
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		task.ID, nullableStringArg(task.ListID), task.Title, task.Notes, string(task.Status), int64(task.Priority),
		nullableInt64Arg(task.DueAtMs), boolInt(task.DueAllDay), task.DueTZ, nullableInt64Arg(task.StartAtMs), int64(task.DurationMin),
		nullableInt64Arg(task.RemindAtMs), task.RecurrenceRule,
		nullableInt64Arg(task.CompletedAtMs), task.SortOrder, task.CreatedAtMs,
		task.UpdatedAtMs, task.UpdatedByDevice, nullableInt64Arg(task.DeletedAtMs), task.ServerSeq,
	); err != nil {
		return err
	}
	if _, err := tx.Execute(
		"INSERT INTO tasks_fts (task_id, title, notes) VALUES (?, ?, ?)",
		task.ID, task.Title, task.Notes,
	); err != nil {
		return err
	}
	return enqueueOutboxTx(tx, syncproto.EntityTask, task.ID, task.UpdatedAtMs, task.UpdatedByDevice, task.DeletedAtMs, task)
}

func updateTaskTx(tx *sqlite.Tx, task domain.Task) error {
	if _, err := tx.Execute(
		`UPDATE tasks SET
			list_id = ?, title = ?, notes = ?, status = ?, priority = ?,
			due_at_ms = ?, due_all_day = ?, due_tz = ?, start_at_ms = ?, duration_min = ?,
			remind_at_ms = ?, recurrence_rule = ?,
			completed_at_ms = ?, sort_order = ?, updated_at_ms = ?, updated_by_device = ?
		WHERE id = ? AND deleted_at_ms IS NULL`,
		nullableStringArg(task.ListID), task.Title, task.Notes, string(task.Status), int64(task.Priority),
		nullableInt64Arg(task.DueAtMs), boolInt(task.DueAllDay), task.DueTZ, nullableInt64Arg(task.StartAtMs), int64(task.DurationMin),
		nullableInt64Arg(task.RemindAtMs), task.RecurrenceRule,
		nullableInt64Arg(task.CompletedAtMs), task.SortOrder, task.UpdatedAtMs, task.UpdatedByDevice, task.ID,
	); err != nil {
		return err
	}
	if _, err := tx.Execute("DELETE FROM tasks_fts WHERE task_id = ?", task.ID); err != nil {
		return err
	}
	if _, err := tx.Execute(
		"INSERT INTO tasks_fts (task_id, title, notes) VALUES (?, ?, ?)",
		task.ID, task.Title, task.Notes,
	); err != nil {
		return err
	}
	return enqueueOutboxTx(tx, syncproto.EntityTask, task.ID, task.UpdatedAtMs, task.UpdatedByDevice, nil, task)
}

func getTaskTx(tx *sqlite.Tx, id string) (domain.Task, error) {
	return getTaskWithColsTx(tx, id, true)
}

func getTaskWithColsTx(tx *sqlite.Tx, id string, hasTimeBlock bool) (domain.Task, error) {
	rows, err := tx.Query(
		`SELECT `+taskSelectColsFor("", hasTimeBlock)+`
		FROM tasks WHERE id = ? AND deleted_at_ms IS NULL`,
		id,
	)
	if err != nil {
		return domain.Task{}, err
	}
	if len(rows.Values) == 0 {
		return domain.Task{}, fmt.Errorf("task %q not found", id)
	}
	return scanTask(rows.Values[0]), nil
}

func cloneInt64Ptr(p *int64) *int64 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func normalizeOptionalStringPtr(p *string) *string {
	if p == nil || *p == "" {
		return nil
	}
	v := *p
	return &v
}

func nullableStringArg(p *string) any {
	if p == nil || *p == "" {
		return nil
	}
	return *p
}

func nullableInt64Arg(p *int64) any {
	if p == nil {
		return nil
	}
	return *p
}
