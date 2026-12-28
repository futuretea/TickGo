package domain

import (
	"cmp"
	"errors"
	"strings"
)

// Priority represents the four task priority levels, mapped directly to Eisenhower quadrants.
type Priority int

const (
	PriorityNone   Priority = 0
	PriorityLow    Priority = 1
	PriorityMedium Priority = 2
	PriorityHigh   Priority = 3
)

// Valid reports whether p is a known priority level.
func (p Priority) Valid() bool {
	return p >= PriorityNone && p <= PriorityHigh
}

// Quadrant returns the Eisenhower quadrant (1-4) mapped from task priority.
// Q1: Urgent & Important (High), Q2: Important (Medium), Q3: Urgent (Low), Q4: Neither (None).
func (p Priority) Quadrant() int {
	switch p {
	case PriorityHigh:
		return 1
	case PriorityMedium:
		return 2
	case PriorityLow:
		return 3
	default:
		return 4
	}
}

// PriorityFromQuadrant returns the Priority corresponding to Eisenhower quadrant 1-4.
func PriorityFromQuadrant(q int) (Priority, error) {
	switch q {
	case 1:
		return PriorityHigh, nil
	case 2:
		return PriorityMedium, nil
	case 3:
		return PriorityLow, nil
	case 4:
		return PriorityNone, nil
	default:
		return PriorityNone, errors.New("quadrant must be between 1 and 4")
	}
}

// TaskStatus represents the lifecycle state of a task.
type TaskStatus string

const (
	StatusTodo   TaskStatus = "todo"
	StatusDone   TaskStatus = "done"
	StatusWontDo TaskStatus = "wont_do"
)

// Valid reports whether s is a supported task status.
func (s TaskStatus) Valid() bool {
	return s == StatusTodo || s == StatusDone || s == StatusWontDo
}

// SyncEnvelope holds the common LWW and sync cursor fields shared by all syncable entities.
type SyncEnvelope struct {
	UpdatedAtMs     int64  `json:"updatedAtMs"`
	UpdatedByDevice string `json:"updatedByDevice"`
	DeletedAtMs     *int64 `json:"deletedAtMs,omitempty"`
	ServerSeq       int64  `json:"serverSeq"`
}

// CompareVersion defines the deterministic total order for record-level LWW conflict resolution.
// Returns -1 if a < b, 0 if equal, +1 if a > b.
func CompareVersion(aTimeMs int64, aDevice string, bTimeMs int64, bDevice string) int {
	if c := cmp.Compare(aTimeMs, bTimeMs); c != 0 {
		return c
	}
	return cmp.Compare(aDevice, bDevice)
}

// NextMonotonicMs returns a local timestamp strictly greater than prevMs.
func NextMonotonicMs(nowMs, prevMs int64) int64 {
	if nowMs <= prevMs {
		return prevMs + 1
	}
	return nowMs
}

// List is a user-defined task container. Tasks with nil ListID belong to the built-in Inbox.
type List struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Color     string `json:"color,omitempty"`
	Icon      string `json:"icon,omitempty"`
	SortOrder int64  `json:"sortOrder"`
	Archived  bool   `json:"archived"`
	SyncEnvelope
}

const (
	// MinTimeBlockMinutes is the shortest allowed calendar time-block duration.
	MinTimeBlockMinutes = 15
	// MaxTimeBlockMinutes is the longest allowed single-day calendar time-block duration (12 hours).
	MaxTimeBlockMinutes = 720
	// DefaultTimeBlockMinutes is the default duration applied when scheduling a time block.
	DefaultTimeBlockMinutes = 60
)

// Task is the primary todo entity.
type Task struct {
	ID             string     `json:"id"`
	ListID         *string    `json:"listId,omitempty"`
	Title          string     `json:"title"`
	Notes          string     `json:"notes,omitempty"`
	Status         TaskStatus `json:"status"`
	Priority       Priority   `json:"priority"`
	DueAtMs        *int64     `json:"dueAtMs,omitempty"`
	DueAllDay      bool       `json:"dueAllDay"`
	DueTZ          string     `json:"dueTz,omitempty"`
	StartAtMs      *int64     `json:"startAtMs,omitempty"`
	DurationMin    int        `json:"durationMin,omitempty"`
	RemindAtMs     *int64     `json:"remindAtMs,omitempty"`
	RecurrenceRule string     `json:"recurrenceRule,omitempty"`
	CompletedAtMs  *int64     `json:"completedAtMs,omitempty"`
	SortOrder      int64      `json:"sortOrder"`
	CreatedAtMs    int64      `json:"createdAtMs"`
	SyncEnvelope
}

// ValidateTimeBlock checks that optional time-block fields form a valid pair.
func ValidateTimeBlock(startAtMs *int64, durationMin int) error {
	if startAtMs == nil {
		if durationMin != 0 {
			return errors.New("durationMin cannot be set without startAtMs")
		}
		return nil
	}
	if *startAtMs <= 0 {
		return errors.New("startAtMs must be positive")
	}
	if durationMin < MinTimeBlockMinutes || durationMin > MaxTimeBlockMinutes {
		return errors.New("durationMin must be between 15 and 720 minutes")
	}
	return nil
}

// ValidateTaskTitle checks and normalizes a task title.
func ValidateTaskTitle(raw string) (string, error) {
	title := strings.TrimSpace(raw)
	if title == "" {
		return "", errors.New("task title cannot be empty")
	}
	return title, nil
}

// Subtask is an independent checklist item belonging to a Task.
type Subtask struct {
	ID        string `json:"id"`
	TaskID    string `json:"taskId"`
	Title     string `json:"title"`
	Done      bool   `json:"done"`
	SortOrder int64  `json:"sortOrder"`
	SyncEnvelope
}

// Tag is a label assignable to multiple tasks.
type Tag struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Color string `json:"color,omitempty"`
	SyncEnvelope
}

// FocusMode distinguishes countdown Pomodoro sessions from stopwatch sessions.
type FocusMode string

const (
	FocusModePomodoro  FocusMode = "pomodoro"
	FocusModeStopwatch FocusMode = "stopwatch"
)

// FocusStatus distinguishes completed vs aborted focus sessions.
type FocusStatus string

const (
	FocusStatusCompleted FocusStatus = "completed"
	FocusStatusAborted   FocusStatus = "aborted"
)

// FocusSession records a finished or aborted focus session for cross-device statistics.
type FocusSession struct {
	ID          string      `json:"id"`
	TaskID      *string     `json:"taskId,omitempty"`
	Mode        FocusMode   `json:"mode"`
	PlannedSec  int64       `json:"plannedSec"`
	ActualSec   int64       `json:"actualSec"`
	StartedAtMs int64       `json:"startedAtMs"`
	EndedAtMs   int64       `json:"endedAtMs"`
	Status      FocusStatus `json:"status"`
	Note        string      `json:"note,omitempty"`
	SyncEnvelope
}
