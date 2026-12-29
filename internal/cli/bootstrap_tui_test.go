package cli

import (
	"bytes"
	"testing"

	"github.com/musher-dev/musher-cli/internal/cli/home"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/terminal"
	"github.com/musher-dev/musher-cli/internal/testutil"
)

func TestTUIStderrMode(t *testing.T) {
	t.Parallel()

	tests := []struct {
		mode string
		tui  bool
		want string
	}{
		{"auto", false, "auto"},
		{"on", false, "on"},
		{"auto", true, "auto"},
		{"on", true, "off"},
		{"TRUE", true, "off"},
		{"off", true, "off"},
		{"bogus", true, "bogus"},
	}

	for _, tt := range tests {
		if got := quietStderrMode(tt.mode, tt.tui); got != tt.want {
			t.Errorf("quietStderrMode(%q, %v) = %q, want %q", tt.mode, tt.tui, got, tt.want)
		}
	}
}

func TestConfigureRootRuntimeNoTUIUnderTest(t *testing.T) {
	testutil.OverridePaths(t, t.TempDir())

	screen := home.New(nil)
	root := NewRoot(output.NewWriter(&bytes.Buffer{}, &bytes.Buffer{}, &terminal.Info{}), &Program{Home: screen})
	root.SetContext(t.Context())

	out := output.NewWriter(&bytes.Buffer{}, &bytes.Buffer{}, &terminal.Info{IsTTY: true})

	state, err := configureRootRuntime(root, out, &rootFlags{}, screen)
	if err != nil {
		t.Fatalf("configureRootRuntime() error = %v", err)
	}

	if root.PostRunE != nil {
		t.Cleanup(func() { _ = root.PostRunE(root, nil) })
	}

	if state.launchTUI {
		t.Error("the TUI must not launch without a terminal on stdin")
	}
}
