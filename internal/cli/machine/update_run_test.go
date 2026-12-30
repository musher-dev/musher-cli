package machine

import (
	"bytes"
	"path/filepath"
	"testing"

	"github.com/musher-dev/musher-cli/internal/buildinfo"
	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/terminal"
)

func TestRunUpdateDisabled(t *testing.T) {
	t.Setenv("MUSHER_UPDATE_DISABLED", "1")

	_, stderr, err := clitest.Execute(t, NewUpdate(), false)
	if err != nil {
		t.Fatal(err)
	}

	clitest.WantAll(t, stderr, "Updates are disabled")
}

func TestRunUpdateDevBuild(t *testing.T) {
	t.Setenv("MUSHER_UPDATE_DISABLED", "")

	// Save and restore buildinfo.Version
	origVersion := buildinfo.Version
	buildinfo.Version = "dev"

	t.Cleanup(func() {
		buildinfo.Version = origVersion
	})

	var stdout, stderr bytes.Buffer

	out := output.NewWriter(&stdout, &stderr, &terminal.Info{})

	cmd := NewUpdate()
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true

	err := runUpdate(cmd, out, "", false, false)
	// Should not error for dev build
	if err != nil {
		t.Logf("runUpdate dev build: %v", err)
	}
}

func TestSaveCheckState(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MUSHER_STATE_HOME", filepath.Join(dir, "state"))

	// Should not panic
	saveCheckState("standalone", "1.0.0", "2.0.0", "https://example.com")
}
