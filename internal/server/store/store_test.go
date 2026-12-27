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
