package mcp

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

func TestServeRefusesFlagsThatDoNotGoTogether(t *testing.T) {
	t.Setenv("MUSHER_DATA_HOME", t.TempDir())

	good := []string{"--desk", "support", "--name", "d2"}

	for want, args := range map[string][]string{
		"--desk is needed":            {"--role", "worker", "--name", "x"},
		"--role is needed":            good,
		"--name is needed":            {"--desk", "support", "--role", "feeder", "--name", " "},
		"--role does not take":        append(good, "--role", "owner"),
		"--desk does not take":        {"--desk", "Not A Desk", "--role", "feeder", "--name", "x"},
		"A worker needs --item":       append(good, "--role", "worker"),
		"--item is for --role worker": append(good, "--role", "feeder", "--item", "w-7k3f"),
		"--limit must be":             append(good, "--role", "coordinator", "--limit", "101"),
		"--limit is for":              append(good, "--role", "feeder", "--limit", "2"),
	} {
		t.Run(want, func(t *testing.T) {
			_, _, err := clitest.Execute(t, New(), false, append([]string{"serve"}, args...)...)
			clitest.WantExit(t, err, clierrors.ExitUsage, want)
		})
	}

	if entries, err := filepath.Glob(filepath.Join(os.Getenv("MUSHER_DATA_HOME"), "*")); err != nil || len(entries) > 0 {
		t.Errorf("a refused command made %v", entries)
	}
}
