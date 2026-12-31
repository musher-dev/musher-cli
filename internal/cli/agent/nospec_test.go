package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// noSpecs are the ways in which a container is given none.
func noSpecs(t *testing.T) map[string]string {
	t.Helper()

	folder := t.TempDir()
	files := map[string]string{"absent": filepath.Join(folder, "none.yaml")}

	for name, content := range map[string]string{"empty": "", "blank": "\n \n"} {
		files[name] = filepath.Join(folder, name+".yaml")
		if err := os.WriteFile(files[name], []byte(content), 0o400); err != nil {
			t.Fatal(err)
		}
	}

	return files
}

func TestAgentRunWithoutASpec(t *testing.T) {
	const settings = "{gateway: {mode: 'local'}}"

	fake, home := besideOpenClaw(t, settings)
	fake.SignIn(t)
	t.Setenv("MUSHER_AGENT_BRIEFED", "another")

	before := fake.Calls()

	for name, file := range noSpecs(t) {
		stdout, stderr, err := run(t, fake, "agent", "run", file, "--allow-no-spec", "--harness", "openclaw", "--", "--port", "19001")
		if err != nil || stdout != "" {
			t.Fatalf("%s: got %q, %q, %v", name, stdout, stderr, err)
		}

		if want := "No spec was given, so OpenClaw 2026.12.24 runs as it is, and is told no charter\n"; !strings.HasSuffix(stderr, want) || strings.Count(stderr, "\n") != 1 {
			t.Errorf("%s: it said %q", name, stderr)
		}

		// The person's own settings, and nothing of a run.
		wantFile(t, "arguments", "gateway\n--port\n19001\n")
		wantFile(t, "settings", settings)

		if content := wantFile(t, "environment", "\nMUSHER_AGENT_BRIEFED=\n"); strings.Contains(content, "OPENCLAW_NO_RESPAWN") {
			t.Errorf("%s: it was started for an agent", name)
		}

		wantOpenClawAsItWas(t, home, settings)
	}

	if fake.Calls() != before {
		t.Errorf("Musher was asked: %s", fake.Calls())
	}
}

// TestASpecThatIsThereCounts: only a missing one may be missing.
func TestASpecThatIsThereCounts(t *testing.T) {
	fake, _ := besideOpenClaw(t, "{}")

	wrong := filepath.Join(t.TempDir(), "agent.yaml")
	if err := os.WriteFile(wrong, []byte("# not written yet\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	_, _, err := run(t, fake, "agent", "run", wrong, "--allow-no-spec", "--harness", "openclaw", "--no-connect")
	clitest.WantExit(t, err, clierrors.ExitInvalidSpec, "The agent's spec is not valid")

	if _, err = os.Stat("arguments"); !os.IsNotExist(err) {
		t.Errorf("it was started: %v", err)
	}

	if _, stderr, err := run(t, fake, "agent", "run", ".", "--allow-no-spec", "--harness", "openclaw", "--no-connect"); err != nil {
		t.Errorf("a folder with a spec: %q, %v", stderr, err)
	}

	wantFile(t, "briefing", "Balto never deploys.")
}

func TestNoSpecIsOnlyTakenWhenAsked(t *testing.T) {
	fake, _ := besideOpenClaw(t, "{}")

	for name, file := range noSpecs(t) {
		if _, _, err := run(t, fake, "agent", "run", file, "--harness", "openclaw", "--no-connect"); err == nil {
			t.Errorf("%s: it was started", name)
		}
	}

	for says, args := range map[string][]string{
		"needs the path":         {"--allow-no-spec", "--harness", "openclaw"},
		"and --harness":          {"none.yaml", "--allow-no-spec"},
		"does not go with":       {"none.yaml", "--allow-no-spec", "--harness", "openclaw", "--desk", "desk.yaml"},
		"longer than nothing":    {"--stop-timeout", "0s"},
		"cannot run an agent on": {"none.yaml", "--allow-no-spec", "--harness", "gemini"},
	} {
		_, _, err := run(t, fake, append([]string{"agent", "run"}, args...)...)
		clitest.WantExit(t, err, clierrors.ExitUsage, says)
	}
}

func TestDryRunWithoutASpec(t *testing.T) {
	fake, _ := besideOpenClaw(t, "{}")

	stdout, _, err := run(t, fake, "agent", "run", "none.yaml", "--allow-no-spec", "--harness", "openclaw", "--dry-run")
	if err != nil {
		t.Fatal(err)
	}

	clitest.WantAll(t, stdout, "No spec was given, so OpenClaw 2026.12.24 would run as it is", "\n  openclaw gateway\n")

	if _, err = os.Stat("arguments"); !os.IsNotExist(err) {
		t.Errorf("it was started: %v", err)
	}
}
