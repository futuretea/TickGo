package store

import (
	"context"
	"fmt"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
	"github.com/futuretea/tickgo/internal/domain"
)

// QuickAddInput carries raw quick-add text, deterministic clock/timezone context,
// and optional active-view defaults applied when not overridden by inline tokens.
type QuickAddInput struct {
	RawText            string
	NowMs              int64
	Timezone           string
	DefaultListID      *string
	DefaultPriority    domain.Priority
	DefaultDueAtMs     *int64
	DefaultDueAllDay   bool
	DefaultStartAtMs   *int64
	DefaultDurationMin int
	DefaultTagIDs      []string
}

// QuickAddTask parses inline quick-add syntax, merges active-view defaults when not overridden
// by inline tokens, auto-creates referenced tags, and saves the task atomically.
func (s *Store) QuickAddTask(ctx context.Context, in QuickAddInput) (domain.Task, error) {
	var created domain.Task
	err := s.db.TransactionFunc(ctx, func(tx *sqlite.Tx) error {
		task, _, err := quickAddTaskTx(tx, s, in)
		if err != nil {
			return err
		}
		created = task
		return nil
	})
	if err != nil {
		return domain.Task{}, err
	}
	return created, nil
}

func quickAddTaskTx(tx *sqlite.Tx, s *Store, in QuickAddInput) (domain.Task, []string, error) {
	nowMs := in.NowMs
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	parsed := domain.ParseQuickAdd(in.RawText, nowMs, in.Timezone)
	title, err := domain.ValidateTaskTitle(parsed.Title)
	if err != nil {
		return domain.Task{}, nil, err
	}
	priority, err := resolveQuickAddPriority(parsed, in.DefaultPriority)
	if err != nil {
		return domain.Task{}, nil, err
	}
	listID := normalizeOptionalStringPtr(in.DefaultListID)
	if err := ensureActiveListIDTx(tx, listID); err != nil {
		return domain.Task{}, nil, err
	}
	if err := ensureActiveTagIDsTx(tx, in.DefaultTagIDs); err != nil {
		return domain.Task{}, nil, err
	}
	dueAtMs, dueAllDay, startAtMs, durationMin, err := resolveQuickAddSchedule(parsed, in)
	if err != nil {
		return domain.Task{}, nil, err
	}
	tagIDs, err := resolveQuickAddTagIDsTx(tx, s, in.DefaultTagIDs, parsed.TagNames)
	if err != nil {
		return domain.Task{}, nil, err
	}

	now := s.nextTimestampMs()
	task := domain.Task{
		ID:          domain.NewIDAt(time.UnixMilli(now)),
		ListID:      listID,
		Title:       title,
		Status:      domain.StatusTodo,
		Priority:    priority,
		DueAtMs:     dueAtMs,
		DueAllDay:   dueAllDay,
		DueTZ:       in.Timezone,
		StartAtMs:   startAtMs,
		DurationMin: durationMin,
		SortOrder:   now,
		CreatedAtMs: now,
		SyncEnvelope: domain.SyncEnvelope{
			UpdatedAtMs:     now,
			UpdatedByDevice: s.deviceID,
		},
	}
	if err := insertTaskTx(tx, task); err != nil {
		return domain.Task{}, nil, fmt.Errorf("create task: %w", err)
	}
	if len(tagIDs) > 0 {
		if err := setTaskTagsTx(tx, s, task.ID, tagIDs); err != nil {
			return domain.Task{}, nil, fmt.Errorf("create task tags: %w", err)
		}
	}
	return task, tagIDs, nil
}

func resolveQuickAddPriority(parsed domain.QuickAddParsed, defaultPriority domain.Priority) (domain.Priority, error) {
	if !defaultPriority.Valid() {
		return domain.PriorityNone, fmt.Errorf("invalid priority %d", defaultPriority)
	}
	if parsed.Priority != nil {
		return *parsed.Priority, nil
	}
	return defaultPriority, nil
}

func resolveQuickAddSchedule(parsed domain.QuickAddParsed, in QuickAddInput) (*int64, bool, *int64, int, error) {
	dueAtMs, dueAllDay := parsed.DueAtMs, parsed.DueAllDay
	if dueAtMs != nil {
		return dueAtMs, dueAllDay, nil, 0, nil
	}
	if in.DefaultStartAtMs != nil {
		dur := in.DefaultDurationMin
		if dur == 0 {
			dur = domain.DefaultTimeBlockMinutes
		}
		if err := domain.ValidateTimeBlock(in.DefaultStartAtMs, dur); err != nil {
			return nil, false, nil, 0, err
		}
		startAtMs := cloneInt64Ptr(in.DefaultStartAtMs)
		endMs := domain.TimeBlockDueAtMs(*startAtMs, dur, in.Timezone)
		return &endMs, false, startAtMs, dur, nil
	}
	if in.DefaultDueAtMs != nil {
		return in.DefaultDueAtMs, in.DefaultDueAllDay, nil, 0, nil
	}
	return nil, dueAllDay, nil, 0, nil
}

func resolveQuickAddTagIDsTx(tx *sqlite.Tx, s *Store, defaultTagIDs, inlineTagNames []string) ([]string, error) {
	tagIDs := make([]string, 0, len(defaultTagIDs)+len(inlineTagNames))
	seen := make(map[string]bool, len(defaultTagIDs)+len(inlineTagNames))
	for _, id := range defaultTagIDs {
		if id != "" && !seen[id] {
			seen[id] = true
			tagIDs = append(tagIDs, id)
		}
	}
	for _, name := range inlineTagNames {
		tag, err := createTagTx(tx, s, TagInput{Name: name})
		if err != nil {
			return nil, err
		}
		if !seen[tag.ID] {
			seen[tag.ID] = true
			tagIDs = append(tagIDs, tag.ID)
		}
	}
	return tagIDs, nil
}
