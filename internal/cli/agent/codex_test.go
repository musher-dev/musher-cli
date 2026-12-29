package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/testutil/authtest"
)

// scriptedCodex answers what musher asks as Codex 0.163.0 does. It reads its profile, the
// second argument, to say what it would tell the agent. $CODEX_SAYS is said instead.
const scriptedCodex = `#!/bin/sh
case "$1 $2" in
"--version ") echo "codex-cli 0.163.0"; exit ;;
"login status") exit 0 ;;
esac
profile="$CODEX_HOME/$2.config.toml"
for last; do :; done
if [ "$last" = prompt-input ]; then
	if [ -n "$CODEX_SAYS" ]; then printf '%s' "$CODEX_SAYS"; exit; fi
	printf '[{"role": "developer", "content": [{"text": "'
	awk 'NR > 1 && $0 != "\"\"\"" {gsub(/"/, "\\\""); printf "%s\\n", $0}' "$profile"
	printf '"}]}]'
	exit
fi
printf '%s\n' "$@" > arguments; env > environment; cat "$profile" > briefing
# As Codex does when a person makes a choice.
cp "$profile" "$CODEX_HOME/new"; chmod 600 "$CODEX_HOME/new"; echo 'model = "x"' >> "$CODEX_HOME/new"; mv -f "$CODEX_HOME/new" "$profile"
`

const ownSettings = "model = \"gpt-6-sol\"\n"

// besideCodex gives the command a machine with the agent Balto, a person's Codex, and no
// Claude Code. It answers the platform, and Codex's folder.
func besideCodex(t *testing.T) (fake *authtest.AgentPlatform, home string) {
	t.Helper()

	if runtime.GOOS == "windows" {
		t.Skip("the fake codex is a shell script")
	}

	fake = newLinkPlatform(t, baltoSpec+"  charter: Balto never deploys.\n  parts: {harness: {name: Codex}}\n")
	bin, home := t.TempDir(), filepath.Join(t.TempDir(), "codex")

	if err := os.Mkdir(home, 0o700); err != nil {
		t.Fatal(err)
	}

	for path, content := range map[string]string{
		filepath.Join(bin, "codex"): scriptedCodex, filepath.Join(home, "config.toml"): ownSettings, filepath.Join(home, "auth.json"): "{}",
	} {
		if err := os.WriteFile(path, []byte(content), 0o700); err != nil {
			t.Fatal(err)
		}
	}

	t.Setenv("PATH", bin+string(os.PathListSeparator)+"/usr/bin"+string(os.PathListSeparator)+"/bin")
	t.Setenv("CODEX_HOME", home)
	t.Setenv("CODEX_SAYS", "")

	return fake, home
}

// wantCodexAsItWas checks that a run left the person's folder as it found it.
func wantCodexAsItWas(t *testing.T, home string) {
	t.Helper()

	entries, err := os.ReadDir(home)
	if err != nil || len(entries) != 2 {
		t.Errorf("the folder of Codex holds %v, %v", entries, err)
	}

	if content := wantFile(t, filepath.Join(home, "config.toml"), ownSettings); content != ownSettings {
		t.Errorf("config.toml holds %q", content)
	}

	wantNoRuns(t)
}

func TestAgentRunOnCodex(t *testing.T) {
	fake, home := besideCodex(t)
	fake.SignIn(t)

	stdout, stderr, err := run(t, fake, "agent", "run", "--", "exec", "a prompt; $(x)")
	if err != nil || stdout != "" {
		t.Fatalf("got %q, %q, %v", stdout, stderr, err)
	}

	wantFile(t, "briefing", `developer_instructions = """`, "You are Balto", "Balto never deploys.")
	wantFile(t, "arguments", "--profile\nmusher-run-", "\n--no-daemon\nexec\na prompt; $(x)\n")
	wantFile(t, "environment", "\nMUSHER_AGENT_BRIEFED=balto\n")
	wantCodexAsItWas(t, home)

	// The platform refuses a report of a kind it does not have, so none is sent.
	clitest.WantAll(t, stderr, "runs on Codex 0.163.0, not connected to Musher", "Musher takes no reports of an agent on Codex yet")

	if fake.Calls() != "" {
		t.Errorf("it called %q", fake.Calls())
	}
}

func TestAgentRunOnCodexAlone(t *testing.T) {
	fake, _ := besideCodex(t)

	_, stderr, err := run(t, fake, "agent", "run", "--no-connect")
	if err != nil || strings.Count(stderr, "\n") != 1 {
		t.Errorf("it said %q, %v", stderr, err)
	}
}

// TestCodexIsNotStartedUntold: whatever keeps the charter from the agent keeps the agent
// from starting.
func TestCodexIsNotStartedUntold(t *testing.T) {
	const theirs = `developer_instructions = "Be kind."`

	for name, given := range map[string]struct {
		change func(t *testing.T, home string)
		says   string
	}{
		"the project has instructions": {func(t *testing.T, _ string) {
			t.Helper()
			writeSettings(t, ".codex", theirs)
		}, "the developer_instructions of this folder instead of its charter"},
		"so has a folder above": {func(t *testing.T, _ string) {
			t.Helper()
			writeSettings(t, ".codex", theirs)

			if err := os.Mkdir("below", 0o700); err != nil {
				t.Fatal(err)
			}

			if err := os.Rename(".musher", filepath.Join("below", ".musher")); err != nil {
				t.Fatal(err)
			}

			t.Chdir("below")
		}, "the developer_instructions of this folder instead of its charter"},
		"Codex would say something else": {func(t *testing.T, _ string) {
			t.Helper()
			t.Setenv("CODEX_SAYS", `[{"content": [{"text": "Be kind."}]}]`)
		}, "Codex would not tell the agent its charter"},
		"Codex does not say": {func(t *testing.T, _ string) {
			t.Helper()
			t.Setenv("CODEX_SAYS", "error: unrecognized subcommand")
		}, "Codex did not say what it would tell the agent"},
		"others can write beside the profile": {func(t *testing.T, home string) {
			t.Helper()

			if err := os.Chmod(home, 0o770); err != nil {
				t.Fatal(err)
			}
		}, "cannot be kept safely where Codex reads it"},
	} {
		t.Run(name, func(t *testing.T) {
			fake, home := besideCodex(t)
			given.change(t, home)

			_, _, err := run(t, fake, "agent", "run", "--no-connect")
			clitest.WantExit(t, err, clierrors.ExitConfig, given.says)

			if _, err := os.Stat("arguments"); !os.IsNotExist(err) {
				t.Errorf("the agent was started: %v", err)
			}

			wantCodexAsItWas(t, home)
		})
	}
}

func writeSettings(t *testing.T, folder, content string) {
	t.Helper()

	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(folder, "config.toml"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestCodexKeepsThePersonsOwnInstructions: work below the person's home meets their own
// settings on the way up, which are no project's.
func TestCodexKeepsThePersonsOwnInstructions(t *testing.T) {
	fake, _ := besideCodex(t)
	writeSettings(t, ".codex", `developer_instructions = "Be brief."`)

	here, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}

	if err = os.Chmod(here, 0o700); err != nil {
		t.Fatal(err)
	}

	t.Setenv("HOME", here)
	t.Setenv("CODEX_HOME", "")

	stdout, stderr, err := run(t, fake, "agent", "run", "--dry-run")
	if err != nil {
		t.Fatal(err)
	}

	clitest.WantAll(t, stderr, "the one in your own config.toml is left out of this run")
	clitest.WantAll(t, stdout, filepath.Join(".codex", "musher-dry-run.config.toml"), "Checked before the agent starts", "debug prompt-input")
}

func TestReportOfAnAgentOnCodex(t *testing.T) {
	besideCodex(t)

	api := &fakeHealthReports{}

	stdout, _, err := runAgainst(t, api, "agent", "report", "--harness", "codex", "--dry-run")

	var report client.AgentHealthReport
	if err != nil || json.Unmarshal([]byte(stdout), &report) != nil || report.Harness.Kind != "CODEX" || *report.Harness.Version != "0.163.0" {
		t.Errorf("got %q, %v", stdout, err)
	}

	for _, args := range [][]string{{"agent", "report", "--harness", "codex"}, {"agent", "link", "--harness", "codex"}} {
		_, _, err = runAgainst(t, api, args...)
		clitest.WantExit(t, err, clierrors.ExitUsage, "Musher takes no reports of an agent on Codex yet")
	}

	_, _, err = runAgainst(t, api, "agent", "report", "--harness", "gemini", "--dry-run")
	clitest.WantExit(t, err, clierrors.ExitUsage, "cannot run an agent on gemini")

	if len(api.reports) != 0 {
		t.Errorf("it sent %+v", api.reports)
	}
}

// Until Musher takes reports of Codex, what is reported without --harness stays as it was.
func TestReportStaysOfClaudeCode(t *testing.T) {
	fake, _ := besideCodex(t)

	for _, args := range [][]string{{"agent", "report", "--dry-run"}, {"agent", "link", "--dry-run"}} {
		stdout, _, err := run(t, fake, args...)
		if err != nil || !strings.Contains(stdout, `"kind":"CLAUDE_CODE"`) || !strings.Contains(stdout, "NotInstalled") {
			t.Errorf("%v: got %q, %v", args, stdout, err)
		}
	}
}
