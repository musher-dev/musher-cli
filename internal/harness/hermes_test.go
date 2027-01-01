package harness_test

import (
	"slices"
	"strings"
	"testing"

	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/harness"
)

const hermesHome = "/home/person/.hermes"

func planOnHermes(t *testing.T, arguments ...string) (*harness.Plan, error) {
	t.Helper()

	return planOn(t, harness.Hermes{}, load(t, "forge"), nil, &harness.Options{Home: hermesHome, Arguments: arguments})
}

// With any of these the agent could go without its charter, and Hermes would not say so.
func TestHermesRefusesToRunUntold(t *testing.T) {
	t.Parallel()

	for _, given := range [][]string{
		{"--continue"},
		{"-c"},
		{"chat", "-cwork"},
		{"chat", "--continue=work"},
		{"--resume", "20270101_1"},
		{"chat", "-r", "20270101_1"},
		{"--tui"},
		{"chat", "--native"},
		{"--tui-native"},
		{"--profile", "work", "chat"},
		{"-pwork"},
		{"gateway"},
		{"gateway", "start"},
		{"gateway", "install"},
		{"gateway", "restart"},
		{"--accept-hooks", "gateway", "run"},
	} {
		var refusal *clierrors.CLIError

		made, err := planOnHermes(t, given...)
		if made != nil || !clierrors.As(err, &refusal) || refusal.Code != clierrors.ExitUsage {
			t.Errorf("%q: got %v, %v; want a refusal", given, made, err)
		}
	}
}

func TestHermesIsToldInATerminal(t *testing.T) {
	t.Parallel()

	made, err := planOnHermes(t, "chat", "-q", "Say \"hello\"; $(whoami)")
	if err != nil {
		t.Fatal(err)
	}

	if want := []string{"hermes", "--cli", "chat", "-q", "Say \"hello\"; $(whoami)"}; !slices.Equal(made.Command, want) {
		t.Errorf("command = %q, want %q", made.Command, want)
	}

	if told := made.Environment[harness.HermesPrompt]; !strings.Contains(told, "never skips a failing check") {
		t.Errorf("it is told %q", told)
	}

	if len(made.Files) != 0 {
		t.Errorf("a terminal has files: %v", made.Files)
	}
}

// Its HTTP API does not tell the variable, so a gateway has the same text in a file.
func TestHermesGatewayHasItsBriefingInAFile(t *testing.T) {
	t.Parallel()

	made, err := planOnHermes(t, "gateway", "run", "--verbose")
	if err != nil {
		t.Fatal(err)
	}

	if want := []string{"hermes", "gateway", "run", "--verbose", "--no-supervise", "--external-supervisor"}; !slices.Equal(made.Command, want) {
		t.Errorf("command = %q, want %q", made.Command, want)
	}

	if len(made.Files) != 1 {
		t.Fatalf("files = %v, want one", made.Files)
	}

	file := made.Files[0]
	if file.Path != harness.HermesBriefing(hermesHome) || !file.OwnFolder || file.Content != made.Environment[harness.HermesPrompt] {
		t.Errorf("the file is %+v", file)
	}
}
