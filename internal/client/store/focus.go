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
