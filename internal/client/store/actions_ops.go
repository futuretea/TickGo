package store

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
	"github.com/futuretea/tickgo/internal/domain"
	"github.com/futuretea/tickgo/internal/syncproto"
)

func executeActionOpTx(tx *sqlite.Tx, st *batchExecState, idx int, op ActionOp) (ActionEffect, error) {
	switch op.Op {
	case OpCreateList:
		return execCreateListTx(tx, st, idx, op)
	case OpCreateTask:
		return execCreateTaskTx(tx, st, idx, op)
	case OpQuickAdd:
		return execQuickAddTx(tx, st, idx, op)
	case OpUpdateTask:
		return execUpdateTaskTx(tx, st, idx, op)
	case OpCompleteTask:
		return execCompleteTaskTx(tx, st, idx, op)
	case OpAddSubtasks:
		return execAddSubtasksTx(tx, st, idx, op)
	case OpSetSubtaskDone:
		return execSetSubtaskDoneTx(tx, st, idx, op)
	default:
		return ActionEffect{}, fmt.Errorf("%w: %q", ErrUnsupportedActionOp, op.Op)
	}
}

func execCreateListTx(tx *sqlite.Tx, st *batchExecState, idx int, op ActionOp) (ActionEffect, error) {
	name, err := domain.ValidateListName(op.Name)
	if err != nil {
		return ActionEffect{}, fmt.Errorf("%w: %v", ErrActionValidation, err)
	}
	now := st.store.nextTimestampMs()
	color := op.Color
	if color == "" {
		color = "#6366f1"
	}
	list := domain.List{
		ID:        domain.NewIDAt(time.UnixMilli(now)),
		Name:      name,
		Color:     color,
		Icon:      op.Icon,
		SortOrder: now,
		SyncEnvelope: domain.SyncEnvelope{
			UpdatedAtMs:     now,
			UpdatedByDevice: st.store.deviceID,
		},
	}
	if _, err := tx.Execute(
		`INSERT INTO lists (
			id, name, color, icon, sort_order, archived,
			updated_at_ms, updated_by_device, deleted_at_ms, server_seq
		) VALUES (?, ?, ?, ?, ?, 0, ?, ?, NULL, 0)`,
		list.ID, list.Name, list.Color, list.Icon, list.SortOrder, list.UpdatedAtMs, list.UpdatedByDevice,
	); err != nil {
		return ActionEffect{}, err
	}
	if err := enqueueOutboxTx(tx, syncproto.EntityList, list.ID, list.UpdatedAtMs, list.UpdatedByDevice, nil, list); err != nil {
		return ActionEffect{}, err
	}
	st.createdLists[list.ID] = len(st.undo.CreatedLists)
	st.undo.CreatedLists = append(st.undo.CreatedLists, undoCreatedList{ListID: list.ID, PostUpdatedAtMs: list.UpdatedAtMs})
	registerRef(st, op.Ref, "list", list.ID)
	return ActionEffect{
		Index:      idx,
		Op:         op.Op,
		TargetType: "list",
		TargetID:   list.ID,
		Ref:        strings.TrimSpace(op.Ref),
		Summary:    fmt.Sprintf("Create list %q", list.Name),
	}, nil
}

func execCreateTaskTx(tx *sqlite.Tx, st *batchExecState, idx int, op ActionOp) (ActionEffect, error) {
	task, tagIDs, err := buildNewTaskFromOpTx(tx, st, op)
	if err != nil {
		return ActionEffect{}, err
	}
	if err := insertTaskTx(tx, task); err != nil {
		return ActionEffect{}, err
	}
	if len(tagIDs) > 0 {
		if err := setTaskTagsTx(tx, st.store, task.ID, tagIDs); err != nil {
			return ActionEffect{}, err
		}
	}
	createdSubIDs, err := insertSubtaskTitlesTx(tx, st.store, task.ID, op.Subtasks)
	if err != nil {
		return ActionEffect{}, err
	}
	if err := trackCreatedTaskTx(tx, st, task.ID, task.UpdatedAtMs, false); err != nil {
		return ActionEffect{}, err
	}
	registerRef(st, op.Ref, "task", task.ID)
	return ActionEffect{
		Index:      idx,
		Op:         op.Op,
		TargetType: "task",
		TargetID:   task.ID,
		Ref:        strings.TrimSpace(op.Ref),
		Summary:    fmt.Sprintf("Create task %q", task.Title),
		CreatedIDs: createdSubIDs,
	}, nil
}

func buildNewTaskFromOpTx(tx *sqlite.Tx, st *batchExecState, op ActionOp) (domain.Task, []string, error) {
	if op.Title == nil {
		return domain.Task{}, nil, fmt.Errorf("%w: title is required", ErrActionValidation)
	}
	title, err := domain.ValidateTaskTitle(*op.Title)
	if err != nil {
		return domain.Task{}, nil, fmt.Errorf("%w: %v", ErrActionValidation, err)
	}
	listID, err := resolveActiveListIDTx(tx, st, op.ListID)
	if err != nil {
		return domain.Task{}, nil, err
	}
	priority, err := validateOptionalPriority(op.Priority)
	if err != nil {
		return domain.Task{}, nil, err
	}
	recur, err := validateOptionalRecurrence(op.RecurrenceRule)
	if err != nil {
		return domain.Task{}, nil, err
	}
	sched, err := resolveCreateSchedule(op, st.tzName)
	if err != nil {
		return domain.Task{}, nil, err
	}
	status, completedAtMs, err := resolveCreateStatusAndCompletion(op, st.tzName, st.nowMs)
	if err != nil {
		return domain.Task{}, nil, err
	}
	tagIDs, err := resolveBatchTagsTx(tx, st.store, op.TagIDs, op.TagNames)
	if err != nil {
		return domain.Task{}, nil, err
	}
	notes := ""
	if op.Notes != nil {
		notes = *op.Notes
	}
	now := st.store.nextTimestampMs()
	return domain.Task{
		ID:             domain.NewIDAt(time.UnixMilli(now)),
		ListID:         listID,
		Title:          title,
		Notes:          notes,
		Status:         status,
		Priority:       priority,
		DueAtMs:        sched.dueAtMs,
		DueAllDay:      sched.dueAllDay,
		DueTZ:          st.tzName,
		StartAtMs:      sched.startAtMs,
		DurationMin:    sched.durationMin,
		RemindAtMs:     sched.remindAtMs,
		RecurrenceRule: recur,
		CompletedAtMs:  completedAtMs,
		SortOrder:      now,
		CreatedAtMs:    now,
		SyncEnvelope: domain.SyncEnvelope{
			UpdatedAtMs:     now,
			UpdatedByDevice: st.store.deviceID,
		},
	}, tagIDs, nil
}

func execQuickAddTx(tx *sqlite.Tx, st *batchExecState, idx int, op ActionOp) (ActionEffect, error) {
	listID, err := resolveActiveListIDTx(tx, st, op.ListID)
	if err != nil {
		return ActionEffect{}, err
	}
	task, _, err := quickAddTaskTx(tx, st.store, QuickAddInput{
		RawText:       op.RawText,
		NowMs:         st.nowMs,
		Timezone:      st.tzName,
		DefaultListID: listID,
	})
	if err != nil {
		return ActionEffect{}, wrapActionValidation(err)
	}
	if err := trackCreatedTaskTx(tx, st, task.ID, task.UpdatedAtMs, false); err != nil {
		return ActionEffect{}, err
	}
	registerRef(st, op.Ref, "task", task.ID)
	return ActionEffect{
		Index:      idx,
		Op:         op.Op,
		TargetType: "task",
		TargetID:   task.ID,
		Ref:        strings.TrimSpace(op.Ref),
		Summary:    fmt.Sprintf("Quick-add task %q", task.Title),
	}, nil
}

func execUpdateTaskTx(tx *sqlite.Tx, st *batchExecState, idx int, op ActionOp) (ActionEffect, error) {
	taskID, err := resolveTaskRef(st, op.TaskID)
	if err != nil {
		return ActionEffect{}, err
	}
	task, err := getTaskTx(tx, taskID)
	if err != nil {
		return ActionEffect{}, err
	}
	touchesTags := op.ClearTags || len(op.SetTagIDs) > 0 || len(op.SetTagNames) > 0
	if err := ensureModifiedTaskTrackedTx(tx, st, task, touchesTags); err != nil {
		return ActionEffect{}, err
	}
	if err := applyBatchTaskUpdateTx(tx, st, &task, op); err != nil {
		return ActionEffect{}, err
	}
	task.UpdatedAtMs = domain.NextMonotonicMs(st.store.nextTimestampMs(), task.UpdatedAtMs)
	task.UpdatedByDevice = st.store.deviceID
	if err := updateTaskTx(tx, task); err != nil {
		return ActionEffect{}, err
	}
	if touchesTags {
		if err := applyBatchTagReplacementTx(tx, st.store, task.ID, op); err != nil {
			return ActionEffect{}, err
		}
	}
	if err := refreshTaskPostVersionsTx(tx, st, task.ID, task.UpdatedAtMs); err != nil {
		return ActionEffect{}, err
	}
	return ActionEffect{
		Index:      idx,
		Op:         op.Op,
		TargetType: "task",
		TargetID:   task.ID,
		Summary:    fmt.Sprintf("Update task %q", task.Title),
	}, nil
}

func execCompleteTaskTx(tx *sqlite.Tx, st *batchExecState, idx int, op ActionOp) (ActionEffect, error) {
	taskID, err := resolveTaskRef(st, op.TaskID)
	if err != nil {
		return ActionEffect{}, err
	}
	task, err := getTaskTx(tx, taskID)
	if err != nil {
		return ActionEffect{}, err
	}
	wantDone := op.Done == nil || *op.Done
	if isAlreadyInCompletionState(task.Status, wantDone) {
		return ActionEffect{
			Index:      idx,
			Op:         op.Op,
			TargetType: "task",
			TargetID:   task.ID,
			Summary:    fmt.Sprintf("Task %q already in target state", task.Title),
			Noop:       true,
		}, nil
	}
	if err := ensureModifiedTaskTrackedTx(tx, st, task, false); err != nil {
		return ActionEffect{}, err
	}
	applyCompletionState(&task, st, wantDone)
	if err := updateTaskTx(tx, task); err != nil {
		return ActionEffect{}, err
	}
	if err := refreshTaskPostVersionsTx(tx, st, task.ID, task.UpdatedAtMs); err != nil {
		return ActionEffect{}, err
	}
	spawnedID, err := maybeSpawnRecurringTx(tx, st, task, wantDone)
	if err != nil {
		return ActionEffect{}, err
	}
	return ActionEffect{
		Index:      idx,
		Op:         op.Op,
		TargetType: "task",
		TargetID:   task.ID,
		Summary:    fmt.Sprintf("Set task %q done=%v", task.Title, wantDone),
		SpawnedID:  spawnedID,
	}, nil
}

func isAlreadyInCompletionState(status domain.TaskStatus, wantDone bool) bool {
	return (wantDone && status == domain.StatusDone) || (!wantDone && status == domain.StatusTodo)
}

func applyCompletionState(task *domain.Task, st *batchExecState, wantDone bool) {
	now := domain.NextMonotonicMs(st.store.nextTimestampMs(), task.UpdatedAtMs)
	if wantDone {
		task.Status = domain.StatusDone
		comp := st.nowMs
		if comp <= 0 {
			comp = now
		}
		task.CompletedAtMs = &comp
	} else {
		task.Status = domain.StatusTodo
		task.CompletedAtMs = nil
	}
	task.UpdatedAtMs = now
	task.UpdatedByDevice = st.store.deviceID
}

func maybeSpawnRecurringTx(tx *sqlite.Tx, st *batchExecState, task domain.Task, wantDone bool) (string, error) {
	if !wantDone || task.RecurrenceRule == "" {
		return "", nil
	}
	spawned, err := st.store.spawnNextOccurrenceTx(tx, task, st.tzName)
	if err != nil || spawned == nil {
		return "", err
	}
	if err := trackCreatedTaskTx(tx, st, spawned.ID, spawned.UpdatedAtMs, true); err != nil {
		return "", err
	}
	return spawned.ID, nil
}
