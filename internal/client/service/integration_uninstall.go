package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func isTickGoCLIBasename(name string) bool {
	switch strings.ToLower(name) {
	case "tickgo", "tickgo-cli", "tickgo.exe", "tickgo-cli.exe":
		return true
	default:
		return false
	}
}

// isManagedCLISymlinkTarget returns true only when linkPath is a symlink pointing to
// the known bundled/dev-build TickGo CLI binary (never a PATH fallback), a resolved
// non-directory TickGo CLI executable, or a dangling symlink whose target name is tickgo.
func isManagedCLISymlinkTarget(linkPath, managedCLI string) bool {
	if managedCLI != "" && sameResolvedPath(linkPath, managedCLI) {
		return true
	}
	stat, statErr := os.Stat(linkPath)
	if statErr == nil {
		if stat.IsDir() {
			return false
		}
		resolved, err := filepath.EvalSymlinks(linkPath)
		if err != nil {
			return false
		}
		return isTickGoCLIBasename(filepath.Base(resolved))
	}
	if !errors.Is(statErr, os.ErrNotExist) {
		return false
	}
	rawTarget, err := os.Readlink(linkPath)
	if err != nil {
		return false
	}
	return isTickGoCLIBasename(filepath.Base(rawTarget))
}

func uninstallCLISymlink(env integrationEnv) (AgentIntegrationStatus, error) {
	if !isDesktopOS(env.goos) {
		return AgentIntegrationStatus{}, errors.New("CLI uninstallation is only supported on desktop platforms")
	}
	linkPath, canLink := resolveCLILinkPath(env)
	if !canLink {
		return AgentIntegrationStatus{}, fmt.Errorf("automatic CLI symlink uninstallation is not supported on %s", env.goos)
	}
	info, err := os.Lstat(linkPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return inspectAgentIntegration(env)
		}
		return AgentIntegrationStatus{}, fmt.Errorf("inspect %s: %w", linkPath, err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		return AgentIntegrationStatus{}, fmt.Errorf("refusing to remove existing non-symlink file at %s", linkPath)
	}
	cliPath, cliSource := detectLocalCLI(env)
	managedCLI := ""
	if cliSource == "bundled" || cliSource == "dev_build" {
		managedCLI = cliPath
	}
	if !isManagedCLISymlinkTarget(linkPath, managedCLI) {
		return AgentIntegrationStatus{}, fmt.Errorf("refusing to remove symlink at %s pointing to a non-TickGo binary", linkPath)
	}
	if err := os.Remove(linkPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return AgentIntegrationStatus{}, fmt.Errorf("remove CLI symlink: %w", err)
	}
	return inspectAgentIntegration(env)
}

func removeManagedSkillFile(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return fmt.Errorf("refusing to remove non-regular file at %s", path)
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func removeEmptyDirIfExists(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) > 0 {
		return err
	}
	if err := os.Remove(dir); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func uninstallAgentSkill(env integrationEnv, targetID string) (AgentIntegrationStatus, error) {
	if !isDesktopOS(env.goos) {
		return AgentIntegrationStatus{}, errors.New("Agent skill uninstallation is only supported on desktop platforms")
	}
	spec, ok := lookupSkillTarget(targetID)
	if !ok {
		return AgentIntegrationStatus{}, fmt.Errorf("unknown skill target %q", targetID)
	}
	targetDir := filepath.Join(append([]string{env.homeDir}, spec.relParts...)...)
	switch inspectSkillTreeGuard(targetDir) {
	case "symlink":
		return AgentIntegrationStatus{}, fmt.Errorf("skill path under %s contains a symlink; remove it manually", targetDir)
	case "conflict":
		return AgentIntegrationStatus{}, fmt.Errorf("refusing to modify conflicting non-directory/special entry under %s", targetDir)
	}
	if err := removeManagedSkillFile(filepath.Join(targetDir, filepath.FromSlash(skillRefFile))); err != nil {
		return AgentIntegrationStatus{}, fmt.Errorf("remove %s: %w", skillRefFile, err)
	}
	if err := removeManagedSkillFile(filepath.Join(targetDir, skillMainFile)); err != nil {
		return AgentIntegrationStatus{}, fmt.Errorf("remove %s: %w", skillMainFile, err)
	}
	if err := removeEmptyDirIfExists(filepath.Join(targetDir, skillRefDir)); err != nil {
		return AgentIntegrationStatus{}, fmt.Errorf("cleanup %s: %w", skillRefDir, err)
	}
	if err := removeEmptyDirIfExists(targetDir); err != nil {
		return AgentIntegrationStatus{}, fmt.Errorf("cleanup %s: %w", targetDir, err)
	}
	return inspectAgentIntegration(env)
}

// UninstallCLISymlink removes a TickGo-managed symlink at ~/.local/bin/tickgo without touching regular files.
func (a *AppService) UninstallCLISymlink(_ context.Context) (AgentIntegrationStatus, error) {
	a.integrationMu.Lock()
	defer a.integrationMu.Unlock()
	env, err := a.currentIntegrationEnv()
	if err != nil {
		return AgentIntegrationStatus{}, err
	}
	return uninstallCLISymlink(env)
}

// UninstallAgentSkill removes TickGo-managed Skill files from a whitelisted local skills directory while preserving user files.
func (a *AppService) UninstallAgentSkill(_ context.Context, targetID string) (AgentIntegrationStatus, error) {
	a.integrationMu.Lock()
	defer a.integrationMu.Unlock()
	env, err := a.currentIntegrationEnv()
	if err != nil {
		return AgentIntegrationStatus{}, err
	}
	return uninstallAgentSkill(env, targetID)
}
