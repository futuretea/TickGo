package service

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestInspectAndInstallCLISymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink permissions differ on windows")
	}
	tmp := t.TempDir()
	homeDir := filepath.Join(tmp, "home")
	cfgDir := filepath.Join(homeDir, "Library", "Application Support")
	resDir := filepath.Join(tmp, "TickGo.app", "Contents", "Resources")
	macOSDir := filepath.Join(tmp, "TickGo.app", "Contents", "MacOS")
	if err := os.MkdirAll(resDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(macOSDir, 0o755); err != nil {
		t.Fatal(err)
	}
	guiExe := filepath.Join(macOSDir, "TickGo")
	if err := os.WriteFile(guiExe, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	bundledCLI := filepath.Join(resDir, "tickgo")
	if err := os.WriteFile(bundledCLI, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	env := integrationEnv{
		goos:          "darwin",
		homeDir:       homeDir,
		userConfigDir: cfgDir,
		resourcesDir:  resDir,
		exePath:       guiExe,
		isDev:         false,
		pathEnv:       "/usr/bin:/bin",
		dbPath:        filepath.Join(cfgDir, "TickGo", "tickgo.db"),
	}

	st, err := inspectAgentIntegration(env)
	if err != nil {
		t.Fatalf("inspectAgentIntegration: %v", err)
	}
	if !st.Supported || !st.CLIAvailable || st.CLISource != "bundled" {
		t.Fatalf("expected bundled CLI available, got %+v", st)
	}
	if st.BundledCLIPath != bundledCLI || st.MCPCommand != bundledCLI {
		t.Fatalf("expected MCPCommand=%q, got %q", bundledCLI, st.MCPCommand)
	}
	if st.LinkStatus != "missing" || st.LinkInPath {
		t.Fatalf("expected missing link not in PATH, got status=%q inPath=%v", st.LinkStatus, st.LinkInPath)
	}
	if !strings.Contains(st.PathExportHint, ".local/bin") {
		t.Fatalf("expected PATH export hint, got %q", st.PathExportHint)
	}

	var parsed struct {
		MCPServers map[string]struct {
			Command string   `json:"command"`
			Args    []string `json:"args"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(st.MCPConfigJSON), &parsed); err != nil {
		t.Fatalf("invalid MCPConfigJSON: %v", err)
	}
	if got := parsed.MCPServers["tickgo"]; got.Command != bundledCLI || len(got.Args) != 1 || got.Args[0] != "mcp" {
		t.Fatalf("unexpected MCP config: %+v", got)
	}

	after, err := installCLISymlink(env)
	if err != nil {
		t.Fatalf("installCLISymlink: %v", err)
	}
	if after.LinkStatus != "installed" {
		t.Fatalf("expected link installed after installCLISymlink, got %+v", after)
	}
	target, err := os.Readlink(after.LinkPath)
	if err != nil || target != bundledCLI {
		t.Fatalf("expected symlink -> %q, got %q (err=%v)", bundledCLI, target, err)
	}

	// Refuses to overwrite an existing regular file at ~/.local/bin/tickgo.
	if err := os.Remove(after.LinkPath); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(after.LinkPath, []byte("custom binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	conflict, err := inspectAgentIntegration(env)
	if err != nil || conflict.LinkStatus != "conflict" {
		t.Fatalf("expected conflict status for regular file, got %+v (err=%v)", conflict, err)
	}
	if _, err := installCLISymlink(env); err == nil || !strings.Contains(err.Error(), "non-symlink") {
		t.Fatalf("expected refusal to overwrite non-symlink file, got %v", err)
	}
}

func TestDetectLocalCLISkipsRunningGUIExecutableAndSupportsDevAndLinux(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("executable bits differ on windows")
	}
	tmp := t.TempDir()

	// macOS case-insensitive APFS regression: missing Resources/tickgo must NEVER resolve Contents/MacOS/TickGo.
	macOSDir := filepath.Join(tmp, "TickGo.app", "Contents", "MacOS")
	resDir := filepath.Join(tmp, "TickGo.app", "Contents", "Resources")
	if err := os.MkdirAll(macOSDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(resDir, 0o755); err != nil {
		t.Fatal(err)
	}
	guiExe := filepath.Join(macOSDir, "TickGo")
	if err := os.WriteFile(guiExe, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got, src := detectLocalCLI(integrationEnv{
		goos:         "darwin",
		resourcesDir: resDir,
		exePath:      guiExe,
		isDev:        false,
	}); got != "" || src != "missing" {
		t.Fatalf("expected missing CLI when Resources/tickgo absent, got path=%q src=%q", got, src)
	}

	// Dev mode (`mygo dev` where IsDev=true) discovers build/tickgo even inside a dev .app bundle.
	workDir := filepath.Join(tmp, "repo")
	devBin := filepath.Join(workDir, "build", "tickgo")
	if err := os.MkdirAll(filepath.Dir(devBin), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(devBin, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got, src := detectLocalCLI(integrationEnv{
		goos:         "darwin",
		resourcesDir: resDir,
		exePath:      guiExe,
		workingDir:   workDir,
		isDev:        true,
	}); got != devBin || src != "dev_build" {
		t.Fatalf("expected dev_build=%q, got path=%q src=%q", devBin, got, src)
	}

	// Linux layout: GUI executable is `tickgo` in the same dir as resources; companion CLI is `tickgo-cli`.
	linuxDir := filepath.Join(tmp, "linux-app")
	if err := os.MkdirAll(linuxDir, 0o755); err != nil {
		t.Fatal(err)
	}
	linuxGUI := filepath.Join(linuxDir, "tickgo")
	if err := os.WriteFile(linuxGUI, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got, src := detectLocalCLI(integrationEnv{
		goos:         "linux",
		resourcesDir: linuxDir,
		exePath:      linuxGUI,
		lookPath:     func(string) (string, error) { return linuxGUI, nil },
	}); got != "" || src != "missing" {
		t.Fatalf("must not treat Linux GUI binary as CLI, got path=%q src=%q", got, src)
	}
	linuxCLI := filepath.Join(linuxDir, "tickgo-cli")
	if err := os.WriteFile(linuxCLI, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got, src := detectLocalCLI(integrationEnv{
		goos:         "linux",
		resourcesDir: linuxDir,
		exePath:      linuxGUI,
	}); got != linuxCLI || src != "bundled" {
		t.Fatalf("expected bundled Linux tickgo-cli=%q, got path=%q src=%q", linuxCLI, got, src)
	}
}

func TestBuildMCPArgsForDBProfiles(t *testing.T) {
	cfgDir := filepath.Join(t.TempDir(), "cfg")
	if got := buildMCPArgsForDB(filepath.Join(cfgDir, "TickGo", "tickgo.db"), cfgDir, false); strings.Join(got, " ") != "mcp" {
		t.Fatalf("prod db args: got %v, want [mcp]", got)
	}
	if got := buildMCPArgsForDB(filepath.Join(cfgDir, "TickGo Dev", "tickgo.db"), cfgDir, true); strings.Join(got, " ") != "--dev mcp --read-only" {
		t.Fatalf("dev db args: got %v, want [--dev mcp --read-only]", got)
	}
	customDir := filepath.Join(cfgDir, "custom-instance")
	got := buildMCPArgsForDB(filepath.Join(customDir, "tickgo.db"), cfgDir, false)
	if len(got) != 3 || got[0] != "--data-dir" || got[1] != customDir || got[2] != "mcp" {
		t.Fatalf("custom TICKGO_DATA_DIR args: got %v, want [--data-dir %s mcp]", got, customDir)
	}
}

func TestInstallAgentSkillLifecycleAndNestedGuards(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink guard tested on unix")
	}
	tmp := t.TempDir()
	homeDir := filepath.Join(tmp, "home")
	cfgDir := filepath.Join(homeDir, "Library", "Application Support")
	env := integrationEnv{
		goos:          "darwin",
		homeDir:       homeDir,
		userConfigDir: cfgDir,
		isDev:         true,
		dbPath:        filepath.Join(cfgDir, "TickGo Dev", "tickgo.db"),
	}

	initial, err := inspectAgentIntegration(env)
	if err != nil {
		t.Fatalf("inspectAgentIntegration: %v", err)
	}
	if !strings.Contains(initial.MCPConfigJSON, `"--dev"`) || !strings.Contains(initial.MCPReadOnlyJSON, `"--read-only"`) {
		t.Fatalf("expected --dev and --read-only in dev MCP configs: rw=%s ro=%s", initial.MCPConfigJSON, initial.MCPReadOnlyJSON)
	}
	if len(initial.Skills) != 3 {
		t.Fatalf("expected 3 skill targets, got %d", len(initial.Skills))
	}

	// Reject unknown target IDs (path traversal guard).
	if _, err := installAgentSkill(env, "../evil"); err == nil {
		t.Fatalf("expected unknown skill target error")
	}

	// Install into "agents".
	after, err := installAgentSkill(env, "agents")
	if err != nil {
		t.Fatalf("installAgentSkill(agents): %v", err)
	}
	if after.Skills[0].Status != "installed" {
		t.Fatalf("expected agents skill installed, got %+v", after.Skills[0])
	}
	mainPath := filepath.Join(after.Skills[0].Path, skillMainFile)
	refPath := filepath.Join(after.Skills[0].Path, filepath.FromSlash(skillRefFile))
	if _, err := os.Stat(mainPath); err != nil {
		t.Fatalf("missing installed SKILL.md: %v", err)
	}
	if _, err := os.Stat(refPath); err != nil {
		t.Fatalf("missing installed reference doc: %v", err)
	}

	// Tamper SKILL.md -> detected as outdated -> re-install restores installed state.
	if err := os.WriteFile(mainPath, []byte("stale skill"), 0o644); err != nil {
		t.Fatal(err)
	}
	stale, err := inspectAgentIntegration(env)
	if err != nil || stale.Skills[0].Status != "outdated" {
		t.Fatalf("expected outdated skill status, got %+v (err=%v)", stale.Skills[0], err)
	}
	updated, err := installAgentSkill(env, "agents")
	if err != nil || updated.Skills[0].Status != "installed" {
		t.Fatalf("expected updated skill status installed, got %+v (err=%v)", updated.Skills[0], err)
	}

	// Nested symlink inside targetDir (e.g. Stow-folded references/ symlink) is detected and blocked.
	claudeTarget := filepath.Join(homeDir, ".claude", "skills", "tickgo")
	externalRefs := filepath.Join(tmp, "external-refs")
	if err := os.MkdirAll(claudeTarget, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(externalRefs, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(externalRefs, filepath.Join(claudeTarget, "references")); err != nil {
		t.Fatal(err)
	}
	withNestedLink, err := inspectAgentIntegration(env)
	if err != nil || withNestedLink.Skills[1].Status != "symlink" {
		t.Fatalf("expected claude nested symlink status, got %+v (err=%v)", withNestedLink.Skills[1], err)
	}
	if _, err := installAgentSkill(env, "claude"); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("expected refusal on nested symlink, got %v", err)
	}

	// Non-directory file at targetDir is reported as conflict and refused cleanly.
	geminiParent := filepath.Join(homeDir, ".gemini", "config", "skills")
	if err := os.MkdirAll(geminiParent, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(geminiParent, "tickgo"), []byte("regular file"), 0o644); err != nil {
		t.Fatal(err)
	}
	withConflict, err := inspectAgentIntegration(env)
	if err != nil || withConflict.Skills[2].Status != "conflict" {
		t.Fatalf("expected gemini conflict status for regular file, got %+v (err=%v)", withConflict.Skills[2], err)
	}
	if _, err := installAgentSkill(env, "gemini"); err == nil || !strings.Contains(err.Error(), "conflicting") {
		t.Fatalf("expected refusal on conflicting regular file, got %v", err)
	}
}

func TestInspectMobileUnsupported(t *testing.T) {
	st, err := inspectAgentIntegration(integrationEnv{goos: "ios", homeDir: t.TempDir()})
	if err != nil {
		t.Fatalf("inspectAgentIntegration(ios): %v", err)
	}
	if st.Supported || st.LinkStatus != "unsupported" || len(st.Skills) != 0 {
		t.Fatalf("expected mobile unsupported status, got %+v", st)
	}
}
