package store

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/futuretea/tickgo/internal/syncproto"
)

func TestOpenAndMigrateMemory(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open(:memory:) failed: %v", err)
	}
	defer s.Close()

	if err := s.Ping(ctx); err != nil {
		t.Fatalf("Ping failed: %v", err)
	}
	v, err := s.SchemaVersion(ctx)
	if err != nil {
		t.Fatalf("SchemaVersion failed: %v", err)
	}
	if v != 2 {
		t.Fatalf("SchemaVersion = %d, want 2", v)
	}
}

func TestOpenFileWALAndIdempotentReopen(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "server.db")

	s1, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("first Open failed: %v", err)
	}
	if err := s1.Close(); err != nil {
		t.Fatalf("first Close failed: %v", err)
	}

	s2, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("second Open failed: %v", err)
	}
	defer s2.Close()

	v, err := s2.SchemaVersion(ctx)
	if err != nil || v != 2 {
		t.Fatalf("SchemaVersion after reopen = (%d, %v), want (2, nil)", v, err)
	}

	backupPath := filepath.Join(t.TempDir(), "backup", "server-backup.db")
	if err := s2.BackupTo(ctx, backupPath); err != nil {
		t.Fatalf("BackupTo failed: %v", err)
	}
	if err := s2.BackupTo(ctx, backupPath); err == nil {
		t.Fatal("expected BackupTo to refuse overwriting an existing file")
	}
	backed, err := Open(ctx, backupPath)
	if err != nil {
		t.Fatalf("Open backup db failed: %v", err)
	}
	defer backed.Close()
	bv, err := backed.SchemaVersion(ctx)
	if err != nil || bv != 2 {
		t.Fatalf("backup SchemaVersion = (%d, %v), want (2, nil)", bv, err)
	}
}

func TestRotateSessionRejectsExpiredAndMismatchedDevice(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open(:memory:) failed: %v", err)
	}
	defer s.Close()

	u, err := s.CreateUser(ctx, "alice@example.com", "argon2id-hash")
	if err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	const baseNow int64 = 1_700_000_000_000
	if _, err := s.CreateSession(ctx, u.ID, "dev-1", "hash-1", baseNow+60_000); err != nil {
		t.Fatalf("CreateSession(active) failed: %v", err)
	}

	// Mismatched or empty deviceID must be rejected without issuing a new session or revoking the valid token.
	for _, badDev := range []string{"", "dev-other"} {
		if _, err := s.RotateSession(ctx, "hash-1", "hash-rejected", badDev, baseNow+1_000, baseNow+120_000); !errors.Is(err, ErrInvalidSession) {
			t.Fatalf("RotateSession(device=%q) err = %v, want ErrInvalidSession", badDev, err)
		}
	}

	// Legitimate device can still rotate, and replaying the rotated hash revokes the entire family.
	rotated, err := s.RotateSession(ctx, "hash-1", "hash-2", "dev-1", baseNow+2_000, baseNow+120_000)
	if err != nil || rotated.RefreshTokenHash != "hash-2" {
		t.Fatalf("RotateSession(valid) = (%+v, %v)", rotated, err)
	}
	if _, err := s.RotateSession(ctx, "hash-1", "hash-replay", "dev-1", baseNow+3_000, baseNow+120_000); !errors.Is(err, ErrTokenReuse) {
		t.Fatalf("RotateSession(replay) err = %v, want ErrTokenReuse", err)
	}
	if _, err := s.RotateSession(ctx, "hash-2", "hash-after-reuse", "dev-1", baseNow+4_000, baseNow+120_000); !errors.Is(err, ErrTokenReuse) {
		t.Fatalf("RotateSession(revoked family sibling) err = %v, want ErrTokenReuse", err)
	}

	// Expired session must be rejected and marked revoked without issuing a replacement.
	if _, err := s.CreateSession(ctx, u.ID, "dev-2", "hash-exp", baseNow+5_000); err != nil {
		t.Fatalf("CreateSession(expired) failed: %v", err)
	}
	if _, err := s.RotateSession(ctx, "hash-exp", "hash-exp-next", "dev-2", baseNow+5_000, baseNow+120_000); !errors.Is(err, ErrInvalidSession) {
		t.Fatalf("RotateSession(expired) err = %v, want ErrInvalidSession", err)
	}
	if _, err := s.RotateSession(ctx, "hash-exp", "hash-exp-replay", "dev-2", baseNow+6_000, baseNow+120_000); !errors.Is(err, ErrTokenReuse) {
		t.Fatalf("expected expired session to be persisted as revoked (ErrTokenReuse on reuse), got %v", err)
	}
	if _, err := s.RotateSession(ctx, "hash-exp-next", "hash-never", "dev-2", baseNow+6_000, baseNow+120_000); !errors.Is(err, ErrInvalidSession) {
		t.Fatalf("expected replacement hash not to exist after expired rejection, got %v", err)
	}
}

func TestAdminUserManagementListResetDeleteTenantIsolated(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open(:memory:) failed: %v", err)
	}
	defer s.Close()

	alice, err := s.CreateUser(ctx, "alice@example.com", "hash-alice-v1")
	if err != nil {
		t.Fatalf("CreateUser(alice) failed: %v", err)
	}
	bob, err := s.CreateUser(ctx, "bob@example.com", "hash-bob-v1")
	if err != nil {
		t.Fatalf("CreateUser(bob) failed: %v", err)
	}

	futureExp := int64(4_102_444_800_000) // 2100-01-01
	if _, err := s.CreateSession(ctx, alice.ID, "dev-a1", "a-refresh-1", futureExp); err != nil {
		t.Fatalf("CreateSession(alice) failed: %v", err)
	}
	if _, err := s.CreateSession(ctx, bob.ID, "dev-b1", "b-refresh-1", futureExp); err != nil {
		t.Fatalf("CreateSession(bob) failed: %v", err)
	}
	if _, err := s.db.ExecContext(
		ctx,
		`INSERT INTO sync_entities (user_id, entity_type, entity_id, updated_at_ms, updated_by_device, server_seq, payload_json)
		VALUES (?, 'task', 't-a', 1000, 'dev-a1', 1, '{}'), (?, 'task', 't-b', 1000, 'dev-b1', 2, '{}')`,
		alice.ID, bob.ID,
	); err != nil {
		t.Fatalf("seed sync_entities failed: %v", err)
	}
	if _, err := s.db.ExecContext(
		ctx,
		`INSERT INTO change_log (user_id, entity_type, entity_id, updated_at_ms, updated_by_device, payload_json)
		VALUES (?, 'task', 't-a', 1000, 'dev-a1', '{}'), (?, 'task', 't-b', 1000, 'dev-b1', '{}')`,
		alice.ID, bob.ID,
	); err != nil {
		t.Fatalf("seed change_log failed: %v", err)
	}

	users, err := s.ListUsers(ctx)
	if err != nil {
		t.Fatalf("ListUsers failed: %v", err)
	}
	if len(users) != 2 || users[0].Email != "alice@example.com" || users[0].ActiveSessionCount != 1 || users[0].EntityCount != 1 {
		t.Fatalf("unexpected ListUsers result: %+v", users)
	}

	// Resetting Alice's password updates her hash and revokes only her sessions.
	updated, revoked, err := s.ResetUserPassword(ctx, "alice@example.com", "hash-alice-v2")
	if err != nil || updated.PasswordHash != "hash-alice-v2" || revoked != 1 {
		t.Fatalf("ResetUserPassword(alice) = (%+v, %d, %v)", updated, revoked, err)
	}
	if _, err := s.RotateSession(ctx, "a-refresh-1", "a-refresh-2", "dev-a1", 2_000, futureExp); !errors.Is(err, ErrTokenReuse) {
		t.Fatalf("expected Alice's revoked session to be rejected with ErrTokenReuse, got %v", err)
	}
	if _, err := s.RotateSession(ctx, "b-refresh-1", "b-refresh-2", "dev-b1", 2_000, futureExp); err != nil {
		t.Fatalf("expected Bob's session to remain valid after Alice's reset, got %v", err)
	}

	if _, _, err := s.ResetUserPassword(ctx, "nobody@example.com", "hash-x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("ResetUserPassword(missing) err = %v, want ErrNotFound", err)
	}

	// Deleting Alice cascades her rows without affecting Bob.
	deleted, err := s.DeleteUser(ctx, "alice@example.com")
	if err != nil || deleted.ID != alice.ID {
		t.Fatalf("DeleteUser(alice) = (%+v, %v)", deleted, err)
	}
	if _, err := s.DeleteUser(ctx, "alice@example.com"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second DeleteUser(alice) err = %v, want ErrNotFound", err)
	}

	remaining, err := s.ListUsers(ctx)
	if err != nil || len(remaining) != 1 || remaining[0].Email != "bob@example.com" || remaining[0].ActiveSessionCount != 1 || remaining[0].EntityCount != 1 {
		t.Fatalf("unexpected remaining users after delete: %+v, err=%v", remaining, err)
	}

	// Directly assert foreign-key cascade deleted Alice's rows while preserving Bob's in all child tables.
	for _, tbl := range []string{"sessions", "sync_entities", "change_log"} {
		var aliceCount, bobCount int
		if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+tbl+" WHERE user_id = ?", alice.ID).Scan(&aliceCount); err != nil {
			t.Fatalf("count alice in %s: %v", tbl, err)
		}
		if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+tbl+" WHERE user_id = ?", bob.ID).Scan(&bobCount); err != nil {
			t.Fatalf("count bob in %s: %v", tbl, err)
		}
		if aliceCount != 0 {
			t.Fatalf("expected 0 rows for deleted user alice in %s, got %d", tbl, aliceCount)
		}
		if bobCount == 0 {
			t.Fatalf("expected bob rows preserved in %s, got 0", tbl)
		}
	}
}

func TestSyncStoreRejectsDeletedUserAtomically(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open(:memory:) failed: %v", err)
	}
	defer s.Close()

	alice, err := s.CreateUser(ctx, "alice@example.com", "hash-alice")
	if err != nil {
		t.Fatalf("CreateUser(alice): %v", err)
	}
	bob, err := s.CreateUser(ctx, "bob@example.com", "hash-bob")
	if err != nil {
		t.Fatalf("CreateUser(bob): %v", err)
	}

	seedChange := func(id, title string) syncproto.ChangeRecord {
		return syncproto.ChangeRecord{
			EntityType:      syncproto.EntityTask,
			EntityID:        id,
			UpdatedAtMs:     1000,
			UpdatedByDevice: "dev-1",
			Payload:         json.RawMessage(`{"id":"` + id + `","title":"` + title + `"}`),
		}
	}
	if _, err := s.ApplyPush(ctx, alice.ID, []syncproto.ChangeRecord{seedChange("task-a", "Alice")}); err != nil {
		t.Fatalf("seed Alice push: %v", err)
	}
	if _, err := s.ApplyPush(ctx, bob.ID, []syncproto.ChangeRecord{seedChange("task-b", "Bob")}); err != nil {
		t.Fatalf("seed Bob push: %v", err)
	}
	if err := s.SetMinAvailableSeq(ctx, 100); err != nil {
		t.Fatalf("SetMinAvailableSeq: %v", err)
	}
	if _, err := s.DeleteUser(ctx, "alice@example.com"); err != nil {
		t.Fatalf("DeleteUser(alice): %v", err)
	}

	t.Run("ApplyPushEmptyAndNonEmpty", func(t *testing.T) {
		if _, err := s.ApplyPush(ctx, alice.ID, nil); !errors.Is(err, ErrNotFound) {
			t.Fatalf("empty ApplyPush(deleted) err = %v, want ErrNotFound", err)
		}
		if _, err := s.ApplyPush(ctx, alice.ID, []syncproto.ChangeRecord{seedChange("task-a2", "After delete")}); !errors.Is(err, ErrNotFound) {
			t.Fatalf("non-empty ApplyPush(deleted) err = %v, want ErrNotFound", err)
		}
	})

	t.Run("PullChangesIncrementalFullAndStaleCursor", func(t *testing.T) {
		if _, err := s.PullChanges(ctx, alice.ID, 0, 50, false); !errors.Is(err, ErrNotFound) {
			t.Fatalf("PullChanges(deleted, after=0, full=false) err = %v, want ErrNotFound", err)
		}
		if _, err := s.PullChanges(ctx, alice.ID, 0, 50, true); !errors.Is(err, ErrNotFound) {
			t.Fatalf("PullChanges(deleted, after=0, full=true) err = %v, want ErrNotFound", err)
		}
		if _, err := s.PullChanges(ctx, alice.ID, 1, 50, false); !errors.Is(err, ErrNotFound) {
			t.Fatalf("PullChanges(deleted, stale cursor < min_seq) err = %v, want ErrNotFound (not ErrResyncRequired)", err)
		}
	})

	t.Run("SiblingTenantUnaffected", func(t *testing.T) {
		pull, err := s.PullChanges(ctx, bob.ID, 0, 50, true)
		if err != nil || len(pull.Changes) != 1 || pull.Changes[0].EntityID != "task-b" {
			t.Fatalf("Bob PullChanges = (%+v, %v), want 1 task-b", pull, err)
		}
		push, err := s.ApplyPush(ctx, bob.ID, []syncproto.ChangeRecord{seedChange("task-b2", "Bob 2")})
		if err != nil || len(push.AcceptedIDs) != 1 {
			t.Fatalf("Bob ApplyPush = (%+v, %v), want 1 accepted", push, err)
		}
	})
}

func TestOpenPreservesPragmasAfterCanceledQueryAndEnforcesCascade(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "server.db")
	s, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open(%q) failed: %v", dbPath, err)
	}
	defer s.Close()

	// Seed user + session + sync_entities/change_log rows.
	u, err := s.CreateUser(ctx, "cascade@example.com", "hash-cascade")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if _, err := s.CreateSession(ctx, u.ID, "dev-1", "tok-hash-1", time.Now().Add(time.Hour).UnixMilli()); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	if _, err := s.ApplyPush(ctx, u.ID, []syncproto.ChangeRecord{{
		EntityType:      syncproto.EntityTask,
		EntityID:        "task-cascade-1",
		UpdatedAtMs:     1000,
		UpdatedByDevice: "dev-1",
		Payload:         json.RawMessage(`{"id":"task-cascade-1","title":"Keep cascade alive"}`),
	}}); err != nil {
		t.Fatalf("ApplyPush: %v", err)
	}

	// Create a connection-scoped TEMP table before cancellation so we can positively
	// prove that database/sql discarded and replaced the physical SQLite connection.
	if _, err := s.db.ExecContext(ctx, `CREATE TEMP TABLE _conn_probe (x INTEGER)`); err != nil {
		t.Fatalf("create connection probe temp table: %v", err)
	}
	var probeBefore int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_temp_master WHERE name = '_conn_probe'`).Scan(&probeBefore); err != nil || probeBefore != 1 {
		t.Fatalf("temp probe before cancel = (%d, %v), want (1, nil)", probeBefore, err)
	}

	// Interrupt an in-flight SQLite query via context cancellation so modernc.org/sqlite marks
	// the physical connection unusable and database/sql opens a replacement connection.
	cancelCtx, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()
	var sink int64
	if err := s.db.QueryRowContext(
		cancelCtx,
		`WITH RECURSIVE cnt(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM cnt WHERE x < 500000000) SELECT sum(x) FROM cnt`,
	).Scan(&sink); err == nil {
		t.Fatal("expected recursive query to be interrupted by canceled context")
	} else if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("interrupted query err = %v, want context.DeadlineExceeded", err)
	}

	// Connection-scoped TEMP table MUST be gone, proving a brand-new physical connection was opened.
	var probeAfter int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_temp_master WHERE name = '_conn_probe'`).Scan(&probeAfter); err != nil || probeAfter != 0 {
		t.Fatalf("expected physical connection replacement (temp probe count=0), got (%d, %v)", probeAfter, err)
	}

	// Verify the replacement physical connection STILL has all required per-connection PRAGMAs.
	var fk, busy, syncMode int
	var journal string
	if err := s.db.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&fk); err != nil {
		t.Fatalf("PRAGMA foreign_keys: %v", err)
	}
	if err := s.db.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&busy); err != nil {
		t.Fatalf("PRAGMA busy_timeout: %v", err)
	}
	if err := s.db.QueryRowContext(ctx, "PRAGMA synchronous").Scan(&syncMode); err != nil {
		t.Fatalf("PRAGMA synchronous: %v", err)
	}
	if err := s.db.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&journal); err != nil {
		t.Fatalf("PRAGMA journal_mode: %v", err)
	}
	if fk != 1 {
		t.Fatalf("replacement conn PRAGMA foreign_keys = %d, want 1", fk)
	}
	if busy != 5000 {
		t.Fatalf("replacement conn PRAGMA busy_timeout = %d, want 5000", busy)
	}
	if syncMode != 1 {
		t.Fatalf("replacement conn PRAGMA synchronous = %d, want 1 (NORMAL)", syncMode)
	}
	if !strings.EqualFold(journal, "wal") {
		t.Fatalf("replacement conn PRAGMA journal_mode = %q, want wal", journal)
	}

	// Verify FK constraints reject orphan session inserts on the recycled connection.
	if _, err := s.CreateSession(ctx, "nonexistent-user-id", "dev-orphan", "tok-orphan", time.Now().Add(time.Hour).UnixMilli()); err == nil {
		t.Fatal("expected FK constraint error creating session for nonexistent user on recycled conn")
	}

	// Verify ON DELETE CASCADE still removes sessions, sync_entities, and change_log on DeleteUser.
	deleted, err := s.DeleteUser(ctx, "cascade@example.com")
	if err != nil || deleted.ID != u.ID {
		t.Fatalf("DeleteUser = (%+v, %v), want ID=%q", deleted, err, u.ID)
	}
	for _, table := range []string{"sessions", "sync_entities", "change_log"} {
		var count int
		if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table+" WHERE user_id = ?", u.ID).Scan(&count); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		if count != 0 {
			t.Fatalf("expected 0 orphaned rows in %s after DeleteUser on recycled conn, got %d", table, count)
		}
	}
}

func TestOpenRestrictsDBAndWALSHMPermissionsAndSpecialPaths(t *testing.T) {
	ctx := context.Background()

	// 1. Fresh DB inside a pre-existing 0755 dir must create .db, -wal, and -shm with 0600 permissions.
	dir := filepath.Join(t.TempDir(), "public-dir")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatalf("Chmod dir: %v", err)
	}
	dbPath := filepath.Join(dir, "tickgo-server.db")
	s, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open(%q): %v", dbPath, err)
	}
	secret1, err := s.EnsureJWTSecret(ctx)
	if err != nil || len(secret1) == 0 {
		t.Fatalf("EnsureJWTSecret: (len=%d, %v)", len(secret1), err)
	}
	if _, err := s.CreateUser(ctx, "perms@example.com", "hash-1"); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}

	assertPerm0600 := func(p string) {
		t.Helper()
		if runtime.GOOS == "windows" {
			return
		}
		fi, err := os.Stat(p)
		if err != nil {
			t.Fatalf("Stat(%q): %v", p, err)
		}
		if got := fi.Mode().Perm(); got != 0o600 {
			t.Fatalf("file %q mode = %04o, want 0600", filepath.Base(p), got)
		}
	}
	assertPerm0600(dbPath)
	assertPerm0600(dbPath + "-wal")
	assertPerm0600(dbPath + "-shm")

	// 2a. Pre-existing on-disk 0644 .db/-wal/-shm (simulating crash-recovery / legacy sidecars)
	// MUST be tightened to 0600 directly by Open() (testing restrictDBPermissions without losing WAL/SHM).
	crashDir := filepath.Join(t.TempDir(), "crash-recovery")
	if err := os.MkdirAll(crashDir, 0o755); err != nil {
		t.Fatalf("MkdirAll crashDir: %v", err)
	}
	crashDBPath := filepath.Join(crashDir, "tickgo-server.db")
	for _, suffix := range []string{"", "-wal", "-shm"} {
		data, err := os.ReadFile(dbPath + suffix)
		if err != nil {
			t.Fatalf("ReadFile(%q): %v", dbPath+suffix, err)
		}
		dst := crashDBPath + suffix
		if err := os.WriteFile(dst, data, 0o644); err != nil {
			t.Fatalf("WriteFile(%q): %v", dst, err)
		}
		if runtime.GOOS != "windows" {
			if err := os.Chmod(dst, 0o644); err != nil {
				t.Fatalf("Chmod(%q, 0644): %v", dst, err)
			}
			fi, err := os.Stat(dst)
			if err != nil || fi.Mode().Perm() != 0o644 {
				t.Fatalf("pre-Open %q mode = %v (err=%v), want 0644", filepath.Base(dst), fi.Mode().Perm(), err)
			}
		}
	}
	sCrash, err := Open(ctx, crashDBPath)
	if err != nil {
		t.Fatalf("Open crash-recovery DB %q: %v", crashDBPath, err)
	}
	// Assert immediately after Open() (before any extra writes) that all three pre-existing files are 0600.
	assertPerm0600(crashDBPath)
	assertPerm0600(crashDBPath + "-wal")
	assertPerm0600(crashDBPath + "-shm")
	crashSecret, err := sCrash.EnsureJWTSecret(ctx)
	if err != nil || !bytes.Equal(crashSecret, secret1) {
		t.Fatalf("crash-recovery jwt_secret mismatch: len=%d err=%v", len(crashSecret), err)
	}
	if _, err := sCrash.GetUserByEmail(ctx, "perms@example.com"); err != nil {
		t.Fatalf("crash-recovery user lost: %v", err)
	}
	if err := sCrash.Close(); err != nil {
		t.Fatalf("Close crash-recovery DB: %v", err)
	}

	// 2b. Clean close + reopen with loosened 0644 .db tightens .db and newly created -wal/-shm without truncating data.
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(dbPath, 0o644); err != nil {
			t.Fatalf("loosen chmod %q: %v", dbPath, err)
		}
	}
	s2, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("reopen Open(%q): %v", dbPath, err)
	}
	defer s2.Close()
	secret2, err := s2.EnsureJWTSecret(ctx)
	if err != nil || !bytes.Equal(secret2, secret1) {
		t.Fatalf("reopened jwt_secret mismatch: len=%d err=%v", len(secret2), err)
	}
	if _, err := s2.GetUserByEmail(ctx, "perms@example.com"); err != nil {
		t.Fatalf("reopened user lost: %v", err)
	}
	if _, err := s2.CreateUser(ctx, "perms2@example.com", "hash-2"); err != nil {
		t.Fatalf("CreateUser after reopen: %v", err)
	}
	assertPerm0600(dbPath)
	assertPerm0600(dbPath + "-wal")
	assertPerm0600(dbPath + "-shm")

	// Verify BackupTo still succeeds and restricts backup file mode to 0600.
	backupPath := filepath.Join(dir, "snapshot.db")
	if err := s2.BackupTo(ctx, backupPath); err != nil {
		t.Fatalf("BackupTo: %v", err)
	}
	assertPerm0600(backupPath)

	// 3. Plain filesystem paths containing #, ?, and valid %XX hex sequences must persist non-empty
	// SQLite data at the exact target path with 0600 permissions and zero truncated/decoded sibling files.
	specialDir := t.TempDir()
	specialPath := filepath.Join(specialDir, "server#v1?100%20.db")
	sSpecial, err := Open(ctx, specialPath)
	if err != nil {
		t.Fatalf("Open special path %q: %v", specialPath, err)
	}
	if _, err := sSpecial.CreateUser(ctx, "special@example.com", "hash-s"); err != nil {
		t.Fatalf("CreateUser special path: %v", err)
	}
	if err := sSpecial.Close(); err != nil {
		t.Fatalf("Close special path: %v", err)
	}
	assertPerm0600(specialPath)
	specialInfo, err := os.Stat(specialPath)
	if err != nil || specialInfo.Size() == 0 {
		t.Fatalf("specialPath %q size = %v (err=%v), want > 0 bytes", specialPath, specialInfo, err)
	}
	entries, err := os.ReadDir(specialDir)
	if err != nil {
		t.Fatalf("ReadDir(%q): %v", specialDir, err)
	}
	if len(entries) != 1 || entries[0].Name() != filepath.Base(specialPath) {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("specialDir entries = %v, want only [%q]", names, filepath.Base(specialPath))
	}
	sSpecial2, err := Open(ctx, specialPath)
	if err != nil {
		t.Fatalf("reopen special path %q: %v", specialPath, err)
	}
	if _, err := sSpecial2.GetUserByEmail(ctx, "special@example.com"); err != nil {
		t.Fatalf("reopened special path user missing: %v", err)
	}
	_ = sSpecial2.Close()

	// 4. Memory URI with query parameters must not create a literal file on disk.
	memURI := "file::memory:?cache=shared"
	sMem, err := Open(ctx, memURI)
	if err != nil {
		t.Fatalf("Open(%q): %v", memURI, err)
	}
	defer sMem.Close()
	if _, err := os.Stat(memURI); !os.IsNotExist(err) {
		t.Fatalf("memory URI unexpectedly created literal file %q", memURI)
	}
}
