package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/futuretea/tickgo/internal/client/store"
)

func TestCLIExportAndImportRoundTrip(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	srcDB := filepath.Join(tmp, "src.db")
	dstDB := filepath.Join(tmp, "dst.db")
	backupFile := filepath.Join(tmp, "backup.json")

	// Seed srcDB via CLI add.
	var out, errOut bytes.Buffer
	code := Run(ctx, []string{"--db", srcDB, "add", "备份测试任务 !高 #备份"}, Env{
		Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errOut,
	})
	if code != exitOK {
		t.Fatalf("cli add failed (code=%d): %s", code, errOut.String())
	}

	// Export to file.
	out.Reset()
	errOut.Reset()
	code = Run(ctx, []string{"--db", srcDB, "export", "--out", backupFile, "--json"}, Env{
		Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errOut,
	})
	if code != exitOK {
		t.Fatalf("cli export --out failed (code=%d): %s", code, errOut.String())
	}
	var sum exportSummary
	if err := json.Unmarshal(out.Bytes(), &sum); err != nil || sum.TasksCount != 1 || sum.TagsCount != 1 {
		t.Fatalf("unexpected export summary: (%+v, %v)", sum, err)
	}

	// Refuses overwriting existing file without --force.
	out.Reset()
	errOut.Reset()
	code = Run(ctx, []string{"--db", srcDB, "export", "--out", backupFile}, Env{
		Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errOut,
	})
	if code != exitConflict {
		t.Fatalf("expected exitConflict when overwriting without --force, got %d (%s)", code, errOut.String())
	}

	// Export to stdout and pipe into dstDB via import --stdin.
	out.Reset()
	errOut.Reset()
	code = Run(ctx, []string{"--db", srcDB, "export"}, Env{
		Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errOut,
	})
	if code != exitOK {
		t.Fatalf("cli export stdout failed (code=%d): %s", code, errOut.String())
	}
	exportedJSON := out.String()

	var impOut, impErr bytes.Buffer
	code = Run(ctx, []string{"--db", dstDB, "import", "--stdin", "--json"}, Env{
		Stdin: strings.NewReader(exportedJSON), Stdout: &impOut, Stderr: &impErr,
	})
	if code != exitOK {
		t.Fatalf("cli import --stdin failed (code=%d): %s", code, impErr.String())
	}
	var impRes store.ImportResult
	if err := json.Unmarshal(impOut.Bytes(), &impRes); err != nil || impRes.TasksImported != 1 || impRes.TagsImported != 1 {
		t.Fatalf("unexpected import result: (%+v, %v)", impRes, err)
	}

	// Corrupt JSON returns exitUsage and does NOT create a new DB file on disk.
	nonexistentDB := filepath.Join(tmp, "never-created.db")
	impOut.Reset()
	impErr.Reset()
	code = Run(ctx, []string{"--db", nonexistentDB, "import", "--stdin", "--json"}, Env{
		Stdin: strings.NewReader("{bad json"), Stdout: &impOut, Stderr: &impErr,
	})
	if code != exitUsage || !strings.Contains(impErr.String(), "invalid_snapshot") {
		t.Fatalf("expected invalid_snapshot usage error, got code=%d stderr=%s", code, impErr.String())
	}
	if _, statErr := os.Stat(nonexistentDB); !os.IsNotExist(statErr) {
		t.Fatalf("expected invalid import not to create DB file, statErr=%v", statErr)
	}

	// Extra positional arg is rejected.
	impOut.Reset()
	impErr.Reset()
	code = Run(ctx, []string{"--db", dstDB, "import", "--stdin", "extra-arg"}, Env{
		Stdin: strings.NewReader(exportedJSON), Stdout: &impOut, Stderr: &impErr,
	})
	if code != exitUsage {
		t.Fatalf("expected exitUsage on extra positional arg, got %d", code)
	}
}
