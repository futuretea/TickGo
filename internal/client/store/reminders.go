package store

import (
	"context"
	"fmt"
)

// DueReminder represents an active task reminder ready to fire locally.
type DueReminder struct {
	TaskID     string
	Title      string
	RemindAtMs int64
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
