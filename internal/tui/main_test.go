package tui

import (
	"os"
	"testing"

	"github.com/musher-dev/musher-cli/internal/env"
)

// TestMain takes NO_COLOR away, so that these tests see the same colors whoever runs
// them. A test that is about it sets it.
func TestMain(m *testing.M) {
	_ = os.Unsetenv(env.NoColor)

	os.Exit(m.Run())
}
