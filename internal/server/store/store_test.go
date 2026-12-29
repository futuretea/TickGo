package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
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
