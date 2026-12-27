package store

import (
	"context"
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
