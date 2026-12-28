package update

import (
	"context"
	"errors"
	"strings"
	"time"
)

// AgentConfig controls background update behavior.
type AgentConfig struct {
	CurrentVersion string
	CheckInterval  time.Duration
	AutoApply      bool
}

const blockedReasonManagedInstall = "managed_install"

// errApplyBlocked indicates a staged apply did not succeed (state was saved).
var errApplyBlocked = errors.New("staged apply did not succeed")

// RunAgent performs a single background update tick.
func RunAgent(cfg AgentConfig) error {
	if IsDisabled() || cfg.CurrentVersion == "" || cfg.CurrentVersion == "dev" {
		return nil
	}

	return WithAgentLock(func() error {
		state, err := LoadState()
		if err != nil {
			return err
		}

		execPath, execPathAvailable := resolveExecPath()
		allowedBySource := updateInstallSource(state, execPath, execPathAvailable)

		if tryStagedApply(cfg, state, execPath, execPathAvailable, allowedBySource) {
			return nil
		}

		if !state.ShouldCheck(cfg.CheckInterval) {
			return SaveState(state)
		}

		return checkForUpdate(cfg, state, allowedBySource)
	})
}

func resolveExecPath() (string, bool) {
	execPath, execErr := executablePath()
	available := execErr == nil && strings.TrimSpace(execPath) != ""

	return execPath, available
}

func updateInstallSource(state *State, execPath string, execPathAvailable bool) bool {
	source := InstallSourceUnknown
	if execPathAvailable {
		source = DetectInstallSource(execPath)
	}

	state.InstallSource = string(source)

	allowed := AutoApplyAllowed(source, execPath)
	if !allowed {
		state.AutoApplyBlockedReason = blockedReasonManagedInstall
	} else if state.AutoApplyBlockedReason == blockedReasonManagedInstall {
		state.AutoApplyBlockedReason = ""
	}

	return allowed
}

func tryStagedApply(cfg AgentConfig, state *State, execPath string, execPathAvailable, allowedBySource bool) bool {
	if !cfg.AutoApply || !allowedBySource || !state.HasStagedUpdate(cfg.CurrentVersion) {
		return false
	}

	if !execPathAvailable {
		state.LastApplyAttemptAt = time.Now()
		state.LastApplyError = "background apply skipped: executable path unavailable"
		state.AutoApplyBlockedReason = "exec_path_unavailable"

		return false
	}

	// One attempt per check interval: a download that keeps failing must not run
	// beside every command.
	if !state.ShouldApply(cfg.CheckInterval) {
		return false
	}

	return applyStaged(cfg, state, execPath) == nil
}

func checkForUpdate(cfg AgentConfig, state *State, allowedBySource bool) error {
	checkCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	updater, err := NewUpdater()
	if err != nil {
		return SaveState(state)
	}

	info, err := updater.CheckLatest(checkCtx, cfg.CurrentVersion)
	if err != nil {
		return SaveState(state)
	}

	now := time.Now()
	state.LastCheckedAt = now
	state.LatestVersion = info.LatestVersion
	state.CurrentVersion = cfg.CurrentVersion
	state.ReleaseURL = info.ReleaseURL

	if info.UpdateAvailable {
		stageUpdate(cfg, state, info, now, allowedBySource)
	} else {
		state.ClearStaged()
		state.LastApplyError = ""
	}

	return SaveState(state)
}

func stageUpdate(cfg AgentConfig, state *State, info *Info, now time.Time, allowedBySource bool) {
	state.StagedVersion = info.LatestVersion
	state.StagedAt = now

	if !cfg.AutoApply {
		state.AutoApplyBlockedReason = "auto_apply_disabled"
	} else if !allowedBySource {
		state.AutoApplyBlockedReason = blockedReasonManagedInstall
	}
}

func applyStaged(cfg AgentConfig, state *State, execPath string) error {
	state.LastApplyAttemptAt = time.Now()

	if NeedsElevation(execPath) {
		return blockApply(state, "elevation_required", "background apply requires elevated permissions")
	}

	state.LastApplyError = ""
	state.AutoApplyBlockedReason = ""
	state.UpdatedFrom = cfg.CurrentVersion

	// Saved first: the update writes the same file when it is done.
	if err := SaveState(state); err != nil {
		return err
	}

	if err := startUpdate(execPath); err != nil {
		return blockApply(state, "apply_error", err.Error())
	}

	return nil
}

func blockApply(state *State, reason, message string) error {
	state.LastApplyError = message
	state.AutoApplyBlockedReason = reason
	_ = SaveState(state) //nolint:errcheck // best-effort state persistence

	return errApplyBlocked
}
