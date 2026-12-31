package service

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
	"github.com/futuretea/tickgo/skills"
)

const (
	skillSourceRoot = "tickgo"
	skillMainFile   = "SKILL.md"
	skillRefDir     = "references"
	skillRefFile    = "references/cli-and-mcp.md"
)

// AgentSkillTarget reports one well-known local Agent Skills destination.
type AgentSkillTarget struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	DisplayPath string `json:"displayPath"`
	Path        string `json:"path"`
	Status      string `json:"status"` // "installed" | "outdated" | "symlink" | "conflict" | "missing"
}

// AgentIntegrationStatus summarizes how external Agents can connect to this local TickGo installation.
type AgentIntegrationStatus struct {
	Supported       bool               `json:"supported"`
	OS              string             `json:"os"`
	CLIAvailable    bool               `json:"cliAvailable"`
	CLISource       string             `json:"cliSource"` // "bundled" | "dev_build" | "path" | "missing"
	BundledCLIPath  string             `json:"bundledCliPath"`
	CanInstallLink  bool               `json:"canInstallLink"`
	LinkPath        string             `json:"linkPath"`
	LinkStatus      string             `json:"linkStatus"` // "installed" | "outdated" | "conflict" | "missing" | "unsupported"
	LinkInPath      bool               `json:"linkInPath"`
	PathExportHint  string             `json:"pathExportHint,omitempty"`
	MCPCommand      string             `json:"mcpCommand"`
	MCPConfigJSON   string             `json:"mcpConfigJson"`
	MCPReadOnlyJSON string             `json:"mcpReadOnlyJson"`
	SkillPreview    string             `json:"skillPreview,omitempty"`
	Skills          []AgentSkillTarget `json:"skills"`
}

type integrationEnv struct {
	goos          string
	homeDir       string
	userConfigDir string
	resourcesDir  string
	exePath       string
	workingDir    string
	isDev         bool
	pathEnv       string
	dbPath        string
	lookPath      func(string) (string, error)
}

type skillTargetSpec struct {
	id       string
	label    string
	relParts []string
	display  string
}

var knownSkillTargets = []skillTargetSpec{
	{id: "agents", label: "通用 Agent 标准目录 (Codex 等)", relParts: []string{".agents", "skills", "tickgo"}, display: "~/.agents/skills/tickgo"},
	{id: "claude", label: "Claude Code", relParts: []string{".claude", "skills", "tickgo"}, display: "~/.claude/skills/tickgo"},
	{id: "gemini", label: "Antigravity / Gemini", relParts: []string{".gemini", "config", "skills", "tickgo"}, display: "~/.gemini/config/skills/tickgo"},
}

func (a *AppService) currentIntegrationEnv() (integrationEnv, error) {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return integrationEnv{}, fmt.Errorf("resolve home directory: %w", err)
	}
	userConfigDir, _ := os.UserConfigDir()
	resDir, _ := mygo.App.Path(mygo.PathResources)
	exePath, _ := os.Executable()
	wd, _ := os.Getwd()
	dbPath := ""
	if a.store != nil {
		dbPath = a.store.Path()
	}
	return integrationEnv{
		goos:          runtime.GOOS,
		homeDir:       homeDir,
		userConfigDir: userConfigDir,
		resourcesDir:  resDir,
		exePath:       exePath,
		workingDir:    wd,
		isDev:         mygo.IsDev(),
		pathEnv:       os.Getenv("PATH"),
		dbPath:        dbPath,
		lookPath:      exec.LookPath,
	}, nil
}

func isDesktopOS(goos string) bool {
	return goos == "darwin" || goos == "linux" || goos == "windows"
}

func cliBinaryName(goos string) string {
	if goos == "windows" {
		return "tickgo.exe"
	}
	return "tickgo"
}

// bundledCLIBinaryName returns the companion CLI filename staged by scripts/build-client.sh.
// On Linux/Windows, resources sit beside the app executable (`tickgo` / `TickGo.exe`), so a distinct
// filename avoids mygo's case-insensitive reserved-name collision while staying adjacent to libSqlitecore.
func bundledCLIBinaryName(goos string) string {
	switch goos {
	case "linux":
		return "tickgo-cli"
	case "windows":
		return "tickgo-cli.exe"
	default:
		return "tickgo"
	}
}

func isExecutableFile(path, goos string) bool {
	if path == "" {
		return false
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	if goos == "windows" {
		return true
	}
	return info.Mode().Perm()&0o111 != 0
}

func isSameExecutable(candidate, exePath string) bool {
	if candidate == "" || exePath == "" {
		return false
	}
	infoA, errA := os.Stat(candidate)
	infoB, errB := os.Stat(exePath)
	if errA == nil && errB == nil && os.SameFile(infoA, infoB) {
		return true
	}
	return sameResolvedPath(candidate, exePath)
}

func isUsableCLICandidate(candidate string, env integrationEnv) bool {
	return isExecutableFile(candidate, env.goos) && !isSameExecutable(candidate, env.exePath)
}

func detectLocalCLI(env integrationEnv) (cliPath, source string) {
	bundledBin := bundledCLIBinaryName(env.goos)
	if env.resourcesDir != "" {
		if cand := filepath.Join(env.resourcesDir, bundledBin); isUsableCLICandidate(cand, env) {
			return cand, "bundled"
		}
	}
	// On non-macOS desktop layouts, bundled resources live next to the executable.
	// On macOS, Contents/MacOS holds the GUI binary, never the bundled CLI.
	if env.goos != "darwin" && env.exePath != "" {
		if cand := filepath.Join(filepath.Dir(env.exePath), bundledBin); isUsableCLICandidate(cand, env) {
			return cand, "bundled"
		}
	}
	devBin := cliBinaryName(env.goos)
	if env.isDev && env.workingDir != "" {
		if cand := filepath.Join(env.workingDir, "build", devBin); isUsableCLICandidate(cand, env) {
			return cand, "dev_build"
		}
	}
	if env.lookPath != nil {
		if found, err := env.lookPath(devBin); err == nil && isUsableCLICandidate(found, env) {
			return found, "path"
		}
	}
	return "", "missing"
}

func resolveCLILinkPath(env integrationEnv) (string, bool) {
	if env.goos == "darwin" || env.goos == "linux" {
		return filepath.Join(env.homeDir, ".local", "bin", "tickgo"), true
	}
	return "", false
}

func sameResolvedPath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	ra, errA := filepath.EvalSymlinks(a)
	rb, errB := filepath.EvalSymlinks(b)
	if errA == nil && errB == nil {
		return filepath.Clean(ra) == filepath.Clean(rb)
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

func inspectCLILink(linkPath, targetPath string, supported bool) string {
	if !supported || linkPath == "" {
		return "unsupported"
	}
	info, err := os.Lstat(linkPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "missing"
		}
		return "conflict"
	}
	if info.Mode()&os.ModeSymlink == 0 {
		if targetPath != "" && sameResolvedPath(linkPath, targetPath) {
			return "installed"
		}
		return "conflict"
	}
	if targetPath != "" && sameResolvedPath(linkPath, targetPath) {
		return "installed"
	}
	if isManagedCLISymlinkTarget(linkPath, targetPath) {
		return "outdated"
	}
	return "conflict"
}

func dirInPath(dir, pathEnv string) bool {
	if dir == "" || pathEnv == "" {
		return false
	}
	want := filepath.Clean(dir)
	for _, entry := range filepath.SplitList(pathEnv) {
		if entry != "" && filepath.Clean(entry) == want {
			return true
		}
	}
	return false
}

func buildMCPArgsForDB(dbPath, userConfigDir string, readOnly bool) []string {
	var args []string
	if dbPath != "" && dbPath != ":memory:" {
		dbDir := filepath.Clean(filepath.Dir(dbPath))
		prodDir := ""
		devDir := ""
		if userConfigDir != "" {
			prodDir = filepath.Clean(filepath.Join(userConfigDir, "TickGo"))
			devDir = filepath.Clean(filepath.Join(userConfigDir, "TickGo Dev"))
		}
		switch {
		case devDir != "" && dbDir == devDir, devDir == "" && filepath.Base(dbDir) == "TickGo Dev":
			args = append(args, "--dev")
		case prodDir != "" && dbDir != prodDir:
			args = append(args, "--data-dir", dbDir)
		}
	}
	args = append(args, "mcp")
	if readOnly {
		args = append(args, "--read-only")
	}
	return args
}

func formatMCPConfigJSON(serverName, command string, args []string) string {
	payload := map[string]any{
		"mcpServers": map[string]any{
			serverName: map[string]any{
				"command": command,
				"args":    args,
			},
		},
	}
	raw, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return "{}"
	}
	return string(raw)
}

func embeddedSkillFiles() (mainDoc, refDoc []byte, err error) {
	mainDoc, err = fs.ReadFile(skills.FS, skillSourceRoot+"/"+skillMainFile)
	if err != nil {
		return nil, nil, fmt.Errorf("read embedded %s: %w", skillMainFile, err)
	}
	refDoc, err = fs.ReadFile(skills.FS, skillSourceRoot+"/"+skillRefFile)
	if err != nil {
		return nil, nil, fmt.Errorf("read embedded %s: %w", skillRefFile, err)
	}
	return mainDoc, refDoc, nil
}

type skillPathKind int

const (
	skillPathDir skillPathKind = iota
	skillPathFile
)

func checkSkillPathEntry(path string, kind skillPathKind) (state string, exists bool) {
	info, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", false
		}
		return "conflict", true
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return "symlink", true
	}
	if kind == skillPathDir && !info.IsDir() {
		return "conflict", true
	}
	if kind == skillPathFile && !info.Mode().IsRegular() {
		return "conflict", true
	}
	return "", true
}

func inspectSkillTreeGuard(targetDir string) string {
	checks := []struct {
		path string
		kind skillPathKind
	}{
		{targetDir, skillPathDir},
		{filepath.Join(targetDir, skillMainFile), skillPathFile},
		{filepath.Join(targetDir, skillRefDir), skillPathDir},
		{filepath.Join(targetDir, filepath.FromSlash(skillRefFile)), skillPathFile},
	}
	for _, c := range checks {
		state, exists := checkSkillPathEntry(c.path, c.kind)
		if state != "" {
			return state
		}
		if c.path == targetDir && !exists {
			return ""
		}
	}
	return ""
}

func inspectSkillTarget(homeDir string, spec skillTargetSpec, wantMain, wantRef []byte) AgentSkillTarget {
	targetDir := filepath.Join(append([]string{homeDir}, spec.relParts...)...)
	item := AgentSkillTarget{
		ID:          spec.id,
		Label:       spec.label,
		DisplayPath: spec.display,
		Path:        targetDir,
		Status:      "missing",
	}
	if guard := inspectSkillTreeGuard(targetDir); guard != "" {
		item.Status = guard
		return item
	}
	gotMain, errMain := os.ReadFile(filepath.Join(targetDir, skillMainFile))
	if errMain != nil {
		return item
	}
	gotRef, errRef := os.ReadFile(filepath.Join(targetDir, filepath.FromSlash(skillRefFile)))
	if errRef == nil && bytes.Equal(gotMain, wantMain) && bytes.Equal(gotRef, wantRef) {
		item.Status = "installed"
		return item
	}
	item.Status = "outdated"
	return item
}

func inspectAgentIntegration(env integrationEnv) (AgentIntegrationStatus, error) {
	status := AgentIntegrationStatus{
		Supported: isDesktopOS(env.goos),
		OS:        env.goos,
		CLISource: "missing",
		Skills:    []AgentSkillTarget{},
	}
	if !status.Supported {
		status.LinkStatus = "unsupported"
		status.MCPCommand = "tickgo"
		status.MCPConfigJSON = formatMCPConfigJSON("tickgo", "tickgo", buildMCPArgsForDB(env.dbPath, env.userConfigDir, false))
		status.MCPReadOnlyJSON = formatMCPConfigJSON("tickgo-readonly", "tickgo", buildMCPArgsForDB(env.dbPath, env.userConfigDir, true))
		return status, nil
	}

	cliPath, cliSource := detectLocalCLI(env)
	status.CLISource = cliSource
	status.CLIAvailable = cliPath != ""
	if cliSource == "bundled" || cliSource == "dev_build" {
		status.BundledCLIPath = cliPath
	}

	linkPath, canLink := resolveCLILinkPath(env)
	status.CanInstallLink = canLink
	status.LinkPath = linkPath
	status.LinkStatus = inspectCLILink(linkPath, status.BundledCLIPath, canLink)
	if canLink {
		status.LinkInPath = dirInPath(filepath.Dir(linkPath), env.pathEnv)
		if !status.LinkInPath {
			status.PathExportHint = `export PATH="$HOME/.local/bin:$PATH"`
		}
	}

	mcpCmd := "tickgo"
	if status.BundledCLIPath != "" {
		mcpCmd = status.BundledCLIPath
	} else if cliPath != "" {
		mcpCmd = cliPath
	}
	status.MCPCommand = mcpCmd
	status.MCPConfigJSON = formatMCPConfigJSON("tickgo", mcpCmd, buildMCPArgsForDB(env.dbPath, env.userConfigDir, false))
	status.MCPReadOnlyJSON = formatMCPConfigJSON("tickgo-readonly", mcpCmd, buildMCPArgsForDB(env.dbPath, env.userConfigDir, true))

	wantMain, wantRef, err := embeddedSkillFiles()
	if err != nil {
		return AgentIntegrationStatus{}, err
	}
	status.SkillPreview = string(wantMain)
	for _, spec := range knownSkillTargets {
		status.Skills = append(status.Skills, inspectSkillTarget(env.homeDir, spec, wantMain, wantRef))
	}
	return status, nil
}

func randomTempName(dir, prefix string) (string, error) {
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return filepath.Join(dir, fmt.Sprintf("%s-%d-%s", prefix, os.Getpid(), hex.EncodeToString(buf[:]))), nil
}

func installCLISymlink(env integrationEnv) (AgentIntegrationStatus, error) {
	if !isDesktopOS(env.goos) {
		return AgentIntegrationStatus{}, errors.New("CLI installation is only supported on desktop platforms")
	}
	linkPath, canLink := resolveCLILinkPath(env)
	if !canLink {
		return AgentIntegrationStatus{}, fmt.Errorf("automatic CLI symlink installation is not supported on %s", env.goos)
	}
	cliPath, cliSource := detectLocalCLI(env)
	if cliPath == "" || (cliSource != "bundled" && cliSource != "dev_build") {
		return AgentIntegrationStatus{}, errors.New("bundled tickgo CLI binary not found (run bun run build:cli in dev or use the packaged app)")
	}
	if err := os.MkdirAll(filepath.Dir(linkPath), 0o755); err != nil {
		return AgentIntegrationStatus{}, fmt.Errorf("create CLI bin directory: %w", err)
	}
	if info, err := os.Lstat(linkPath); err == nil {
		if info.Mode()&os.ModeSymlink == 0 {
			return AgentIntegrationStatus{}, fmt.Errorf("refusing to overwrite existing non-symlink file at %s", linkPath)
		}
		if !isManagedCLISymlinkTarget(linkPath, cliPath) {
			return AgentIntegrationStatus{}, fmt.Errorf("refusing to overwrite existing symlink at %s pointing to a non-TickGo binary", linkPath)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return AgentIntegrationStatus{}, fmt.Errorf("inspect %s: %w", linkPath, err)
	}
	tmpLink, err := randomTempName(filepath.Dir(linkPath), ".tickgo-link")
	if err != nil {
		return AgentIntegrationStatus{}, fmt.Errorf("allocate temporary symlink name: %w", err)
	}
	if err := os.Symlink(cliPath, tmpLink); err != nil {
		return AgentIntegrationStatus{}, fmt.Errorf("create CLI symlink: %w", err)
	}
	if err := os.Rename(tmpLink, linkPath); err != nil {
		_ = os.Remove(tmpLink)
		return AgentIntegrationStatus{}, fmt.Errorf("activate CLI symlink: %w", err)
	}
	return inspectAgentIntegration(env)
}

func lookupSkillTarget(id string) (skillTargetSpec, bool) {
	trimmed := strings.TrimSpace(id)
	for _, spec := range knownSkillTargets {
		if spec.id == trimmed {
			return spec, true
		}
	}
	return skillTargetSpec{}, false
}

func writeFileAtomically(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tickgo-skill-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() { _ = os.Remove(tmpName) }
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		cleanup()
		return err
	}
	return nil
}

func installAgentSkill(env integrationEnv, targetID string) (AgentIntegrationStatus, error) {
	if !isDesktopOS(env.goos) {
		return AgentIntegrationStatus{}, errors.New("Agent skill installation is only supported on desktop platforms")
	}
	spec, ok := lookupSkillTarget(targetID)
	if !ok {
		return AgentIntegrationStatus{}, fmt.Errorf("unknown skill target %q", targetID)
	}
	wantMain, wantRef, err := embeddedSkillFiles()
	if err != nil {
		return AgentIntegrationStatus{}, err
	}
	targetDir := filepath.Join(append([]string{env.homeDir}, spec.relParts...)...)
	switch inspectSkillTreeGuard(targetDir) {
	case "symlink":
		return AgentIntegrationStatus{}, fmt.Errorf("skill path under %s contains a symlink; update the linked target directly", targetDir)
	case "conflict":
		return AgentIntegrationStatus{}, fmt.Errorf("refusing to overwrite conflicting non-directory/special entry under %s", targetDir)
	}
	if err := writeFileAtomically(filepath.Join(targetDir, skillMainFile), wantMain, 0o644); err != nil {
		return AgentIntegrationStatus{}, fmt.Errorf("write %s: %w", skillMainFile, err)
	}
	if err := writeFileAtomically(filepath.Join(targetDir, filepath.FromSlash(skillRefFile)), wantRef, 0o644); err != nil {
		return AgentIntegrationStatus{}, fmt.Errorf("write %s: %w", skillRefFile, err)
	}
	return inspectAgentIntegration(env)
}

// AgentIntegration reports local CLI, MCP config, and Agent Skill setup status for external Agents.
func (a *AppService) AgentIntegration(_ context.Context) (AgentIntegrationStatus, error) {
	env, err := a.currentIntegrationEnv()
	if err != nil {
		return AgentIntegrationStatus{}, err
	}
	return inspectAgentIntegration(env)
}

// InstallCLISymlink links the bundled tickgo CLI into ~/.local/bin/tickgo without overwriting regular files.
func (a *AppService) InstallCLISymlink(_ context.Context) (AgentIntegrationStatus, error) {
	a.integrationMu.Lock()
	defer a.integrationMu.Unlock()
	env, err := a.currentIntegrationEnv()
	if err != nil {
		return AgentIntegrationStatus{}, err
	}
	return installCLISymlink(env)
}

// InstallAgentSkill installs or updates the bundled TickGo Agent Skill into a whitelisted local skills directory.
func (a *AppService) InstallAgentSkill(_ context.Context, targetID string) (AgentIntegrationStatus, error) {
	a.integrationMu.Lock()
	defer a.integrationMu.Unlock()
	env, err := a.currentIntegrationEnv()
	if err != nil {
		return AgentIntegrationStatus{}, err
	}
	return installAgentSkill(env, targetID)
}
