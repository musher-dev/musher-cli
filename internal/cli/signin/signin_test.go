package signin

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/auth"
	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	"github.com/musher-dev/musher-cli/internal/config"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/testutil/authtest"
)

func TestTheLongestAgentNameIsAccepted(t *testing.T) {
	// 😀 is one character here and two UTF-16 units, four bytes.
	if !IsOneLine(strings.Repeat("😀", AgentNameLimit), AgentNameLimit) {
		t.Errorf("a name of %d characters was refused", AgentNameLimit)
	}

	if IsOneLine(strings.Repeat("😀", AgentNameLimit+1), AgentNameLimit) {
		t.Errorf("a name of %d characters was accepted", AgentNameLimit+1)
	}
}

// TestASignInCarriesWhatASpecHolds reads the limits from the agent specification's
// schema, which the platform holds its own to.
func TestASignInCarriesWhatASpecHolds(t *testing.T) {
	raw, err := os.ReadFile("../../document/schemas/agent.schema.json")
	if err != nil {
		t.Fatal(err)
	}

	var schema struct {
		Defs struct {
			AgentProfile struct {
				Properties map[string]struct {
					MaxLength int `json:"maxLength"`
				} `json:"properties"`
			} `json:"AgentProfile"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}

	for field, limit := range map[string]int{"displayName": AgentNameLimit, "title": AgentTitleLimit} {
		if want := schema.Defs.AgentProfile.Properties[field].MaxLength; limit != want {
			t.Errorf("the limit of %s is %d, and the specification's is %d", field, limit, want)
		}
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
