package update

import (
	"context"
	"os/exec"

	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
)

// BackgroundFlag marks an update that no person asked for. It is a flag and not a variable,
// because a musher that does not know it then refuses, and updates nothing: somebody may have
// put an older version in this one's place meanwhile.
const BackgroundFlag = "background"

// startUpdate runs "musher update" in a process of its own, which outlives this
// one: a download takes longer than most commands do.
var startUpdate = func(execPath string) error {
	cmd := exec.CommandContext(context.Background(), execPath, "update", "--quiet", "--"+BackgroundFlag)
	cmd.SysProcAttr = detached()

	if err := cmd.Start(); err != nil {
		return repoerrors.Errorf("start background update: %w", err)
	}

	if err := cmd.Process.Release(); err != nil {
		return repoerrors.Errorf("release background update: %w", err)
	}

	return nil
}
