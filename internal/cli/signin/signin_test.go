package signin

import (
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/auth"
	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	"github.com/musher-dev/musher-cli/internal/config"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/testutil/authtest"
)

func TestTheLongestAgentNameIsAccepted(t *testing.T) {
	if !IsOneLine(strings.Repeat("é", AgentNameLimit), AgentNameLimit) {
		t.Error("a name of 64 characters was refused")
	}
}

// TestRunPasswordLoginRefusesWithoutATerminal is the CI rule: never prompt, and say
// what to use instead.
func TestRunPasswordLoginRefusesWithoutATerminal(t *testing.T) {
	cfg := authtest.Config(t)

	out, _, _ := clitest.Writer(false, false)
	out.NoInput = true

	err := WithPassword(config.WithContext(t.Context(), cfg), out)
	if err == nil {
		t.Fatal("runPasswordLogin under --no-input = nil, want a refusal")
	}

	var cliErr *clierrors.CLIError
	if !clierrors.As(err, &cliErr) {
		t.Fatalf("error = %T (%v), want a *clierrors.CLIError", err, err)
	}

	if cliErr.Code != clierrors.ExitAuth {
		t.Errorf("exit code = %d, want %d", cliErr.Code, clierrors.ExitAuth)
	}

	if !strings.Contains(cliErr.Hint, "MUSHER_API_KEY") {
		t.Errorf("hint = %q, want it to point at MUSHER_API_KEY", cliErr.Hint)
	}

	// Nothing may be stored when the prompt is refused.
	if _, ok := auth.GetSession(cfg.APIURL(), cfg.ActiveProfileName()); ok {
		t.Error("a session was stored despite the refusal")
	}
}
