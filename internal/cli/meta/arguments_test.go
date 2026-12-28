package meta

import (
	"os"
	"slices"
	"testing"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// TestArgumentsComeFromTheUsageLine pins that a wrong number of arguments is a
// usage error everywhere. Cobra's own checks exit 1.
func TestArgumentsComeFromTheUsageLine(t *testing.T) {
	tests := []struct {
		use     string
		accepts []int
		wants   string
	}{
		{use: "list", accepts: []int{0}, wants: "takes no arguments"},
		{use: "get <name>", accepts: []int{1}, wants: "takes exactly one argument"},
		{use: "status [name]", accepts: []int{0, 1}, wants: "takes at most one argument"},
		{use: "set <key> <value>", accepts: []int{2}, wants: "takes exactly 2 arguments"},
	}

	for _, tt := range tests {
		t.Run(tt.use, func(t *testing.T) {
			cmd := &cobra.Command{Use: tt.use}

			for count := range 4 {
				err := ArgumentsOf(tt.use)(cmd, make([]string, count))
				if slices.Contains(tt.accepts, count) {
					if err != nil {
						t.Errorf("%d arguments: %v", count, err)
					}

					continue
				}

				clitest.WantExit(t, err, clierrors.ExitUsage, tt.wants)
			}
		})
	}
}

func TestPickBoolFlagOrEnvFlagTrue(t *testing.T) {
	if !PickBoolFlagOrEnv(true) {
		t.Error("expected true when flag is true")
	}
}

func TestPickBoolFlagOrEnvFlagFalse(t *testing.T) {
	if PickBoolFlagOrEnv(false) {
		t.Error("expected false when flag is false and no env")
	}
}

func TestPickBoolFlagOrEnvFromEnv(t *testing.T) {
	tests := []struct {
		envValue string
		want     bool
	}{
		{"1", true},
		{"true", true},
		{"TRUE", true},
		{"True", true},
		{"yes", true},
		{"YES", true},
		{"0", false},
		{"false", false},
		{"no", false},
		{"", false},
		{"  true  ", true},
		{"  1  ", true},
	}

	for _, tt := range tests {
		t.Run("env="+tt.envValue, func(t *testing.T) {
			t.Setenv("TEST_PICK_BOOL", tt.envValue)

			got := PickBoolFlagOrEnv(false, "TEST_PICK_BOOL")
			if got != tt.want {
				t.Errorf("pickBoolFlagOrEnv(false, TEST_PICK_BOOL=%q) = %v, want %v",
					tt.envValue, got, tt.want)
			}
		})
	}
}

func TestPickBoolFlagOrEnvFlagOverridesEnv(t *testing.T) {
	t.Setenv("TEST_PICK_BOOL_OVERRIDE", "false")

	if !PickBoolFlagOrEnv(true, "TEST_PICK_BOOL_OVERRIDE") {
		t.Error("flag=true should override env=false")
	}
}

func TestPickBoolFlagOrEnvMultipleKeys(t *testing.T) {
	t.Setenv("TEST_PICK_A", "0")
	t.Setenv("TEST_PICK_B", "1")

	if !PickBoolFlagOrEnv(false, "TEST_PICK_A", "TEST_PICK_B") {
		t.Error("expected true when second env key is 1")
	}
}

func TestPickBoolFlagOrEnvUnsetEnv(t *testing.T) {
	// Make sure the env var is not set.
	os.Unsetenv("TEST_PICK_UNSET")

	if PickBoolFlagOrEnv(false, "TEST_PICK_UNSET") {
		t.Error("expected false when env var is not set")
	}
}

func TestPickFlagOrEnvFlagValue(t *testing.T) {
	got := PickFlagOrEnv("debug", "UNUSED_ENV", "info")
	if got != "debug" {
		t.Errorf("got %q, want %q", got, "debug")
	}
}

func TestPickFlagOrEnvFromEnv(t *testing.T) {
	t.Setenv("TEST_PICK_FLAG_ENV", "warn")

	got := PickFlagOrEnv("", "TEST_PICK_FLAG_ENV", "info")
	if got != "warn" {
		t.Errorf("got %q, want %q", got, "warn")
	}
}

func TestPickFlagOrEnvFallback(t *testing.T) {
	os.Unsetenv("TEST_PICK_FLAG_FALLBACK")

	got := PickFlagOrEnv("", "TEST_PICK_FLAG_FALLBACK", "info")
	if got != "info" {
		t.Errorf("got %q, want %q", got, "info")
	}
}

func TestPickFlagOrEnvWhitespace(t *testing.T) {
	got := PickFlagOrEnv("  ", "UNUSED_ENV", "fallback")
	if got != "fallback" {
		t.Errorf("got %q, want %q — whitespace flag should fall through", got, "fallback")
	}
}

func TestPickFlagOrEnvEnvWhitespace(t *testing.T) {
	t.Setenv("TEST_PICK_FLAG_WS", "  debug  ")

	got := PickFlagOrEnv("", "TEST_PICK_FLAG_WS", "info")
	if got != "debug" {
		t.Errorf("got %q, want %q", got, "debug")
	}
}

func TestPickFlagOrEnvFlagPrecedence(t *testing.T) {
	t.Setenv("TEST_PICK_PREC", "env-value")

	got := PickFlagOrEnv("flag-value", "TEST_PICK_PREC", "fallback")
	if got != "flag-value" {
		t.Errorf("got %q, want %q — flag should take precedence over env", got, "flag-value")
	}
}
