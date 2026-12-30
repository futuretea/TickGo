package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/futuretea/tickgo/internal/server/auth"
	"github.com/futuretea/tickgo/internal/server/store"
	"github.com/futuretea/tickgo/internal/syncproto"
)

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestHelpAndVersionHaveZeroDBSideEffects(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "should-not-exist.db")
	t.Setenv("TICKGO_DB_PATH", dbPath)

	for _, args := range [][]string{{"--help"}, {"-h"}, {"help"}, {"--version"}, {"version"}} {
		var out, errBuf bytes.Buffer
		if err := run(args, strings.NewReader(""), &out, &errBuf); err != nil {
			t.Fatalf("run(%v) failed: %v", args, err)
		}
		if out.Len() == 0 {
			t.Fatalf("run(%v) produced empty stdout", args)
		}
		if _, err := os.Stat(dbPath); !os.IsNotExist(err) {
			t.Fatalf("run(%v) unexpectedly created DB file", args)
		}
	}
}

func TestParseServeConfigEnvFilePrecedenceAndInvalidBool(t *testing.T) {
	dir := t.TempDir()
	envPath := filepath.Join(dir, "server.env")
	content := strings.Join([]string{
		"# comment line",
		`TICKGO_ADDR="0.0.0.0:9090"`,
		"export TICKGO_DB_PATH='/var/lib/tickgo/custom.db'",
		"TICKGO_ALLOW_REGISTRATION=false",
		"TICKGO_TRUST_PROXY=true",
	}, "\n")
	if err := os.WriteFile(envPath, []byte(content), 0o600); err != nil {
		t.Fatalf("write env file: %v", err)
	}

	// Process env overrides env-file, and CLI flags override both.
	t.Setenv("TICKGO_ADDR", "127.0.0.1:7070")
	var errBuf bytes.Buffer
	cfg, helped, err := parseServeConfig([]string{"--env-file", envPath, "--db", "/tmp/flag.db"}, &errBuf)
	if err != nil || helped {
		t.Fatalf("parseServeConfig failed: err=%v helped=%v", err, helped)
	}
	if cfg.Addr != "127.0.0.1:7070" || cfg.DBPath != "/tmp/flag.db" || cfg.AllowRegistration || !cfg.TrustProxy {
		t.Fatalf("unexpected parsed config: %+v", cfg)
	}

	// Typos in boolean env vars must fail loudly instead of silently enabling open registration.
	t.Setenv("TICKGO_ALLOW_REGISTRATION", "flase")
	if _, _, err := parseServeConfig(nil, &errBuf); err == nil {
		t.Fatal("expected invalid boolean env var to return error")
	}
}

func TestBootstrapAdminUserIdempotentAndPasswordFile(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.Open(ctx, filepath.Join(dir, "boot.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	pwFile := filepath.Join(dir, "admin.pw")
	if err := os.WriteFile(pwFile, []byte("super-secret-pass\n"), 0o600); err != nil {
		t.Fatalf("write pw file: %v", err)
	}

	var logBuf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelInfo}))

	// Half-configured bootstrap fails fast.
	if err := ensureBootstrapUser(ctx, st, serveConfig{AdminEmail: "owner@example.com"}, logger); err == nil {
		t.Fatal("expected error when TICKGO_ADMIN_EMAIL is set without password")
	}

	cfg := serveConfig{AdminEmail: "Owner@Example.com", AdminPasswordFile: pwFile}
	if err := ensureBootstrapUser(ctx, st, cfg, logger); err != nil {
		t.Fatalf("first ensureBootstrapUser failed: %v", err)
	}
	u1, err := st.GetUserByEmail(ctx, "owner@example.com")
	if err != nil {
		t.Fatalf("GetUserByEmail after bootstrap failed: %v", err)
	}
	if !auth.VerifyPassword("super-secret-pass", u1.PasswordHash) {
		t.Fatal("bootstrapped password hash did not verify")
	}

	// Second boot is idempotent and does not alter the stored password hash or leak the password in logs.
	if err := ensureBootstrapUser(ctx, st, cfg, logger); err != nil {
		t.Fatalf("second ensureBootstrapUser failed: %v", err)
	}
	u2, err := st.GetUserByEmail(ctx, "owner@example.com")
	if err != nil || u2.PasswordHash != u1.PasswordHash {
		t.Fatalf("expected second bootstrap to keep existing hash unchanged")
	}
	if strings.Contains(logBuf.String(), "super-secret-pass") {
		t.Fatal("bootstrap logs leaked password")
	}
}

func TestUserCLIWorkflowCreateListResetDelete(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "users.db")

	var out, errBuf bytes.Buffer
	if err := run([]string{"user", "create", "--db", dbPath, "--email", "alice@example.com", "--password-stdin"}, strings.NewReader("initial-pass-123\n"), &out, &errBuf); err != nil {
		t.Fatalf("user create failed: %v", err)
	}
	if !strings.Contains(out.String(), "created user alice@example.com") {
		t.Fatalf("unexpected create output: %q", out.String())
	}

	// Seed an active session so reset-password revocation can be verified end-to-end.
	ctx := context.Background()
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	alice, err := st.GetUserByEmail(ctx, "alice@example.com")
	if err != nil {
		t.Fatalf("GetUserByEmail: %v", err)
	}
	if _, err := st.CreateSession(ctx, alice.ID, "dev-1", "tok-hash-1", time.Now().Add(time.Hour).UnixMilli()); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	_ = st.Close()

	// List as JSON.
	out.Reset()
	if err := run([]string{"user", "list", "--db", dbPath, "--json"}, strings.NewReader(""), &out, &errBuf); err != nil {
		t.Fatalf("user list failed: %v", err)
	}
	var listed []store.UserSummary
	if err := json.Unmarshal(out.Bytes(), &listed); err != nil || len(listed) != 1 || listed[0].ActiveSessionCount != 1 {
		t.Fatalf("unexpected user list JSON: %s (err=%v)", out.String(), err)
	}

	// Reset password via stdin and verify session revocation + new hash.
	out.Reset()
	if err := run([]string{"user", "reset-password", "--db", dbPath, "--email", "alice@example.com", "--password-stdin"}, strings.NewReader("new-strong-pass-456\n"), &out, &errBuf); err != nil {
		t.Fatalf("user reset-password failed: %v", err)
	}
	if !strings.Contains(out.String(), "revoked 1 active session") {
		t.Fatalf("unexpected reset output: %q", out.String())
	}

	st, err = store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	aliceAfter, err := st.GetUserByEmail(ctx, "alice@example.com")
	if err != nil || !auth.VerifyPassword("new-strong-pass-456", aliceAfter.PasswordHash) {
		t.Fatalf("new password did not verify after reset: err=%v", err)
	}
	_ = st.Close()

	// Delete requires --yes.
	if err := run([]string{"user", "delete", "--db", dbPath, "--email", "alice@example.com"}, strings.NewReader(""), &out, &errBuf); err == nil {
		t.Fatal("expected user delete without --yes to fail")
	}
	out.Reset()
	if err := run([]string{"user", "delete", "--db", dbPath, "--email", "alice@example.com", "--yes"}, strings.NewReader(""), &out, &errBuf); err != nil {
		t.Fatalf("user delete --yes failed: %v", err)
	}
	out.Reset()
	if err := run([]string{"user", "list", "--db", dbPath}, strings.NewReader(""), &out, &errBuf); err != nil {
		t.Fatalf("user list after delete failed: %v", err)
	}
	if !strings.Contains(out.String(), "no users found") {
		t.Fatalf("expected empty user list after delete, got %q", out.String())
	}
}

func TestBackupDirAutoNamingAndKeepRotation(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "live.db")
	st, err := store.Open(context.Background(), dbPath)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	_ = st.Close()

	backupDir := filepath.Join(dir, "backups")
	if err := os.MkdirAll(backupDir, 0o700); err != nil {
		t.Fatalf("mkdir backups: %v", err)
	}
	// Pre-populate two older managed backups and one unrelated note file that must NEVER be pruned.
	for _, name := range []string{"tickgo-server-20260101-000001.db", "tickgo-server-20260102-000001.db", "keep-me.txt"} {
		if err := os.WriteFile(filepath.Join(backupDir, name), []byte("placeholder"), 0o600); err != nil {
			t.Fatalf("seed file %s: %v", name, err)
		}
	}

	var out, errBuf bytes.Buffer
	if err := run([]string{"backup", "--db", dbPath, "--dir", backupDir, "--keep", "2"}, strings.NewReader(""), &out, &errBuf); err != nil {
		t.Fatalf("backup --dir --keep failed: %v", err)
	}

	entries, err := os.ReadDir(backupDir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	var managed []string
	var keptUnrelated bool
	for _, e := range entries {
		if e.Name() == "keep-me.txt" {
			keptUnrelated = true
		}
		if managedBackupRe.MatchString(e.Name()) {
			managed = append(managed, e.Name())
		}
	}
	if !keptUnrelated {
		t.Fatal("backup pruning deleted unrelated file")
	}
	if len(managed) != 2 {
		t.Fatalf("expected 2 managed backups after --keep 2, got %v", managed)
	}
	for _, name := range managed {
		if name == "tickgo-server-20260101-000001.db" {
			t.Fatalf("oldest managed backup was not pruned: %v", managed)
		}
	}
}

func TestHealthcheckAddrNormalizationAndProbe(t *testing.T) {
	cases := map[string]string{
		":8080":          "http://127.0.0.1:8080/healthz",
		"0.0.0.0:9090":   "http://127.0.0.1:9090/healthz",
		"[::]:9090":      "http://127.0.0.1:9090/healthz",
		"127.0.0.1:8081": "http://127.0.0.1:8081/healthz",
		"[::1]:8082":     "http://[::1]:8082/healthz",
	}
	for addr, want := range cases {
		got, err := healthcheckURLFromAddr(addr)
		if err != nil || got != want {
			t.Fatalf("healthcheckURLFromAddr(%q) = (%q, %v), want (%q, nil)", addr, got, err, want)
		}
	}

	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(syncproto.HealthResponse{Status: "ok", DB: "ok", Version: "0.1.0"})
	}))
	defer okSrv.Close()

	var out, errBuf bytes.Buffer
	if err := run([]string{"healthcheck", "--url", okSrv.URL + "/healthz"}, strings.NewReader(""), &out, &errBuf); err != nil {
		t.Fatalf("healthcheck on healthy server failed: %v", err)
	}

	badSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(syncproto.HealthResponse{Status: "degraded", DB: "error"})
	}))
	defer badSrv.Close()

	if err := run([]string{"healthcheck", "--url", badSrv.URL + "/healthz"}, strings.NewReader(""), &out, &errBuf); err == nil {
		t.Fatal("expected healthcheck on degraded server to fail")
	}
	if err := run([]string{"healthcheck", okSrv.URL + "/healthz"}, strings.NewReader(""), &out, &errBuf); err == nil {
		t.Fatal("expected healthcheck with stray positional argument to fail")
	}
	_ = io.Discard
}

func TestMissingDBGuardsSameSecondPruningAndEmptySecretFailures(t *testing.T) {
	dir := t.TempDir()
	missingDB := filepath.Join(dir, "missing.db")
	backupDir := filepath.Join(dir, "backups")
	if err := os.MkdirAll(backupDir, 0o700); err != nil {
		t.Fatalf("mkdir backups: %v", err)
	}
	// Seed existing real backup that must NOT be pruned when source DB is missing.
	realBackup := filepath.Join(backupDir, "tickgo-server-20260101-120000.db")
	if err := os.WriteFile(realBackup, []byte("real-backup"), 0o600); err != nil {
		t.Fatalf("seed real backup: %v", err)
	}

	var out, errBuf bytes.Buffer
	if err := run([]string{"backup", "--db", missingDB, "--dir", backupDir, "--keep", "1"}, strings.NewReader(""), &out, &errBuf); err == nil {
		t.Fatal("expected backup on missing DB to fail")
	}
	if _, err := os.Stat(missingDB); !os.IsNotExist(err) {
		t.Fatal("backup on missing DB unexpectedly created empty DB file")
	}
	if _, err := os.Stat(realBackup); err != nil {
		t.Fatalf("backup on missing DB deleted existing real backup: %v", err)
	}

	// Non-create user commands must fail on missing DB without creating an empty DB.
	for _, args := range [][]string{
		{"user", "list", "--db", missingDB},
		{"user", "reset-password", "--db", missingDB, "--email", "a@example.com", "--password", "password123"},
		{"user", "delete", "--db", missingDB, "--email", "a@example.com", "--yes"},
	} {
		if err := run(args, strings.NewReader(""), &out, &errBuf); err == nil {
			t.Fatalf("expected %v on missing DB to fail", args)
		}
		if _, err := os.Stat(missingDB); !os.IsNotExist(err) {
			t.Fatalf("%v unexpectedly created DB file", args)
		}
	}

	// Same-second backup pruning must treat -500 as NEWER than second-precision name (no suffix).
	newerSameSec := filepath.Join(backupDir, "tickgo-server-20260101-120000-500.db")
	if err := os.WriteFile(newerSameSec, []byte("newer"), 0o600); err != nil {
		t.Fatalf("seed same-second backup: %v", err)
	}
	pruned, err := pruneManagedBackups(backupDir, 1)
	if err != nil || pruned != 1 {
		t.Fatalf("pruneManagedBackups(keep=1) = (%d, %v), want (1, nil)", pruned, err)
	}
	if _, err := os.Stat(realBackup); !os.IsNotExist(err) {
		t.Fatal("expected older second-precision backup to be pruned")
	}
	if _, err := os.Stat(newerSameSec); err != nil {
		t.Fatalf("expected newer same-second -500 backup to be preserved: %v", err)
	}

	// Explicit empty --password-stdin must NOT silently fall back to TICKGO_USER_PASSWORD.
	t.Setenv("TICKGO_USER_PASSWORD", "env-fallback-password")
	if _, err := resolveUserPassword("", "", true, strings.NewReader("\n"), makeEnvLookup(nil)); err == nil {
		t.Fatal("expected empty --password-stdin to fail instead of falling back to env var")
	}

	// Explicit empty TICKGO_JWT_SECRET_FILE must fail instead of auto-generating a secret.
	emptySecret := filepath.Join(dir, "empty.secret")
	if err := os.WriteFile(emptySecret, []byte("\n"), 0o600); err != nil {
		t.Fatalf("write empty secret: %v", err)
	}
	st, err := store.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()
	if _, err := resolveJWTSecret(context.Background(), st, serveConfig{JWTSecretFile: emptySecret}); err == nil {
		t.Fatal("expected empty TICKGO_JWT_SECRET_FILE to fail")
	}
}

func TestBuildHTTPServerConfiguresIdleTimeoutAndErrorLog(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo}))
	srv := buildHTTPServer("127.0.0.1:8080", http.NotFoundHandler(), logger)
	if srv.ReadHeaderTimeout != 10*time.Second {
		t.Fatalf("ReadHeaderTimeout = %v, want 10s", srv.ReadHeaderTimeout)
	}
	if srv.IdleTimeout != 60*time.Second {
		t.Fatalf("IdleTimeout = %v, want 60s", srv.IdleTimeout)
	}
	if srv.WriteTimeout != 0 || srv.ReadTimeout != 0 {
		t.Fatalf("expected zero ReadTimeout/WriteTimeout to keep WebSocket connections alive, got read=%v write=%v", srv.ReadTimeout, srv.WriteTimeout)
	}
	if srv.ErrorLog == nil {
		t.Fatal("expected ErrorLog bridged to slog")
	}
	srv.ErrorLog.Print("tls handshake failed")
	if !strings.Contains(buf.String(), "level=ERROR") || !strings.Contains(buf.String(), "tls handshake failed") {
		t.Fatalf("expected bridged ErrorLog entry, got %q", buf.String())
	}
}

func TestParseServeConfigTrustedProxiesValidationAndPrecedence(t *testing.T) {
	// Zero-config local startup keeps 127.0.0.1:8080 + open registration for bun run dev:server.
	var errBuf bytes.Buffer
	defCfg, helped, err := parseServeConfig(nil, &errBuf)
	if err != nil || helped {
		t.Fatalf("parseServeConfig(default) failed: err=%v helped=%v", err, helped)
	}
	if defCfg.Addr != "127.0.0.1:8080" || !defCfg.AllowRegistration || defCfg.TrustProxy || len(defCfg.TrustedProxies) != 0 {
		t.Fatalf("unexpected default local config: %+v", defCfg)
	}

	// Empty TICKGO_TRUSTED_PROXIES="" (e.g., docker-compose default passthrough) means unset.
	t.Setenv("TICKGO_TRUST_PROXY", "true")
	t.Setenv("TICKGO_TRUSTED_PROXIES", "")
	emptyCfg, _, err := parseServeConfig(nil, &errBuf)
	if err != nil {
		t.Fatalf("parseServeConfig(empty TICKGO_TRUSTED_PROXIES) failed: %v", err)
	}
	if !emptyCfg.TrustProxy || len(emptyCfg.TrustedProxies) != 0 {
		t.Fatalf("expected empty TrustedProxies slice, got %+v", emptyCfg)
	}

	// Precedence: env-file < process env < CLI flag.
	dir := t.TempDir()
	envPath := filepath.Join(dir, "proxy.env")
	if err := os.WriteFile(envPath, []byte("TICKGO_TRUST_PROXY=true\nTICKGO_TRUSTED_PROXIES=127.0.0.1\n"), 0o600); err != nil {
		t.Fatalf("write env file: %v", err)
	}
	t.Setenv("TICKGO_TRUSTED_PROXIES", "10.0.0.0/8, 173.245.48.0/20")
	envCfg, _, err := parseServeConfig([]string{"--env-file", envPath}, &errBuf)
	if err != nil {
		t.Fatalf("parseServeConfig(env override) failed: %v", err)
	}
	if len(envCfg.TrustedProxies) != 2 || envCfg.TrustedProxies[0] != "10.0.0.0/8" || envCfg.TrustedProxies[1] != "173.245.48.0/20" {
		t.Fatalf("unexpected env TrustedProxies: %v", envCfg.TrustedProxies)
	}

	flagCfg, _, err := parseServeConfig([]string{"--env-file", envPath, "--trusted-proxies", "127.0.0.1/32,::1/128"}, &errBuf)
	if err != nil {
		t.Fatalf("parseServeConfig(flag override) failed: %v", err)
	}
	if len(flagCfg.TrustedProxies) != 2 || flagCfg.TrustedProxies[0] != "127.0.0.1/32" || flagCfg.TrustedProxies[1] != "::1/128" {
		t.Fatalf("unexpected flag TrustedProxies: %v", flagCfg.TrustedProxies)
	}

	// Invalid CIDRs, zoned IPv6, and empty CSV segments fail fast.
	for _, bad := range []string{"10.0.0.1/99", "not-a-cidr", "2001:db8::1%eth0", "127.0.0.1,"} {
		t.Setenv("TICKGO_TRUSTED_PROXIES", bad)
		if _, _, err := parseServeConfig(nil, &errBuf); err == nil {
			t.Errorf("expected parseServeConfig to reject invalid TICKGO_TRUSTED_PROXIES=%q", bad)
		}
	}
}

func TestServeStartupLogsTrustedProxiesPolicyAndWarnings(t *testing.T) {
	// 1. TrustProxy=true with empty TrustedProxies logs trusted_proxies=default_private.
	if got := trustedProxiesPolicy(serveConfig{TrustProxy: true}); got != "default_private" {
		t.Fatalf("trustedProxiesPolicy(default) = %q, want default_private", got)
	}
	// 2. TrustProxy=true with explicit proxies logs canonical CIDRs.
	if got := trustedProxiesPolicy(serveConfig{TrustProxy: true, TrustedProxies: []string{"127.0.0.1", "173.245.48.0/20"}}); got != "127.0.0.1/32,173.245.48.0/20" {
		t.Fatalf("trustedProxiesPolicy(explicit) = %q, want 127.0.0.1/32,173.245.48.0/20", got)
	}
	// 3. TrustProxy=false logs trusted_proxies=disabled AND emits WARN when TrustedProxies is set.
	if got := trustedProxiesPolicy(serveConfig{TrustProxy: false, TrustedProxies: []string{"127.0.0.1"}}); got != "disabled" {
		t.Fatalf("trustedProxiesPolicy(disabled) = %q, want disabled", got)
	}

	var warnBuf bytes.Buffer
	warnLogger := slog.New(slog.NewTextHandler(&warnBuf, &slog.HandlerOptions{Level: slog.LevelInfo}))
	logServeWarnings(warnLogger, serveConfig{
		Addr:           "127.0.0.1:8080",
		TrustProxy:     false,
		TrustedProxies: []string{"127.0.0.1"},
	})
	if !strings.Contains(warnBuf.String(), "level=WARN") || !strings.Contains(warnBuf.String(), "TICKGO_TRUSTED_PROXIES") {
		t.Fatalf("expected WARN when TICKGO_TRUSTED_PROXIES set with TrustProxy=false, got:\n%s", warnBuf.String())
	}

	// 4. End-to-end startup Info log via serveHTTP on ephemeral port includes trusted_proxies field.
	var infoBuf syncBuffer
	infoLogger := slog.New(slog.NewTextHandler(&infoBuf, &slog.HandlerOptions{Level: slog.LevelInfo}))
	st, err := store.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()
	secret, err := st.EnsureJWTSecret(context.Background())
	if err != nil {
		t.Fatalf("EnsureJWTSecret: %v", err)
	}
	cfg := serveConfig{
		Addr:       "127.0.0.1:0",
		DBPath:     ":memory:",
		TrustProxy: true,
	}
	handler, err := buildAPIServer(st, cfg, secret, infoLogger)
	if err != nil {
		t.Fatalf("buildAPIServer: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- serveHTTP(ctx, cfg, handler, infoLogger, io.Discard)
	}()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && !strings.Contains(infoBuf.String(), "tickgo-server listening") {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("serveHTTP returned error: %v", err)
	}
	if !strings.Contains(infoBuf.String(), "trusted_proxies=default_private") {
		t.Fatalf("expected startup Info log to include trusted_proxies=default_private, got:\n%s", infoBuf.String())
	}
}
