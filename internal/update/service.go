package update

import (
	"errors"
	"strings"
	"time"

	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
)

// InstallContext captures install provenance and whether self-update needs elevation.
type InstallContext struct {
	ExecPath       string
	Source         InstallSource
	NeedsElevation bool
	ExecPathKnown  bool

	// unknown is why the path is not known.
	unknown error
}

// CurrentInstallContext resolves the current binary path and install source. A command that
// replaces the program asks once, before it does: on Linux the path is lost with the old file.
func CurrentInstallContext() InstallContext {
	execPath, err := executablePath()
	if err == nil && strings.TrimSpace(execPath) == "" {
		err = errors.New("it is empty")
	}

	if err != nil {
		return InstallContext{Source: InstallSourceUnknown, unknown: err}
	}

	return InstallContext{
		ExecPath:       execPath,
		Source:         DetectInstallSource(execPath),
		NeedsElevation: NeedsElevation(execPath),
		ExecPathKnown:  true,
	}
}

// EnsureWritable re-execs under sudo when the current binary cannot be replaced directly.
// It returns true when control should stop because a privileged re-exec was launched.
func EnsureWritable(ctx InstallContext) (bool, error) {
	if !ctx.ExecPathKnown || !ctx.NeedsElevation {
		return false, nil
	}

	if err := ReExecWithSudo(); err != nil {
		return false, repoerrors.Errorf("re-exec updater with sudo: %w", err)
	}

	return true, nil
}

// SaveCheckResult persists the last observed update state with the install source.
func SaveCheckResult(source InstallSource, current, latest, releaseURL string) error {
	previous, err := LoadState()
	if err != nil {
		previous = &State{}
	}

	state := &State{
		LastCheckedAt:  time.Now(),
		LatestVersion:  latest,
		CurrentVersion: current,
		ReleaseURL:     releaseURL,
		InstallSource:  string(source),
		UpdatedFrom:    previous.UpdatedFrom,
	}

	return SaveState(state)
}
