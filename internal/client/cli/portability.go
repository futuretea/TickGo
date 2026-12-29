package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/futuretea/tickgo/internal/client/store"
)

type exportSummary struct {
	Version       int    `json:"version"`
	ExportedAtMs  int64  `json:"exportedAtMs"`
	OutputPath    string `json:"outputPath"`
	ListsCount    int    `json:"listsCount"`
	TagsCount     int    `json:"tagsCount"`
	TasksCount    int    `json:"tasksCount"`
	SubtasksCount int    `json:"subtasksCount"`
	TaskTagsCount int    `json:"taskTagsCount"`
	FocusCount    int    `json:"focusCount"`
}

func cmdExport(ctx context.Context, g globalOpts, args []string, env Env) error {
	fs := newFlagSet("export")
	outPath := fs.String("out", "", "write backup JSON to file path instead of stdout")
	force := fs.Bool("force", false, "overwrite existing --out file")
	asJSON := fs.Bool("json", false, "output JSON summary when --out is set")
	if err := parseFlags(fs, args, map[string]bool{"--out": true}, env.Stdout); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return &cliError{exitCode: exitUsage, code: "usage_error", message: "export accepts flags only, not positional arguments"}
	}
	st, _, err := openReadOnlyDB(ctx, g, env)
	if err != nil {
		return err
	}
	defer st.Close()

	res, err := st.ExportSnapshot(ctx, cliVersion)
	if err != nil {
		return err
	}
	if *outPath == "" {
		_, err = env.Stdout.Write([]byte(res.JSON))
		return err
	}
	if err := writeBackupFile(*outPath, []byte(res.JSON), *force); err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(env.Stdout, exportSummary{
			Version:       res.Version,
			ExportedAtMs:  res.ExportedAtMs,
			OutputPath:    *outPath,
			ListsCount:    res.ListsCount,
			TagsCount:     res.TagsCount,
			TasksCount:    res.TasksCount,
			SubtasksCount: res.SubtasksCount,
			TaskTagsCount: res.TaskTagsCount,
			FocusCount:    res.FocusCount,
		})
	}
	_, _ = fmt.Fprintf(env.Stdout, "Exported snapshot v%d to %s (lists=%d, tags=%d, tasks=%d, subtasks=%d, focus=%d)\n",
		res.Version, *outPath, res.ListsCount, res.TagsCount, res.TasksCount, res.SubtasksCount, res.FocusCount)
	return nil
}

func writeBackupFile(path string, data []byte, force bool) error {
	dir := filepath.Dir(path)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	flags := os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	if !force {
		flags = os.O_CREATE | os.O_WRONLY | os.O_EXCL
	}
	f, err := os.OpenFile(path, flags, 0o600)
	if err != nil {
		if os.IsExist(err) {
			return &cliError{
				exitCode: exitConflict,
				code:     "file_exists",
				message:  fmt.Sprintf("output file already exists: %s", path),
				hint:     "Choose a new path or pass --force to overwrite.",
			}
		}
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

func cmdImport(ctx context.Context, g globalOpts, args []string, env Env) error {
	fs := newFlagSet("import")
	filePath := fs.String("file", "", "path to backup JSON file")
	fromStdin := fs.Bool("stdin", false, "read backup JSON from stdin")
	overwrite := fs.Bool("overwrite", false, "overwrite existing local records with matching IDs")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := parseFlags(fs, args, map[string]bool{"--file": true}, env.Stdout); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return &cliError{exitCode: exitUsage, code: "usage_error", message: "import accepts flags only, not positional arguments"}
	}
	if (*filePath == "" && !*fromStdin) || (*filePath != "" && *fromStdin) {
		return &cliError{exitCode: exitUsage, code: "usage_error", message: "specify exactly one of --file <path> or --stdin"}
	}
	raw, err := readSnapshotInput(*filePath, *fromStdin, env.Stdin)
	if err != nil {
		return err
	}
	// Validate snapshot before opening/creating SQLite so bad inputs have zero filesystem side effects.
	if _, err := store.ParseAndValidateSnapshot(raw); err != nil {
		return err
	}
	mode := store.ImportConflictSkip
	if *overwrite {
		mode = store.ImportConflictOverwrite
	}
	st, _, err := openWritableDB(ctx, g, env)
	if err != nil {
		return err
	}
	defer st.Close()

	res, err := st.ImportSnapshot(ctx, raw, mode)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(env.Stdout, res)
	}
	_, _ = fmt.Fprintf(env.Stdout, "Imported snapshot (mode=%s): tasks=%d (skipped %d), lists=%d (skipped %d), tags=%d (skipped %d), subtasks=%d, focus=%d\n",
		res.Mode, res.TasksImported, res.TasksSkipped, res.ListsImported, res.ListsSkipped, res.TagsImported, res.TagsSkipped, res.SubtasksImported, res.FocusImported)
	return nil
}

func readSnapshotInput(filePath string, fromStdin bool, stdin interface{ Read([]byte) (int, error) }) ([]byte, error) {
	if fromStdin {
		return readBoundedReader(stdin, store.MaxImportSnapshotBytes)
	}
	f, err := os.Open(filePath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, &cliError{exitCode: exitNotFound, code: "file_not_found", message: fmt.Sprintf("backup file not found: %s", filePath)}
		}
		return nil, err
	}
	defer f.Close()
	return readBoundedReader(f, store.MaxImportSnapshotBytes)
}
