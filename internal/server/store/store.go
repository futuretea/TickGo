package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	sqlite "modernc.org/sqlite"
)

// Store wraps the server-side SQLite database (WAL mode, tenant-isolated schema).
type Store struct {
	db *sql.DB
}

type pragmaConnector struct {
	driver.Connector
	pragmas []string
}

func (c pragmaConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	execer, ok := conn.(driver.ExecerContext)
	if !ok {
		_ = conn.Close()
		return nil, fmt.Errorf("sqlite driver connection does not implement ExecerContext")
	}
	for _, p := range c.pragmas {
		if _, err := execer.ExecContext(ctx, p, nil); err != nil {
			_ = conn.Close()
			return nil, fmt.Errorf("apply %q: %w", p, err)
		}
	}
	return conn, nil
}

// Open opens or creates the server SQLite database at path (or ":memory:") and applies migrations.
func Open(ctx context.Context, path string) (*Store, error) {
	if path == "" {
		return nil, fmt.Errorf("server db path cannot be empty")
	}
	isMemory := isMemoryDBPath(path)
	isURI := strings.HasPrefix(path, "file:")
	if !isMemory && !isURI {
		if err := prepareDBFile(path); err != nil {
			return nil, err
		}
	}

	dsn := sqliteDSNForPath(path, isMemory, isURI)
	baseConnector, err := sqlite.NewConnector(dsn)
	if err != nil {
		return nil, fmt.Errorf("open server sqlite connector: %w", err)
	}
	db := sql.OpenDB(pragmaConnector{
		Connector: baseConnector,
		pragmas:   connectionPragmas(isMemory),
	})
	// Single open connection avoids SQLITE_BUSY write contention in WAL mode.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	s := &Store{db: db}
	if err := s.configure(ctx, isMemory); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := s.migrate(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	if !isMemory && !isURI {
		restrictDBPermissions(path)
	}
	return s, nil
}

func isMemoryDBPath(path string) bool {
	return path == ":memory:" || strings.HasPrefix(path, "file::memory:") || strings.Contains(path, "mode=memory")
}

func connectionPragmas(isMemory bool) []string {
	pragmas := []string{
		"PRAGMA busy_timeout = 5000",
		"PRAGMA foreign_keys = ON",
	}
	if !isMemory {
		pragmas = append(pragmas, "PRAGMA synchronous = NORMAL")
	}
	return pragmas
}

func sqliteDSNForPath(path string, isMemory, isURI bool) string {
	if isMemory || isURI || !strings.ContainsAny(path, "?#%") {
		return path
	}
	replacer := strings.NewReplacer("%", "%25", "?", "%3F", "#", "%23")
	return "file:" + replacer.Replace(filepath.ToSlash(path))
}

func prepareDBFile(path string) error {
	dir := filepath.Dir(path)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("create server db directory: %w", err)
		}
	}
	// Pre-create and tighten the main DB file to 0600 before opening SQLite so
	// SQLite inherits owner-only permissions when creating -wal and -shm sidecar files.
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return fmt.Errorf("prepare server db file: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("close prepared server db file: %w", err)
	}
	_ = os.Chmod(path, 0o600)
	return nil
}

func restrictDBPermissions(path string) {
	// Restrict DB and WAL/SHM sidecar permissions so stored jwt_secret and password hashes are owner-readable only.
	for _, target := range []string{path, path + "-wal", path + "-shm"} {
		_ = os.Chmod(target, 0o600)
	}
}

func (s *Store) configure(ctx context.Context, isMemory bool) error {
	if isMemory {
		return s.db.PingContext(ctx)
	}
	if _, err := s.db.ExecContext(ctx, "PRAGMA journal_mode = WAL"); err != nil {
		return fmt.Errorf("apply %q: %w", "PRAGMA journal_mode = WAL", err)
	}
	return nil
}

// Ping verifies database connectivity.
func (s *Store) Ping(ctx context.Context) error {
	return s.db.PingContext(ctx)
}

// Close closes the underlying SQLite connection.
func (s *Store) Close() error {
	return s.db.Close()
}

// SchemaVersion returns the highest applied migration version.
func (s *Store) SchemaVersion(ctx context.Context) (int, error) {
	var v int
	err := s.db.QueryRowContext(ctx, "SELECT COALESCE(MAX(version), 0) FROM schema_migrations").Scan(&v)
	return v, err
}

// BackupTo writes a consistent point-in-time SQLite snapshot to destPath using VACUUM INTO.
// destPath must not already exist; parent directories are created with 0700 permissions.
func (s *Store) BackupTo(ctx context.Context, destPath string) error {
	if destPath == "" {
		return fmt.Errorf("backup destination path cannot be empty")
	}
	if _, err := os.Stat(destPath); err == nil {
		return fmt.Errorf("backup destination %q already exists", destPath)
	}
	dir := filepath.Dir(destPath)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("create backup directory: %w", err)
		}
	}
	if _, err := s.db.ExecContext(ctx, "VACUUM INTO ?", destPath); err != nil {
		return fmt.Errorf("vacuum into backup: %w", err)
	}
	_ = os.Chmod(destPath, 0o600)
	return nil
}

func (s *Store) migrate(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, `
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
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("begin migration %d: %w", m.version, err)
		}
		if _, err := tx.ExecContext(ctx, m.sql); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("exec migration %d: %w", m.version, err)
		}
		if _, err := tx.ExecContext(
			ctx,
			"INSERT INTO schema_migrations (version, applied_at_ms) VALUES (?, CAST(unixepoch('subsec') * 1000 AS INTEGER))",
			m.version,
		); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("record migration %d: %w", m.version, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit migration %d: %w", m.version, err)
		}
	}
	return nil
}

type migration struct {
	version int
	sql     string
}

var migrations = []migration{
	{
		version: 1,
		sql: `
CREATE TABLE users (
	id TEXT PRIMARY KEY,
	email TEXT NOT NULL UNIQUE,
	password_hash TEXT NOT NULL,
	created_at_ms INTEGER NOT NULL
);

CREATE TABLE sessions (
	id TEXT PRIMARY KEY,
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	device_id TEXT NOT NULL,
	refresh_token_hash TEXT NOT NULL UNIQUE,
	expires_at_ms INTEGER NOT NULL,
	revoked_at_ms INTEGER,
	created_at_ms INTEGER NOT NULL
);
CREATE INDEX idx_sessions_user_id ON sessions(user_id);

CREATE TABLE change_log (
	server_seq INTEGER PRIMARY KEY AUTOINCREMENT,
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	entity_type TEXT NOT NULL,
	entity_id TEXT NOT NULL,
	updated_at_ms INTEGER NOT NULL,
	updated_by_device TEXT NOT NULL,
	deleted_at_ms INTEGER,
	payload_json TEXT
);
CREATE INDEX idx_change_log_user_seq ON change_log(user_id, server_seq);

CREATE TABLE sync_entities (
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	entity_type TEXT NOT NULL,
	entity_id TEXT NOT NULL,
	updated_at_ms INTEGER NOT NULL,
	updated_by_device TEXT NOT NULL,
	deleted_at_ms INTEGER,
	server_seq INTEGER NOT NULL,
	payload_json TEXT,
	PRIMARY KEY (user_id, entity_type, entity_id)
);
CREATE INDEX idx_sync_entities_user_seq ON sync_entities(user_id, server_seq);
`,
	},
	{
		version: 2,
		sql: `
CREATE TABLE server_meta (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL
);

CREATE TABLE seq_alloc (
	seq INTEGER PRIMARY KEY AUTOINCREMENT
);

ALTER TABLE sessions ADD COLUMN family_id TEXT NOT NULL DEFAULT '';
CREATE INDEX idx_sessions_family_id ON sessions(family_id);
`,
	},
}
