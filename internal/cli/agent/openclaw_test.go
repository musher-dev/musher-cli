package agent

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/terminal"
	"github.com/musher-dev/musher-cli/internal/testutil/authtest"
)

// scriptedOpenClaw answers what musher asks as OpenClaw 2026.12.24 does. Two that run at
// once are an error, as they can be for a new OpenClaw. The files $OPENCLAW_HAS_* are said
// instead of an answer. A gateway keeps what it was given.
const scriptedOpenClaw = `#!/bin/sh
home="${OPENCLAW_STATE_DIR:-$OPENCLAW_USUAL_DIR}"
case "$*" in
"--version") echo "OpenClaw 2026.12.24 (f9a7b8a)"; exit ;;
esac
mkdir "$home.busy" || exit 1
trap 'rmdir "$home.busy"' EXIT
case "$*" in
"config file") echo "${OPENCLAW_CONFIG_PATH:-$home/openclaw.json}" ;;
"agents list --json")
	if [ -f "$OPENCLAW_HAS_AGENTS" ]; then cat "$OPENCLAW_HAS_AGENTS"; exit; fi
	printf '[{"id": "main", "workspace": "%s/workspace", "isDefault": true}]' "$home" ;;
"config get agents --json")
	if [ -f "$OPENCLAW_HAS_LIMITS" ]; then cat "$OPENCLAW_HAS_LIMITS"; exit; fi
	echo '{"entries": {"main": {}}, "defaults": {"bootstrapMaxChars": 30000}}' ;;
"plugins list --json")
	if [ -f "$OPENCLAW_HAS_PLUGINS" ]; then cat "$OPENCLAW_HAS_PLUGINS"; exit; fi
	echo '{"plugins": [{"id": "browser", "enabled": true}]}' ;;
"config get hooks --json")
	if [ -f "$OPENCLAW_HAS_HOOKS" ]; then cat "$OPENCLAW_HAS_HOOKS"; exit; fi
	echo '{"ok": false, "error": {"message": "Config path is valid but unset: hooks."}}'; exit 1 ;;
"config get hooks.internal.entries.bootstrap-extra-files --json")
	if [ -f "$OPENCLAW_HAS_HOOK" ]; then cat "$OPENCLAW_HAS_HOOK"; exit; fi
	sed -n '/bootstrap-extra-files/,/}/p' "$OPENCLAW_CONFIG_PATH" | sed '1s/.*/{/' ;;
gateway*)
	printf '%s\n' "$@" > arguments; env > environment; cp "${OPENCLAW_CONFIG_PATH:-$home/openclaw.json}" settings
	[ ! -f "$home/workspace/.musher-agent/AGENTS.md" ] || cat "$home/workspace/.musher-agent/AGENTS.md" > briefing ;;
*) exit 2 ;;
esac
`

// besideOpenClaw gives the command a machine with the agent Balto and a person's OpenClaw,
// and no other harness. It answers the platform, and OpenClaw's folder.
func besideOpenClaw(t *testing.T, settings string) (fake *authtest.AgentPlatform, home string) {
	t.Helper()

	if runtime.GOOS == "windows" {
		t.Skip("the fake openclaw is a shell script")
	}

	fake = newLinkPlatform(t, baltoSpec+"  charter: Balto never deploys.\n  parts: {harness: {name: OpenClaw}}\n")

	// What OpenClaw prints is the path that it was given, with no link resolved.
	person, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	bin, home := t.TempDir(), filepath.Join(person, ".openclaw")

	if err := os.MkdirAll(filepath.Join(home, "workspace"), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.Chmod(person, 0o700); err != nil {
		t.Fatal(err)
	}

	for path, content := range map[string]string{
		filepath.Join(bin, "openclaw"): scriptedOpenClaw, filepath.Join(home, "openclaw.json"): settings,
		filepath.Join(home, "workspace", "AGENTS.md"): "theirs",
	} {
		if err := os.WriteFile(path, []byte(content), 0o700); err != nil {
			t.Fatal(err)
		}
	}

	t.Setenv("PATH", bin+string(os.PathListSeparator)+"/usr/bin"+string(os.PathListSeparator)+"/bin")
	// Not HOME: the keychain of a Mac waits for one that is not in another home.
	t.Setenv("OPENCLAW_STATE_DIR", home)

	for _, name := range []string{"OPENCLAW_CONFIG_PATH", "OPENCLAW_INCLUDE_ROOTS", "OPENCLAW_HAS_AGENTS", "OPENCLAW_HAS_PLUGINS", "OPENCLAW_HAS_HOOK", "OPENCLAW_HAS_HOOKS", "OPENCLAW_HAS_LIMITS"} {
		t.Setenv(name, "")
	}

	return fake, home
}

// openClawSays makes the fake answer something else.
func openClawSays(t *testing.T, variable, answer string) {
	t.Helper()

	file := filepath.Join(t.TempDir(), "answer")
	if err := os.WriteFile(file, []byte(answer), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Setenv(variable, file)
}

// wantOpenClawAsItWas checks that a run left the person's files as it found them.
func wantOpenClawAsItWas(t *testing.T, home, settings string) {
	t.Helper()

	entries, err := os.ReadDir(filepath.Join(home, "workspace"))
	if err != nil || len(entries) != 1 {
		t.Errorf("the workspace holds %v, %v", entries, err)
	}

	if content := wantFile(t, filepath.Join(home, "openclaw.json"), settings); content != settings {
		t.Errorf("openclaw.json holds %q", content)
	}

	wantNoRuns(t)
}

func TestAgentRunOnOpenClaw(t *testing.T) {
	const settings = "{gateway: {mode: 'local'}}"

	fake, home := besideOpenClaw(t, settings)
	fake.SignIn(t)

	stdout, stderr, err := run(t, fake, "agent", "run", "--", "--port", "19001; $(x)")
	if err != nil || stdout != "" {
		t.Fatalf("got %q, %q, %v", stdout, stderr, err)
	}

	wantFile(t, "briefing", "You are Balto", "OpenClaw 2026.12.24", "Balto never deploys.")
	wantFile(t, "arguments", "gateway\n--port\n19001; $(x)\n")
	wantFile(t, "environment", "\nMUSHER_AGENT_BRIEFED=balto\n", "\nOPENCLAW_INCLUDE_ROOTS="+home+"\n", "\nOPENCLAW_NO_RESPAWN=1\n")
	wantFile(t, "settings", `"$include": "`+filepath.Join(home, "openclaw.json")+`"`, `"bootstrapMaxChars": 20000`)
	wantOpenClawAsItWas(t, home, settings)

	clitest.WantAll(t, stderr, "runs on OpenClaw 2026.12.24, signed in to Musher\n", "Musher takes no reports of an agent on OpenClaw yet")

	// The platform knows no such harness yet.
	if strings.Contains(fake.Calls(), healthPath) {
		t.Errorf("it was reported: %s", fake.Calls())
	}
}

// TestOpenClawKeepsThePersonsLimit: it is asked for only where the settings may state one.
func TestOpenClawKeepsThePersonsLimit(t *testing.T) {
	for _, settings := range []string{"{agents: {defaults: {bootstrapMaxChars: 30000}}}", "{$include: './more.json5'}"} {
		fake, _ := besideOpenClaw(t, settings)

		if _, stderr, err := run(t, fake, "agent", "run", "--no-connect"); err != nil {
			t.Fatalf("%q, %v", stderr, err)
		}

		wantFile(t, "settings", `"bootstrapMaxChars": 30000`)
	}
}

func TestOpenClawLeavesOutFilesOfAnOlderName(t *testing.T) {
	fake, _ := besideOpenClaw(t, `{hooks: {internal: {entries: {"bootstrap-extra-files": {patterns: ["x/AGENTS.md"]}}}}}`)

	stdout, stderr, err := run(t, fake, "agent", "run", "--dry-run")
	if err != nil {
		t.Fatal(err)
	}

	clitest.WantAll(t, stderr, "are left out of this run")
	clitest.WantAll(t, stdout, "openclaw gateway", filepath.Join("workspace", ".musher-agent", "AGENTS.md"), "Checked before the agent starts")
}

// TestOpenClawIsNotStartedUntold: whatever keeps the charter from the agent keeps the agent
// from starting.
func TestOpenClawIsNotStartedUntold(t *testing.T) {
	says := func(variable, answer string) func(*testing.T, string) {
		return func(t *testing.T, _ string) {
			t.Helper()
			openClawSays(t, variable, answer)
		}
	}

	const settings = "{}"

	for name, given := range map[string]struct {
		change func(t *testing.T, home string)
		says   string
	}{
		"it has two agents":            {says("OPENCLAW_HAS_AGENTS", `[{"id": "main"}, {"id": "second"}]`), "OpenClaw has 2 agents here"},
		"it does not list them":        {says("OPENCLAW_HAS_AGENTS", "error"), "OpenClaw did not say how it is set up here"},
		"its Codex plugin is on":       {says("OPENCLAW_HAS_PLUGINS", `{"plugins": [{"id": "codex", "enabled": true}]}`), "OpenClaw's Codex plugin is on"},
		"other settings hide the hook": {says("OPENCLAW_HAS_HOOK", `{"enabled": false}`), "OpenClaw would not tell the agent its charter"},
		"it does not list its plugins": {says("OPENCLAW_HAS_PLUGINS", "{}"), "OpenClaw did not say how it is set up here"},
		"its settings are elsewhere": {func(t *testing.T, home string) {
			t.Helper()
			t.Setenv("OPENCLAW_USUAL_DIR", home)
			t.Setenv("OPENCLAW_STATE_DIR", "")
			t.Setenv("OPENCLAW_CONFIG_PATH", filepath.Join(t.TempDir(), "openclaw.json"))
		}, "outside the folder where OpenClaw keeps all else"},
		"its settings are not a whole path": {func(t *testing.T, _ string) {
			t.Helper()
			t.Setenv("OPENCLAW_CONFIG_PATH", "openclaw.json")
		}, "have to be whole paths"},
		"it is not set up": {func(t *testing.T, home string) {
			t.Helper()
			t.Setenv("OPENCLAW_CONFIG_PATH", filepath.Join(home, "none.json"))
		}, "OpenClaw is not set up here"},
		"others can write in the workspace": {func(t *testing.T, home string) {
			t.Helper()

			if err := os.Chmod(filepath.Join(home, "workspace"), 0o770); err != nil {
				t.Fatal(err)
			}
		}, "cannot be kept safely where OpenClaw reads it"},
		"it is not installed": {func(t *testing.T, _ string) {
			t.Helper()
			t.Setenv("PATH", "/usr/bin:/bin")
		}, "openclaw is not on the PATH"},
	} {
		t.Run(name, func(t *testing.T) {
			fake, home := besideOpenClaw(t, settings)
			given.change(t, home)

			_, _, err := run(t, fake, "agent", "run", "--no-connect")
			clitest.WantExit(t, err, clierrors.ExitConfig, given.says)

			if _, err := os.Stat("arguments"); !os.IsNotExist(err) {
				t.Errorf("the agent was started: %v", err)
			}

			wantOpenClawAsItWas(t, home, settings)
		})
	}
}

// TestOpenClawKeepsThePersonsFolder: on a usual machine no variable names it, and OpenClaw
// would look for a person's skills and plugins beside the settings of the run, which are
// removed with it.
func TestOpenClawKeepsThePersonsFolder(t *testing.T) {
	for name, change := range map[string]func(t *testing.T, home string){
		"nothing names it": func(*testing.T, string) {},
		"its settings are named": func(t *testing.T, home string) {
			t.Helper()
			t.Setenv("OPENCLAW_CONFIG_PATH", filepath.Join(home, "openclaw.json"))
		},
		"its settings are named through a link": func(t *testing.T, home string) {
			t.Helper()

			link := filepath.Join(t.TempDir(), "link")
			if err := os.Symlink(home, link); err != nil {
				t.Fatal(err)
			}

			t.Setenv("OPENCLAW_CONFIG_PATH", filepath.Join(link, "openclaw.json"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			fake, home := besideOpenClaw(t, "{}")
			t.Setenv("OPENCLAW_USUAL_DIR", home)
			t.Setenv("OPENCLAW_STATE_DIR", "")
			change(t, home)

			if _, stderr, err := run(t, fake, "agent", "run", "--no-connect"); err != nil {
				t.Fatalf("%q, %v", stderr, err)
			}

			wantFile(t, "environment", "\nOPENCLAW_STATE_DIR="+home+"\n")
			wantFile(t, "settings", `"$include": "`+filepath.Join(home, "openclaw.json")+`"`, `"workspace": "`+filepath.Join(home, "workspace")+`"`)
			wantOpenClawAsItWas(t, home, "{}")
		})
	}
}

// TestStoppedWhileOpenClawIsAsked: what fails because of that is not OpenClaw's fault.
func TestStoppedWhileOpenClawIsAsked(t *testing.T) {
	_, home := besideOpenClaw(t, "{}")

	ctx, stop := context.WithCancel(t.Context())
	stop()

	err := newStarter(nil, false).start(ctx, output.NewWriter(io.Discard, io.Discard, &terminal.Info{}), &runFlags{alone: true})
	clitest.WantExit(t, err, clierrors.ExitInterrupted, "Interrupted")
	wantOpenClawAsItWas(t, home, "{}")
}

const (
	toldByTheirs = `{"internal": {"enabled": true, "entries": {"bootstrap-extra-files": {"enabled": true, "paths": [".musher-agent/AGENTS.md"]}}}}`
	roomInTheirs = `{"defaults": {"contextInjection": "always", "bootstrapMaxChars": 60000, "bootstrapTotalMaxChars": 1000000}}`
)

// TestOpenClawOnItsOwnSettings: a run changes nothing of how OpenClaw finds them, so that
// their owner can change them meanwhile.
func TestOpenClawOnItsOwnSettings(t *testing.T) {
	fake, home := besideOpenClaw(t, "{}")
	openClawSays(t, "OPENCLAW_HAS_HOOKS", toldByTheirs)
	openClawSays(t, "OPENCLAW_HAS_LIMITS", roomInTheirs)

	_, stderr, err := run(t, fake, "agent", "run", "--no-connect", "--keep-settings")
	if err != nil {
		t.Fatalf("%q, %v", stderr, err)
	}

	clitest.WantAll(t, stderr, "runs on OpenClaw 2026.12.24, told its charter, ")
	wantFile(t, "briefing", "Balto never deploys.")

	environment := wantFile(t, "environment", "\nMUSHER_AGENT_BRIEFED=balto\n", "\nOPENCLAW_STATE_DIR="+home+"\n", "\nOPENCLAW_NO_RESPAWN=1\n")
	if !strings.Contains(environment, "\nOPENCLAW_CONFIG_PATH=\n") || !strings.Contains(environment, "\nOPENCLAW_INCLUDE_ROOTS=\n") {
		t.Errorf("the run names other settings: %s", environment)
	}

	wantOpenClawAsItWas(t, home, "{}")
}

// TestOpenClawOnItsOwnSettingsElsewhere: with settings that are mounted, OpenClaw uses their
// folder and its usual one, and goes on to.
func TestOpenClawOnItsOwnSettingsElsewhere(t *testing.T) {
	fake, home := besideOpenClaw(t, "{}")
	openClawSays(t, "OPENCLAW_HAS_HOOKS", toldByTheirs)
	openClawSays(t, "OPENCLAW_HAS_LIMITS", roomInTheirs)

	mounted := filepath.Join(t.TempDir(), "openclaw.json")
	if err := os.WriteFile(mounted, []byte("{mounted: true}"), 0o400); err != nil {
		t.Fatal(err)
	}

	t.Setenv("OPENCLAW_USUAL_DIR", home)
	t.Setenv("OPENCLAW_STATE_DIR", "")
	t.Setenv("OPENCLAW_CONFIG_PATH", mounted)

	_, stderr, err := run(t, fake, "agent", "run", "--no-connect", "--keep-settings")
	if err != nil {
		t.Fatalf("%q, %v", stderr, err)
	}

	clitest.WantAll(t, stderr, ", told its charter, ")
	wantFile(t, "settings", "{mounted: true}")
	wantFile(t, "environment", "\nOPENCLAW_CONFIG_PATH="+mounted+"\n", "\nOPENCLAW_STATE_DIR=\n")
	wantOpenClawAsItWas(t, home, "{}")
}

// TestOpenClawThatItsOwnerKeepsUntold is started all the same, and says so first.
func TestOpenClawThatItsOwnerKeepsUntold(t *testing.T) {
	fake, home := besideOpenClaw(t, "{}")
	openClawSays(t, "OPENCLAW_HAS_LIMITS", roomInTheirs)
	openClawSays(t, "OPENCLAW_HAS_AGENTS", `[{"id": "second", "workspace": "/x"}, {"id": "main", "workspace": "`+filepath.Join(home, "workspace")+`", "isDefault": true}]`)

	_, stderr, err := run(t, fake, "agent", "run", "--no-connect", "--keep-settings")
	if err != nil {
		t.Fatalf("%q, %v", stderr, err)
	}

	clitest.WantAll(t, stderr, "runs on OpenClaw 2026.12.24, NOT told its charter, ", "bootstrap-extra-files is not on", "Only main, its default one, is this agent")
	wantFile(t, "environment", "\nMUSHER_AGENT_BRIEFED=\n")
}

func TestOnlyOpenClawKeepsItsSettings(t *testing.T) {
	fake := newLinkPlatform(t, baltoSpec)
	besideClaude(t)

	_, _, err := run(t, fake, "agent", "run", "--no-connect", "--harness", "claude-code", "--keep-settings")
	clitest.WantExit(t, err, clierrors.ExitUsage, "--keep-settings is for OpenClaw alone")
}
