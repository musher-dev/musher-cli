package update

import (
	"context"
	"os/exec"

	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
)

// startUpdate runs "musher update" in a process of its own, which outlives this
// one: a download takes longer than most commands do.
var startUpdate = func(execPath string) error {
	cmd := exec.CommandContext(context.Background(), execPath, "update", "--quiet")
	cmd.SysProcAttr = detached()

	if err := cmd.Start(); err != nil {
		return repoerrors.Errorf("start background update: %w", err)
	}

	if err := cmd.Process.Release(); err != nil {
		return repoerrors.Errorf("release background update: %w", err)
	}

	return nil
}
