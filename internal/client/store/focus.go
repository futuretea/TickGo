package store

import (
	"context"
	"fmt"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
	"github.com/futuretea/tickgo/internal/domain"
	"github.com/futuretea/tickgo/internal/syncproto"
)

// FocusStats aggregates completed focus session counts and durations.
type FocusStats struct {
	TodayCount     int64                 `json:"todayCount"`
	TodaySec       int64                 `json:"todaySec"`
	WeekCount      int64                 `json:"weekCount"`
	WeekSec        int64                 `json:"weekSec"`
	TotalCount     int64                 `json:"totalCount"`
	TotalSec       int64                 `json:"totalSec"`
	RecentSessions []domain.FocusSession `json:"recentSessions"`
}

// DueReminder represents an active task reminder ready to fire locally.
type DueReminder struct {
	TaskID     string
	Title      string
	RemindAtMs int64
}

// SaveFocusSession inserts a completed or aborted focus session and enqueues it for sync.
func (s *Store) SaveFocusSession(ctx context.Context, session domain.FocusSession) (domain.FocusSession, error) {
	now := s.nextTimestampMs()
	if session.ID == "" {
		session.ID = domain.NewIDAt(time.UnixMilli(now))
	}
	if session.Mode == "" {
		session.Mode = domain.FocusModePomodoro
	}
	if session.Status == "" {
		session.Status = domain.FocusStatusCompleted
	}
	if session.EndedAtMs <= 0 {
		session.EndedAtMs = now
	}
	if session.StartedAtMs <= 0 {
		session.StartedAtMs = session.EndedAtMs - session.ActualSec*1000
	}
	session.TaskID = normalizeOptionalStringPtr(session.TaskID)
	session.UpdatedAtMs = now
	session.UpdatedByDevice = s.deviceID

	err := s.db.TransactionFunc(ctx, func(tx *sqlite.Tx) error {
		if _, err := tx.Execute(
			`INSERT INTO focus_sessions (
				id, task_id, mode, planned_sec, actual_sec,
				started_at_ms, ended_at_ms, status, note,
				updated_at_ms, updated_by_device, deleted_at_ms, server_seq
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL, 0)`,
			session.ID, nullableStringArg(session.TaskID), string(session.Mode),
			session.PlannedSec, session.ActualSec, session.StartedAtMs, session.EndedAtMs,
			string(session.Status), session.Note, session.UpdatedAtMs, session.UpdatedByDevice,
		); err != nil {
			return err
		}
		return enqueueOutboxTx(tx, syncproto.EntityFocusSession, session.ID, session.UpdatedAtMs, session.UpdatedByDevice, nil, session)
	})
	if err != nil {
		return domain.FocusSession{}, fmt.Errorf("save focus session: %w", err)
	}
	return session, nil
}

// FocusStats computes today, rolling 7-day, and all-time focus stats plus recent sessions.
func (s *Store) FocusStats(ctx context.Context, nowMs int64, tzName string) (FocusStats, error) {
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	loc := domain.ResolveLocation(tzName)
	now := time.UnixMilli(nowMs).In(loc)
	startTodayMs := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc).UnixMilli()
	startWeekMs := time.Date(now.Year(), now.Month(), now.Day()-6, 0, 0, 0, 0, loc).UnixMilli()

	stats := FocusStats{
		RecentSessions: []domain.FocusSession{},
	}
	err := s.db.TransactionFunc(ctx, func(tx *sqlite.Tx) error {
		r, err := tx.Query(`
			SELECT
				COALESCE(SUM(CASE WHEN started_at_ms >= ? THEN 1 ELSE 0 END), 0),
				COALESCE(SUM(CASE WHEN started_at_ms >= ? THEN actual_sec ELSE 0 END), 0),
				COALESCE(SUM(CASE WHEN started_at_ms >= ? THEN 1 ELSE 0 END), 0),
				COALESCE(SUM(CASE WHEN started_at_ms >= ? THEN actual_sec ELSE 0 END), 0),
				COUNT(*),
				COALESCE(SUM(actual_sec), 0)
			FROM focus_sessions
			WHERE deleted_at_ms IS NULL AND actual_sec > 0
		`, startTodayMs, startTodayMs, startWeekMs, startWeekMs)
		if err != nil {
			return err
		}
		if len(r.Values) > 0 {
			row := r.Values[0]
			stats.TodayCount = asInt64(row[0])
			stats.TodaySec = asInt64(row[1])
			stats.WeekCount = asInt64(row[2])
			stats.WeekSec = asInt64(row[3])
			stats.TotalCount = asInt64(row[4])
			stats.TotalSec = asInt64(row[5])
		}

		recentRows, err := tx.Query(`
			SELECT
				id, task_id, mode, planned_sec, actual_sec,
				started_at_ms, ended_at_ms, status, note,
				updated_at_ms, updated_by_device, deleted_at_ms, server_seq
			FROM focus_sessions
			WHERE deleted_at_ms IS NULL
			ORDER BY started_at_ms DESC
			LIMIT 20
		`)
		if err != nil {
			return err
		}
		for _, row := range recentRows.Values {
			stats.RecentSessions = append(stats.RecentSessions, scanFocusSession(row))
		}
		return nil
	})
	return stats, err
}

// PendingDueReminders returns unfinished tasks whose remind_at_ms is due and not yet fired locally.
func (s *Store) PendingDueReminders(ctx context.Context, nowMs int64) ([]DueReminder, error) {
	rows, err := s.db.Query(ctx, `
		SELECT t.id, t.title, t.remind_at_ms
		FROM tasks t
		LEFT JOIN local_fired_reminders f ON f.task_id = t.id
		WHERE t.deleted_at_ms IS NULL
		  AND t.status != 'done'
		  AND t.remind_at_ms IS NOT NULL
		  AND t.remind_at_ms <= ?
		  AND (f.task_id IS NULL OR f.remind_at_ms != t.remind_at_ms)
		ORDER BY t.remind_at_ms ASC
		LIMIT 20
	`, nowMs)
	if err != nil {
		return nil, fmt.Errorf("query pending reminders: %w", err)
	}
	out := make([]DueReminder, 0, len(rows.Values))
	for _, r := range rows.Values {
		out = append(out, DueReminder{
			TaskID:     asString(r[0]),
			Title:      asString(r[1]),
			RemindAtMs: asInt64(r[2]),
		})
	}
	return out, nil
}

// MarkReminderFired records that a task's reminder timestamp has been delivered locally.
func (s *Store) MarkReminderFired(ctx context.Context, taskID string, remindAtMs, firedAtMs int64) error {
	_, err := s.db.Execute(ctx, `
		INSERT INTO local_fired_reminders (task_id, remind_at_ms, fired_at_ms)
		VALUES (?, ?, ?)
		ON CONFLICT(task_id) DO UPDATE SET
			remind_at_ms = excluded.remind_at_ms,
			fired_at_ms = excluded.fired_at_ms
	`, taskID, remindAtMs, firedAtMs)
	return err
}

// QuickAddInput carries raw quick-add text, deterministic clock/timezone context,
// and optional active-view defaults applied when not overridden by inline tokens.
type QuickAddInput struct {
	RawText          string
	NowMs            int64
	Timezone         string
	DefaultListID    *string
	DefaultPriority  domain.Priority
	DefaultDueAtMs   *int64
	DefaultDueAllDay bool
	DefaultTagIDs    []string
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
	tagIDs, err := resolveQuickAddTagIDsTx(tx, s, in.DefaultTagIDs, parsed.TagNames)
	if err != nil {
		return domain.Task{}, nil, err
	}

	priority := parsed.Priority
	if priority == domain.PriorityNone && in.DefaultPriority != domain.PriorityNone {
		priority = in.DefaultPriority
	}
	dueAtMs, dueAllDay := parsed.DueAtMs, parsed.DueAllDay
	if dueAtMs == nil && in.DefaultDueAtMs != nil {
		dueAtMs, dueAllDay = in.DefaultDueAtMs, in.DefaultDueAllDay
	}

	now := s.nextTimestampMs()
	task := domain.Task{
		ID:          domain.NewIDAt(time.UnixMilli(now)),
		ListID:      normalizeOptionalStringPtr(in.DefaultListID),
		Title:       title,
		Status:      domain.StatusTodo,
		Priority:    priority,
		DueAtMs:     dueAtMs,
		DueAllDay:   dueAllDay,
		DueTZ:       in.Timezone,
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

func scanFocusSession(r []any) domain.FocusSession {
	return domain.FocusSession{
		ID:          asString(r[0]),
		TaskID:      asStringPtr(r[1]),
		Mode:        domain.FocusMode(asString(r[2])),
		PlannedSec:  asInt64(r[3]),
		ActualSec:   asInt64(r[4]),
		StartedAtMs: asInt64(r[5]),
		EndedAtMs:   asInt64(r[6]),
		Status:      domain.FocusStatus(asString(r[7])),
		Note:        asString(r[8]),
		SyncEnvelope: domain.SyncEnvelope{
			UpdatedAtMs:     asInt64(r[9]),
			UpdatedByDevice: asString(r[10]),
			DeletedAtMs:     asInt64Ptr(r[11]),
			ServerSeq:       asInt64(r[12]),
		},
	}
}
