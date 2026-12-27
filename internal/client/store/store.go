package store

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
	"github.com/futuretea/tickgo/internal/domain"
	"github.com/futuretea/tickgo/internal/syncproto"
)

// Stats summarizes local database counts for diagnostics and UI indicators.
type Stats struct {
	ListsCount    int64 `json:"listsCount"`
	TasksCount    int64 `json:"tasksCount"`
	PendingOutbox int64 `json:"pendingOutbox"`
}

// Store wraps the client-side local SQLite database powered by mygo/plugins/sqlite.
type Store struct {
	db       *sqlite.DB
	path     string
	deviceID string

	clockMu sync.Mutex
	lastMs  int64
}

// Open opens or creates the local SQLite database at path (or ":memory:") and runs migrations.
func Open(ctx context.Context, path string) (*Store, error) {
	if path == "" {
		return nil, fmt.Errorf("client db path cannot be empty")
	}
	isMemory := path == ":memory:" || strings.HasPrefix(path, "file::memory:")
	if !isMemory {
		dir := filepath.Dir(path)
		if dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, fmt.Errorf("create client db directory: %w", err)
			}
		}
	}

	db, err := sqlite.Open(ctx, path, sqlite.OpenOptions{})
	if err != nil {
		return nil, fmt.Errorf("open client sqlite: %w", err)
	}

	s := &Store{db: db, path: path}
	if !isMemory {
		if _, err := db.Query(ctx, "PRAGMA journal_mode = WAL"); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("enable WAL mode: %w", err)
		}
	}
	if err := s.migrate(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	devID, err := s.ensureDeviceID(ctx)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	s.deviceID = devID
	return s, nil
}

// Close closes the underlying SQLite connection.
func (s *Store) Close() error {
	return s.db.Close()
}

// Path returns the configured SQLite database path.
func (s *Store) Path() string {
	return s.path
}

// DeviceID returns this client installation's stable device identifier.
func (s *Store) DeviceID() string {
	return s.deviceID
}

// SchemaVersion returns the highest applied client schema migration version.
func (s *Store) SchemaVersion(ctx context.Context) (int64, error) {
	rows, err := s.db.Query(ctx, "SELECT COALESCE(MAX(version), 0) FROM schema_migrations")
	if err != nil {
		return 0, err
	}
	if len(rows.Values) == 0 || len(rows.Values[0]) == 0 {
		return 0, nil
	}
	return asInt64(rows.Values[0][0]), nil
}

// Stats returns counts of active lists, active tasks, and queued outbox entries.
func (s *Store) Stats(ctx context.Context) (Stats, error) {
	var st Stats
	err := s.db.TransactionFunc(ctx, func(tx *sqlite.Tx) error {
		r1, err := tx.Query("SELECT COUNT(*) FROM lists WHERE deleted_at_ms IS NULL")
		if err != nil {
			return err
		}
		r2, err := tx.Query("SELECT COUNT(*) FROM tasks WHERE deleted_at_ms IS NULL")
		if err != nil {
			return err
		}
		r3, err := tx.Query("SELECT COUNT(*) FROM sync_outbox")
		if err != nil {
			return err
		}
		st.ListsCount = asInt64(r1.Values[0][0])
		st.TasksCount = asInt64(r2.Values[0][0])
		st.PendingOutbox = asInt64(r3.Values[0][0])
		return nil
	})
	return st, err
}

// CreateTask creates an Inbox task locally, indexes it in FTS5, and enqueues an outbox record.
func (s *Store) CreateTask(ctx context.Context, rawTitle string) (domain.Task, error) {
	title, err := domain.ValidateTaskTitle(rawTitle)
	if err != nil {
		return domain.Task{}, err
	}
	now := s.nextTimestampMs()
	task := domain.Task{
		ID:          domain.NewIDAt(time.UnixMilli(now)),
		Title:       title,
		Status:      domain.StatusTodo,
		Priority:    domain.PriorityNone,
		CreatedAtMs: now,
		SyncEnvelope: domain.SyncEnvelope{
			UpdatedAtMs:     now,
			UpdatedByDevice: s.deviceID,
		},
	}

	payload, err := json.Marshal(task)
	if err != nil {
		return domain.Task{}, fmt.Errorf("marshal task for outbox: %w", err)
	}

	err = s.db.TransactionFunc(ctx, func(tx *sqlite.Tx) error {
		if _, err := tx.Execute(
			`INSERT INTO tasks (
				id, list_id, title, notes, status, priority,
				due_at_ms, due_all_day, due_tz, remind_at_ms, recurrence_rule,
				completed_at_ms, sort_order, created_at_ms,
				updated_at_ms, updated_by_device, deleted_at_ms, server_seq
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			task.ID, nil, task.Title, task.Notes, string(task.Status), int64(task.Priority),
			nil, int64(0), task.DueTZ, nil, task.RecurrenceRule,
			nil, task.SortOrder, task.CreatedAtMs,
			task.UpdatedAtMs, task.UpdatedByDevice, nil, task.ServerSeq,
		); err != nil {
			return err
		}
		if _, err := tx.Execute(
			"INSERT INTO tasks_fts (task_id, title, notes) VALUES (?, ?, ?)",
			task.ID, task.Title, task.Notes,
		); err != nil {
			return err
		}
		_, err := tx.Execute(
			`INSERT INTO sync_outbox (
				entity_type, entity_id, updated_at_ms, updated_by_device,
				deleted_at_ms, payload_json, created_at_ms
			) VALUES (?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(entity_type, entity_id) DO UPDATE SET
				updated_at_ms = excluded.updated_at_ms,
				updated_by_device = excluded.updated_by_device,
				deleted_at_ms = excluded.deleted_at_ms,
				payload_json = excluded.payload_json`,
			string(syncproto.EntityTask), task.ID, task.UpdatedAtMs, task.UpdatedByDevice,
			nil, string(payload), now,
		)
		return err
	})
	if err != nil {
		return domain.Task{}, fmt.Errorf("insert task: %w", err)
	}
	return task, nil
}

// ListTasks returns all non-deleted tasks ordered newest first.
func (s *Store) ListTasks(ctx context.Context) ([]domain.Task, error) {
	rows, err := s.db.Query(ctx, `
		SELECT
			id, list_id, title, notes, status, priority,
			due_at_ms, due_all_day, due_tz, remind_at_ms, recurrence_rule,
			completed_at_ms, sort_order, created_at_ms,
			updated_at_ms, updated_by_device, deleted_at_ms, server_seq
		FROM tasks
		WHERE deleted_at_ms IS NULL
		ORDER BY created_at_ms DESC, id DESC
	`)
	if err != nil {
		return nil, fmt.Errorf("list tasks: %w", err)
	}
	tasks := make([]domain.Task, 0, len(rows.Values))
	for _, r := range rows.Values {
		tasks = append(tasks, scanTask(r))
	}
	return tasks, nil
}

func (s *Store) migrate(ctx context.Context) error {
	if _, err := s.db.Execute(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version INTEGER PRIMARY KEY,
			applied_at_ms INTEGER NOT NULL
		)
	`); err != nil {
		return fmt.Errorf("ensure schema_migrations: %w", err)
	}

	current, err := s.SchemaVersion(ctx)
	if err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}

	for _, m := range migrations {
		if m.version <= current {
			continue
		}
		if err := s.db.TransactionFunc(ctx, func(tx *sqlite.Tx) error {
			for _, stmt := range m.statements {
				if _, err := tx.Execute(stmt); err != nil {
					return fmt.Errorf("statement failed in migration %d: %w", m.version, err)
				}
			}
			_, err := tx.Execute(
				"INSERT INTO schema_migrations (version, applied_at_ms) VALUES (?, ?)",
				m.version, time.Now().UnixMilli(),
			)
			return err
		}); err != nil {
			return fmt.Errorf("apply client migration %d: %w", m.version, err)
		}
	}
	return nil
}

func (s *Store) ensureDeviceID(ctx context.Context) (string, error) {
	var id string
	err := s.db.TransactionFunc(ctx, func(tx *sqlite.Tx) error {
		rows, err := tx.Query("SELECT value FROM sync_meta WHERE key = 'device_id'")
		if err != nil {
			return err
		}
		if len(rows.Values) > 0 && len(rows.Values[0]) > 0 {
			id = asString(rows.Values[0][0])
			return nil
		}
		id = domain.NewID()
		_, err = tx.Execute("INSERT INTO sync_meta (key, value) VALUES ('device_id', ?)", id)
		return err
	})
	return id, err
}

func (s *Store) nextTimestampMs() int64 {
	s.clockMu.Lock()
	defer s.clockMu.Unlock()
	s.lastMs = domain.NextMonotonicMs(time.Now().UnixMilli(), s.lastMs)
	return s.lastMs
}

func scanTask(r []any) domain.Task {
	return domain.Task{
		ID:             asString(r[0]),
		ListID:         asStringPtr(r[1]),
		Title:          asString(r[2]),
		Notes:          asString(r[3]),
		Status:         domain.TaskStatus(asString(r[4])),
		Priority:       domain.Priority(asInt64(r[5])),
		DueAtMs:        asInt64Ptr(r[6]),
		DueAllDay:      asInt64(r[7]) != 0,
		DueTZ:          asString(r[8]),
		RemindAtMs:     asInt64Ptr(r[9]),
		RecurrenceRule: asString(r[10]),
		CompletedAtMs:  asInt64Ptr(r[11]),
		SortOrder:      asInt64(r[12]),
		CreatedAtMs:    asInt64(r[13]),
		SyncEnvelope: domain.SyncEnvelope{
			UpdatedAtMs:     asInt64(r[14]),
			UpdatedByDevice: asString(r[15]),
			DeletedAtMs:     asInt64Ptr(r[16]),
			ServerSeq:       asInt64(r[17]),
		},
	}
}

func asInt64(v any) int64 {
	if v == nil {
		return 0
	}
	if n, ok := v.(int64); ok {
		return n
	}
	return 0
}

func asInt64Ptr(v any) *int64 {
	if v == nil {
		return nil
	}
	if n, ok := v.(int64); ok {
		return &n
	}
	return nil
}

func asString(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func asStringPtr(v any) *string {
	if v == nil {
		return nil
	}
	if s, ok := v.(string); ok {
		return &s
	}
	return nil
}
