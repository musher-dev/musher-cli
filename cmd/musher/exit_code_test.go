package main

import (
	"strings"
	"testing"

	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

func TestWrongCommandLinesExit64(t *testing.T) {
	for _, line := range []string{
		"deployment list extra", "deployment list --limit x", "deployment list --limit 5 --all", "deployment list --nope",
		"deploy a b", "build a b", "init a b", "config get", "config set key", "config profile create", "config profile get x",
		"completion", "completion tcsh", "completion bash zsh", "status a b", "auth login --web --password", "nope",
	} {
		t.Run(line, func(t *testing.T) {
			t.Setenv("MUSHER_HOME", t.TempDir())

			if code, message := runForExitCode(t, strings.Fields(line)); code != clierrors.ExitUsage {
				t.Errorf("exit %d (%s), want %d", code, message, clierrors.ExitUsage)
			}
		})
	}
}
