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

		why := map[string]string{"absent": "is not there", "empty": "is empty", "blank": "is empty"}[name]
		if want := "No spec was given (" + file + " " + why + "), so OpenClaw 2026.12.24 runs as it is, and new conversations are told no charter\n"; !strings.HasSuffix(stderr, want) || strings.Count(stderr, "\n") != 1 {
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

	clitest.WantAll(t, stdout, "No spec was given (none.yaml is not there), so OpenClaw 2026.12.24 would run as it is", "\n  openclaw gateway\n")

	if _, err = os.Stat("arguments"); !os.IsNotExist(err) {
		t.Errorf("it was started: %v", err)
	}
}

// leaveABriefing makes what a killed run leaves in the workspace, or only the briefing.
func leaveABriefing(t *testing.T, home string, locked bool) string {
	t.Helper()

	folder := filepath.Join(home, "workspace", ".musher-agent")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}

	files := []string{"AGENTS.md"}
	if locked {
		files = append(files, ".lock")
	}

	for _, name := range files {
		if err := os.WriteFile(filepath.Join(folder, name), []byte("You are Balto."), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	return filepath.Join(folder, "AGENTS.md")
}

// TestAnEarlierCharterIsNotTold: a killed run leaves its briefing, and the owner's settings
// may still name that file.
func TestAnEarlierCharterIsNotTold(t *testing.T) {
	fake, home := besideOpenClaw(t, "{}")
	left := leaveABriefing(t, home, true)

	stdout, stderr, err := run(t, fake, "agent", "run", "none.yaml", "--allow-no-spec", "--harness", "openclaw", "--dry-run")
	if err != nil {
		t.Fatal(err)
	}

	clitest.WantAll(t, stdout+stderr, "An earlier run left its charter in "+left+". It would be removed first")

	if _, err = os.Stat(left); err != nil {
		t.Errorf("a dry run removed it: %v", err)
	}

	_, stderr, err = run(t, fake, "agent", "run", "none.yaml", "--allow-no-spec", "--harness", "openclaw")
	if err != nil {
		t.Fatalf("%q, %v", stderr, err)
	}

	clitest.WantAll(t, stderr, "new conversations are told no charter\n", "left its charter in "+left+". It was removed first")

	// The gateway found none.
	if _, err = os.Stat("briefing"); !os.IsNotExist(err) {
		t.Errorf("it was told one: %v", err)
	}

	wantOpenClawAsItWas(t, home, "{}")
}

// TestNoCharterIsOnlySaidWhenItIsSo: what no run left is not removed, and OpenClaw would tell
// it all the same.
func TestNoCharterIsOnlySaidWhenItIsSo(t *testing.T) {
	fake, home := besideOpenClaw(t, "{}")
	left := leaveABriefing(t, home, false)
	arguments := []string{"agent", "run", "none.yaml", "--allow-no-spec", "--harness", "openclaw"}

	_, _, err := run(t, fake, arguments...)
	clitest.WantExit(t, err, clierrors.ExitConfig, left+" could still tell the agent a charter")

	if _, err = os.Stat(left); err != nil {
		t.Errorf("it was removed: %v", err)
	}

	// Without an answer nobody knows where one could be.
	openClawSays(t, "OPENCLAW_HAS_AGENTS", "error")

	_, stderr, err := run(t, fake, arguments...)
	if err != nil {
		t.Fatal(err)
	}

	clitest.WantAll(t, stderr, "runs as it is\n", "may still be told")

	if strings.Contains(stderr, "no charter") {
		t.Errorf("it said %q", stderr)
	}
}

func TestALongStopIsWarnedOf(t *testing.T) {
	fake, _ := besideOpenClaw(t, "{}")

	for given, warned := range map[string]bool{"30s": false, "31s": true} {
		for _, path := range []string{"none.yaml", ".musher/agent.yaml"} {
			_, stderr, err := run(t, fake, "agent", "run", path, "--allow-no-spec", "--harness", "openclaw", "--no-connect", "--stop-timeout", given)
			if err != nil {
				t.Fatal(err)
			}

			if strings.Contains(stderr, "--stop-timeout is "+given) != warned {
				t.Errorf("%s, %s: it said %q", given, path, stderr)
			}
		}
	}
}
