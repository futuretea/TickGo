package cli

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveDBPathPrecedenceAndHints(t *testing.T) {
	cfgDir := t.TempDir()
	devDir := filepath.Join(cfgDir, "TickGo Dev")
	if err := os.MkdirAll(devDir, 0o755); err != nil {
		t.Fatal(err)
	}
	devDB := filepath.Join(devDir, "tickgo.db")
	if err := os.WriteFile(devDB, []byte("stub"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Default production path does not exist, so DevDBExistsHint should be true.
	res, err := ResolveDBPath(DBPathOptions{UserConfigDir: cfgDir})
	if err != nil {
		t.Fatalf("ResolveDBPath default failed: %v", err)
	}
	wantProd := filepath.Join(cfgDir, "TickGo", "tickgo.db")
	if res.Path != wantProd || res.Exists || !res.DevDBExistsHint || res.DevDBPath != devDB {
		t.Fatalf("unexpected default resolution: %+v", res)
	}

	// Explicit --dev flag MUST beat TICKGO_DATA_DIR environment variable.
	resDev, err := ResolveDBPath(DBPathOptions{
		DevFlag:       true,
		EnvDataDir:    filepath.Join(cfgDir, "env-dir"),
		UserConfigDir: cfgDir,
	})
	if err != nil {
		t.Fatalf("ResolveDBPath --dev failed: %v", err)
	}
	if resDev.Path != devDB || !resDev.Exists || resDev.Source != "flag:dev" {
		t.Fatalf("expected --dev to beat TICKGO_DATA_DIR, got %+v", resDev)
	}

	// Conflicting CLI flags must fail fast.
	if _, err := ResolveDBPath(DBPathOptions{DBFlag: "/a.db", DevFlag: true, UserConfigDir: cfgDir}); err == nil {
		t.Fatal("expected error when combining --db and --dev")
	}
	if _, err := ResolveDBPath(DBPathOptions{DataDirFlag: "/a", DevFlag: true, UserConfigDir: cfgDir}); err == nil {
		t.Fatal("expected error when combining --data-dir and --dev")
	}

	// Env fallback: TICKGO_DB > TICKGO_DATA_DIR.
	resEnv, err := ResolveDBPath(DBPathOptions{
		EnvDB:         filepath.Join(cfgDir, "explicit.db"),
		EnvDataDir:    filepath.Join(cfgDir, "ignored-dir"),
		UserConfigDir: cfgDir,
	})
	if err != nil || resEnv.Path != filepath.Join(cfgDir, "explicit.db") || resEnv.Source != "env:TICKGO_DB" {
		t.Fatalf("expected TICKGO_DB precedence, got (%+v, %v)", resEnv, err)
	}
}
