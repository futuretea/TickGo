package store

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
	"github.com/futuretea/tickgo/internal/domain"
)

// Stats summarizes local database counts for diagnostics and UI indicators.
type Stats struct {
	ListsCount    int64 `json:"listsCount"`
	TasksCount    int64 `json:"tasksCount"`
	PendingOutbox int64 `json:"pendingOutbox"`
}

// Store wraps the client-side local SQLite database powered by mygo/plugins/sqlite.
type Store struct {
	db               *sqlite.DB
	path             string
	deviceID         string
	hasTimeBlockCols bool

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
	s.hasTimeBlockCols = true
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

// OpenReadOnly opens an existing local SQLite database in read-only mode without creating files or running migrations.
func OpenReadOnly(ctx context.Context, path string) (*Store, error) {
	if path == "" || path == ":memory:" || strings.HasPrefix(path, "file::memory:") {
		return nil, fmt.Errorf("read-only open requires an existing database file path")
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("stat client sqlite %q: %w", path, err)
	}
	if info.IsDir() {
		return nil, fmt.Errorf("client sqlite path %q is a directory", path)
	}
	db, err := sqlite.Open(ctx, path, sqlite.OpenOptions{ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("open client sqlite read-only: %w", err)
	}
	s := &Store{db: db, path: path}
	if rows, qErr := db.Query(ctx, "SELECT value FROM sync_meta WHERE key = 'device_id'"); qErr == nil && len(rows.Values) > 0 && len(rows.Values[0]) > 0 {
		s.deviceID = asString(rows.Values[0][0])
	}
	s.hasTimeBlockCols = detectTimeBlockCols(ctx, db)
	return s, nil
}

func detectTimeBlockCols(ctx context.Context, db *sqlite.DB) bool {
	rows, err := db.Query(ctx, "PRAGMA table_info(tasks)")
	if err != nil {
		return false
	}
	hasStart, hasDur := false, false
	for _, r := range rows.Values {
		if len(r) < 2 {
			continue
		}
		switch asString(r[1]) {
		case "start_at_ms":
			hasStart = true
		case "duration_min":
			hasDur = true
		}
	}
	return hasStart && hasDur
}

func taskSelectColsFor(prefix string, hasTimeBlock bool) string {
	return taskSelectColsWithExpr(prefix, prefix+"list_id", hasTimeBlock)
}

func taskSelectColsWithExpr(prefix, listIDExpr string, hasTimeBlock bool) string {
	tbCols := "NULL, 0"
	if hasTimeBlock {
		tbCols = prefix + "start_at_ms, " + prefix + "duration_min"
	}
	return fmt.Sprintf(
		"%sid, %s, %stitle, %snotes, %sstatus, %spriority, "+
			"%sdue_at_ms, %sdue_all_day, %sdue_tz, %sremind_at_ms, %srecurrence_rule, "+
			"%scompleted_at_ms, %ssort_order, %screated_at_ms, "+
			"%supdated_at_ms, %supdated_by_device, %sdeleted_at_ms, %sserver_seq, %s",
		prefix, listIDExpr, prefix, prefix, prefix, prefix,
		prefix, prefix, prefix, prefix, prefix,
		prefix, prefix, prefix,
		prefix, prefix, prefix, prefix, tbCols,
	)
}

// DataVersion returns SQLite's PRAGMA data_version, which increments whenever another connection commits to the database.
func (s *Store) DataVersion(ctx context.Context) (int64, error) {
	rows, err := s.db.Query(ctx, "PRAGMA data_version")
	if err != nil {
		return 0, fmt.Errorf("query data_version: %w", err)
	}
	if len(rows.Values) == 0 || len(rows.Values[0]) == 0 {
		return 0, nil
	}
	return asInt64(rows.Values[0][0]), nil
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

// CreateTask creates a default Inbox task locally, indexes it in FTS5, and enqueues an outbox record.
func (s *Store) CreateTask(ctx context.Context, rawTitle string) (domain.Task, error) {
	return s.CreateTaskWithInput(ctx, TaskCreateInput{Title: rawTitle})
}

// ListTasks returns all non-deleted tasks ordered newest first.
func (s *Store) ListTasks(ctx context.Context) ([]domain.Task, error) {
	rows, err := s.db.Query(ctx, `
		SELECT `+s.taskSelectColsWithActiveList()+`
		FROM tasks t
		`+activeListJoinSQL+`
		WHERE t.deleted_at_ms IS NULL
		ORDER BY t.created_at_ms DESC, t.id DESC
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
	t := domain.Task{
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
	if len(r) >= 20 {
		t.StartAtMs = asInt64Ptr(r[18])
		t.DurationMin = int(asInt64(r[19]))
	}
	return t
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
