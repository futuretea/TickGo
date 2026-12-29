package store

import (
	"errors"
	"fmt"
	"strings"

	"github.com/futuretea/tickgo/internal/domain"
)

const (
	// MaxBatchOps bounds the maximum number of operations allowed in one atomic AI/CLI batch.
	MaxBatchOps = 100
	// MaxActionBatchHistory is the rolling retention cap for local ai_action_batches rows.
	MaxActionBatchHistory = 50
)

var (
	// ErrUnsupportedActionOp is returned when an ActionOp kind is unknown or forbidden (such as delete ops).
	ErrUnsupportedActionOp = errors.New("unsupported or forbidden action op")
	// ErrActionValidation is returned when batch or operation input violates schema/domain rules.
	ErrActionValidation = errors.New("action batch validation error")
	// ErrNoUndoableBatch is returned when no active (non-undone) batch is available to undo.
	ErrNoUndoableBatch = errors.New("no undoable action batch found")
	// ErrBatchAlreadyUndone is returned when attempting to undo a batch that was already undone.
	ErrBatchAlreadyUndone = errors.New("action batch has already been undone")
	// ErrBatchNotFound is returned when the requested batch ID does not exist.
	ErrBatchNotFound = errors.New("action batch not found")
)

// ActionOpKind enumerates the closed allowlist of non-destructive batch operations.
// Permanent deletion operations are intentionally unrepresentable.
type ActionOpKind string

const (
	OpCreateList     ActionOpKind = "create_list"
	OpCreateTask     ActionOpKind = "create_task"
	OpQuickAdd       ActionOpKind = "quick_add"
	OpUpdateTask     ActionOpKind = "update_task"
	OpCompleteTask   ActionOpKind = "complete_task"
	OpAddSubtasks    ActionOpKind = "add_subtasks"
	OpSetSubtaskDone ActionOpKind = "set_subtask_done"
)

// ActionBatchInput defines a multi-step atomic mutation batch for preview or apply.
type ActionBatchInput struct {
	Source   string     `json:"source,omitempty"`
	Summary  string     `json:"summary"`
	Timezone string     `json:"timezone,omitempty"`
	NowMs    int64      `json:"nowMs,omitempty"`
	Ops      []ActionOp `json:"ops"`
}

// ActionOp is a single validated non-destructive operation inside an ActionBatchInput.
type ActionOp struct {
	Op  ActionOpKind `json:"op"`
	Ref string       `json:"ref,omitempty"`

	// create_list fields
	Name  string `json:"name,omitempty"`
	Color string `json:"color,omitempty"`
	Icon  string `json:"icon,omitempty"`

	// quick_add fields
	RawText string `json:"rawText,omitempty"`

	// create_task / update_task / complete_task / add_subtasks fields
	TaskID         string             `json:"taskId,omitempty"`
	ListID         *string            `json:"listId,omitempty"`
	ClearList      bool               `json:"clearList,omitempty"`
	Title          *string            `json:"title,omitempty"`
	Notes          *string            `json:"notes,omitempty"`
	AppendNotes    *string            `json:"appendNotes,omitempty"`
	Status         *domain.TaskStatus `json:"status,omitempty"`
	Priority       *domain.Priority   `json:"priority,omitempty"`
	DueDate        *string            `json:"dueDate,omitempty"`
	DueAtMs        *int64             `json:"dueAtMs,omitempty"`
	DueAllDay      *bool              `json:"dueAllDay,omitempty"`
	ClearDue       bool               `json:"clearDue,omitempty"`
	StartDate      *string            `json:"startDate,omitempty"`
	StartAtMs      *int64             `json:"startAtMs,omitempty"`
	DurationMin    *int               `json:"durationMin,omitempty"`
	ClearTimeBlock bool               `json:"clearTimeBlock,omitempty"`
	RemindDate     *string            `json:"remindDate,omitempty"`
	RemindAtMs     *int64             `json:"remindAtMs,omitempty"`
	ClearRemind    bool               `json:"clearRemind,omitempty"`
	CompletedDate  *string            `json:"completedDate,omitempty"`
	CompletedAtMs  *int64             `json:"completedAtMs,omitempty"`
	RecurrenceRule *string            `json:"recurrenceRule,omitempty"`

	// tag assignment fields: create_task uses TagIDs/TagNames; update_task uses SetTagIDs/SetTagNames/ClearTags
	TagIDs      []string `json:"tagIds,omitempty"`
	TagNames    []string `json:"tagNames,omitempty"`
	SetTagIDs   []string `json:"setTagIds,omitempty"`
	SetTagNames []string `json:"setTagNames,omitempty"`
	ClearTags   bool     `json:"clearTags,omitempty"`

	// subtask & completion fields
	Subtasks  []string `json:"subtasks,omitempty"`
	Titles    []string `json:"titles,omitempty"`
	SubtaskID string   `json:"subtaskId,omitempty"`
	Done      *bool    `json:"done,omitempty"`
}

// ActionEffect describes the observable outcome of one operation in preview or apply output.
type ActionEffect struct {
	Index      int          `json:"index"`
	Op         ActionOpKind `json:"op"`
	TargetType string       `json:"targetType"`
	TargetID   string       `json:"targetId"`
	Ref        string       `json:"ref,omitempty"`
	Summary    string       `json:"summary"`
	Noop       bool         `json:"noop,omitempty"`
	SpawnedID  string       `json:"spawnedId,omitempty"`
	CreatedIDs []string     `json:"createdIds,omitempty"`
}

// BatchResult reports the outcome of PreviewActionBatch or ApplyActionBatch.
type BatchResult struct {
	BatchID string         `json:"batchId,omitempty"`
	DryRun  bool           `json:"dryRun"`
	Summary string         `json:"summary"`
	OpCount int            `json:"opCount"`
	Effects []ActionEffect `json:"effects"`
}

// ActionBatchSummary describes a recorded local AI/CLI batch in history/context views.
type ActionBatchSummary struct {
	ID          string `json:"id"`
	Source      string `json:"source"`
	Summary     string `json:"summary"`
	OpCount     int    `json:"opCount"`
	CreatedAtMs int64  `json:"createdAtMs"`
	UndoneAtMs  *int64 `json:"undoneAtMs,omitempty"`
}

// UndoConflictItem identifies a single entity modified after a batch was applied.
type UndoConflictItem struct {
	EntityType string `json:"entityType"`
	EntityID   string `json:"entityId"`
	Reason     string `json:"reason"`
}

// UndoConflictError reports post-batch modifications that block a non-forced undo.
type UndoConflictError struct {
	BatchID   string             `json:"batchId"`
	Conflicts []UndoConflictItem `json:"conflicts"`
}

func (e *UndoConflictError) Error() string {
	parts := make([]string, 0, len(e.Conflicts))
	for _, c := range e.Conflicts {
		parts = append(parts, fmt.Sprintf("%s:%s (%s)", c.EntityType, c.EntityID, c.Reason))
	}
	return fmt.Sprintf("undo conflict for batch %s: %s (re-run with force to override)", e.BatchID, strings.Join(parts, "; "))
}

// UndoResult summarizes entities restored or soft-deleted by UndoActionBatch.
type UndoResult struct {
	BatchID          string   `json:"batchId"`
	Summary          string   `json:"summary"`
	Forced           bool     `json:"forced"`
	RestoredTasks    []string `json:"restoredTasks"`
	RestoredSubtasks []string `json:"restoredSubtasks"`
	DeletedTasks     []string `json:"deletedTasks"`
	DeletedSubtasks  []string `json:"deletedSubtasks"`
	DeletedLists     []string `json:"deletedLists"`
}

// Internal undo ledger structures persisted in ai_action_batches.undo_json.
type undoPayload struct {
	ModifiedTasks    []undoModifiedTask    `json:"modifiedTasks"`
	ModifiedSubtasks []undoModifiedSubtask `json:"modifiedSubtasks"`
	CreatedTasks     []undoCreatedTask     `json:"createdTasks"`
	SpawnedTasks     []undoCreatedTask     `json:"spawnedTasks"`
	CreatedSubtasks  []undoCreatedSubtask  `json:"createdSubtasks"`
	CreatedLists     []undoCreatedList     `json:"createdLists"`
}

type undoModifiedTask struct {
	TaskID              string           `json:"taskId"`
	PreTask             domain.Task      `json:"preTask"`
	PreTagIDs           []string         `json:"preTagIds"`
	TagsTouched         bool             `json:"tagsTouched"`
	PostTaskUpdatedAtMs int64            `json:"postTaskUpdatedAtMs"`
	PostTagVersions     map[string]int64 `json:"postTagVersions,omitempty"`
}

type undoModifiedSubtask struct {
	SubtaskID       string         `json:"subtaskId"`
	PreSubtask      domain.Subtask `json:"preSubtask"`
	PostUpdatedAtMs int64          `json:"postUpdatedAtMs"`
}

type undoCreatedTask struct {
	TaskID              string           `json:"taskId"`
	PostTaskUpdatedAtMs int64            `json:"postTaskUpdatedAtMs"`
	SubtaskVersions     map[string]int64 `json:"subtaskVersions"`
	TagVersions         map[string]int64 `json:"tagVersions"`
}

type undoCreatedSubtask struct {
	SubtaskID       string `json:"subtaskId"`
	TaskID          string `json:"taskId"`
	PostUpdatedAtMs int64  `json:"postUpdatedAtMs"`
}

type undoCreatedList struct {
	ListID          string `json:"listId"`
	PostUpdatedAtMs int64  `json:"postUpdatedAtMs"`
}
