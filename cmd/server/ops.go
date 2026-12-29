package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/futuretea/tickgo/internal/server/store"
	"github.com/futuretea/tickgo/internal/syncproto"
)

var managedBackupRe = regexp.MustCompile(`^tickgo-server-\d{8}-\d{6}(?:-\d{3})?\.db$`)

func runBackup(args []string, stdout, stderr io.Writer) error {
	lookup, err := buildLookupFromArgs(args)
	if err != nil {
		return err
	}
	fs := flag.NewFlagSet("backup", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dbPathFlag := fs.String("db", envOrDefault(lookup, "TICKGO_DB_PATH", defaultDBPath), "source server SQLite database path")
	outFlag := fs.String("out", "", "exact destination backup SQLite file path (must not exist)")
	dirFlag := fs.String("dir", "", "backup directory for auto-timestamped snapshots (supports --keep rotation)")
	keepFlag := fs.Int("keep", 0, "when using --dir, keep only the newest N managed backups (0 disables pruning)")
	_ = fs.String("env-file", "", "optional KEY=VALUE file loaded as fallback defaults")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected positional arguments: %s", strings.Join(fs.Args(), " "))
	}

	destPath, err := resolveBackupDestination(*outFlag, *dirFlag, *keepFlag, time.Now().UTC())
	if err != nil {
		return err
	}
	if err := requireExistingDB(*dbPathFlag); err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	st, err := store.Open(ctx, *dbPathFlag)
	if err != nil {
		return err
	}
	defer st.Close()

	if err := st.BackupTo(ctx, destPath); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "wrote consistent SQLite backup to %s\n", destPath)

	if *dirFlag != "" && *keepFlag > 0 {
		pruned, err := pruneManagedBackups(*dirFlag, *keepFlag)
		if err != nil {
			return err
		}
		if pruned > 0 {
			fmt.Fprintf(stdout, "pruned %d old backup(s) from %s (kept newest %d)\n", pruned, *dirFlag, *keepFlag)
		}
	}
	return nil
}

func resolveBackupDestination(outPath, dirPath string, keep int, now time.Time) (string, error) {
	if keep < 0 {
		return "", errors.New("--keep must be >= 0")
	}
	if outPath != "" && dirPath != "" {
		return "", errors.New("specify only one of --out or --dir")
	}
	if outPath == "" && dirPath == "" {
		return "", errors.New("either --out <file> or --dir <directory> is required")
	}
	if outPath != "" {
		if keep > 0 {
			return "", errors.New("--keep can only be used together with --dir")
		}
		return outPath, nil
	}

	base := fmt.Sprintf("tickgo-server-%s.db", now.Format("20060102-150405"))
	candidate := filepath.Join(dirPath, base)
	if _, err := os.Stat(candidate); err == nil {
		base = fmt.Sprintf("tickgo-server-%s-%03d.db", now.Format("20060102-150405"), now.Nanosecond()/1e6)
		candidate = filepath.Join(dirPath, base)
	}
	return candidate, nil
}

func backupSortKey(name string) string {
	stem := strings.TrimSuffix(name, ".db")
	// Normalize second-precision names ("tickgo-server-YYYYMMDD-HHMMSS") so they sort
	// earlier than same-second millisecond-precision names ("...-NNN").
	if len(stem) == len("tickgo-server-20060102-150405") {
		return stem + "-000"
	}
	return stem
}

func pruneManagedBackups(dirPath string, keep int) (int, error) {
	entries, err := os.ReadDir(dirPath)
	if err != nil {
		return 0, fmt.Errorf("read backup directory %q: %w", dirPath, err)
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if managedBackupRe.MatchString(e.Name()) {
			names = append(names, e.Name())
		}
	}
	if len(names) <= keep {
		return 0, nil
	}
	sort.Slice(names, func(i, j int) bool {
		ki, kj := backupSortKey(names[i]), backupSortKey(names[j])
		if ki != kj {
			return ki < kj
		}
		return len(names[i]) < len(names[j])
	})
	toDelete := names[:len(names)-keep]
	pruned := 0
	for _, name := range toDelete {
		if err := os.Remove(filepath.Join(dirPath, name)); err != nil {
			return pruned, fmt.Errorf("remove old backup %q: %w", name, err)
		}
		pruned++
	}
	return pruned, nil
}

func runHealthcheck(args []string, stdout, stderr io.Writer) error {
	lookup, err := buildLookupFromArgs(args)
	if err != nil {
		return err
	}
	fs := flag.NewFlagSet("healthcheck", flag.ContinueOnError)
	fs.SetOutput(stderr)
	addrFlag := fs.String("addr", envOrDefault(lookup, "TICKGO_ADDR", defaultAddr), "server listen address to probe")
	urlFlag := fs.String("url", "", "explicit health endpoint URL (overrides --addr)")
	timeoutFlag := fs.Duration("timeout", 4*time.Second, "HTTP probe timeout")
	_ = fs.String("env-file", "", "optional KEY=VALUE file loaded as fallback defaults")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected positional arguments: %s", strings.Join(fs.Args(), " "))
	}

	targetURL := strings.TrimSpace(*urlFlag)
	if targetURL == "" {
		targetURL, err = healthcheckURLFromAddr(*addrFlag)
		if err != nil {
			return err
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), *timeoutFlag)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return fmt.Errorf("build healthcheck request: %w", err)
	}
	resp, err := (&http.Client{Timeout: *timeoutFlag}).Do(req)
	if err != nil {
		return fmt.Errorf("probe %s: %w", targetURL, err)
	}
	defer resp.Body.Close()

	var health syncproto.HealthResponse
	_ = json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&health)
	if resp.StatusCode != http.StatusOK || health.Status != "ok" || health.DB != "ok" {
		return fmt.Errorf("unhealthy response from %s (http=%d, status=%q, db=%q)", targetURL, resp.StatusCode, health.Status, health.DB)
	}
	fmt.Fprintf(stdout, "ok (%s v%s)\n", targetURL, health.Version)
	return nil
}

func healthcheckURLFromAddr(addr string) (string, error) {
	trimmed := strings.TrimSpace(addr)
	if trimmed == "" {
		return "", errors.New("listen address cannot be empty")
	}
	host, port, err := net.SplitHostPort(trimmed)
	if err != nil {
		return "", fmt.Errorf("invalid address %q: %w", addr, err)
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	return fmt.Sprintf("http://%s/healthz", net.JoinHostPort(host, port)), nil
}
