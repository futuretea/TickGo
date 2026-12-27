package store

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	defaultProdAppDir = "TickGo"
	defaultDevAppDir  = "TickGo Dev"
	defaultDBFileName = "tickgo.db"
)

// DBPathOptions configures deterministic local SQLite path resolution.
type DBPathOptions struct {
	DBFlag        string
	DataDirFlag   string
	DevFlag       bool
	EnvDB         string
	EnvDataDir    string
	UserConfigDir string
}

// ResolvedDBPath describes the resolved local SQLite path without creating files.
type ResolvedDBPath struct {
	Path            string `json:"path"`
	Source          string `json:"source"`
	Exists          bool   `json:"exists"`
	DevDBPath       string `json:"devDbPath,omitempty"`
	DevDBExistsHint bool   `json:"devDbExistsHint"`
}

// ResolveDBPath resolves the local TickGo SQLite path without mutating the filesystem.
// Precedence: explicit CLI flags (mutually exclusive) > TICKGO_DB > TICKGO_DATA_DIR > default prod path.
func ResolveDBPath(opts DBPathOptions) (ResolvedDBPath, error) {
	dbFlag := strings.TrimSpace(opts.DBFlag)
	dataDirFlag := strings.TrimSpace(opts.DataDirFlag)
	flagCount := 0
	if dbFlag != "" {
		flagCount++
	}
	if dataDirFlag != "" {
		flagCount++
	}
	if opts.DevFlag {
		flagCount++
	}
	if flagCount > 1 {
		return ResolvedDBPath{}, fmt.Errorf("--db, --data-dir, and --dev are mutually exclusive")
	}

	cfgDir := strings.TrimSpace(opts.UserConfigDir)
	if cfgDir == "" {
		var err error
		cfgDir, err = os.UserConfigDir()
		if err != nil {
			return ResolvedDBPath{}, fmt.Errorf("resolve user config dir: %w", err)
		}
	}

	devPath := filepath.Join(cfgDir, defaultDevAppDir, defaultDBFileName)
	devExists := regularFileExists(devPath)
	path, source := selectDBPath(dbFlag, dataDirFlag, opts.DevFlag, strings.TrimSpace(opts.EnvDB), strings.TrimSpace(opts.EnvDataDir), cfgDir, devPath)
	exists := regularFileExists(path)

	res := ResolvedDBPath{
		Path:            path,
		Source:          source,
		Exists:          exists,
		DevDBExistsHint: source == "default" && !exists && devExists,
	}
	if devExists {
		res.DevDBPath = devPath
	}
	return res, nil
}

func selectDBPath(dbFlag, dataDirFlag string, devFlag bool, envDB, envDataDir, cfgDir, devPath string) (string, string) {
	switch {
	case dbFlag != "":
		return dbFlag, "flag:db"
	case dataDirFlag != "":
		return filepath.Join(dataDirFlag, defaultDBFileName), "flag:data-dir"
	case devFlag:
		return devPath, "flag:dev"
	case envDB != "":
		return envDB, "env:TICKGO_DB"
	case envDataDir != "":
		return filepath.Join(envDataDir, defaultDBFileName), "env:TICKGO_DATA_DIR"
	default:
		return filepath.Join(cfgDir, defaultProdAppDir, defaultDBFileName), "default"
	}
}

func regularFileExists(path string) bool {
	if path == "" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
