package agent

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/paths"
	"github.com/musher-dev/musher-cli/internal/testutil/authtest"
)

// scriptedHermes keeps what it was given, as Hermes 1.1.0 is started.
const scriptedHermes = `#!/bin/sh
case "$*" in
"--version") echo "Hermes Agent v1.1.0 (2026.9.24) · upstream 064c0c9d" ;;
*)
	printf '%s\n' "$@" > arguments; env > environment; rm -f briefing
	[ ! -f "$HERMES_HOME/.musher-agent/briefing.md" ] || cat "$HERMES_HOME/.musher-agent/briefing.md" > briefing
	cat "$CHARTER_NOTE" > note
	[ -z "$HARNESS_WAITS_FOR" ] || until [ -f "$HARNESS_WAITS_FOR" ]; do sleep 0.05; done ;;
esac
`

func besideHermes(t *testing.T) (fake *authtest.AgentPlatform, home string) {
	t.Helper()

	if runtime.GOOS == "windows" {
		t.Skip("the fake hermes is a shell script")
	}

	fake = newLinkPlatform(t, baltoSpec+"  charter: Balto never deploys.\n  parts: {harness: {name: Hermes}}\n")

	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	if err = os.Chmod(home, 0o700); err != nil {
		t.Fatal(err)
	}

	bin := t.TempDir()
	if err = os.WriteFile(filepath.Join(bin, "hermes"), []byte(scriptedHermes), 0o700); err != nil {
		t.Fatal(err)
	}

	t.Setenv("PATH", bin+string(os.PathListSeparator)+"/usr/bin"+string(os.PathListSeparator)+"/bin")
	t.Setenv("HERMES_HOME", home)
	t.Setenv("HERMES_MANAGED_DIR", "")

	note, err := paths.AgentCharterFile()
	if err != nil {
		t.Fatal(err)
	}

	t.Setenv("CHARTER_NOTE", note)

	return fake, home
}

func TestAgentRunOnHermes(t *testing.T) {
	fake, home := besideHermes(t)
	left := filepath.Join(home, ".musher-agent")

	if _, stderr, err := run(t, fake, "agent", "run", "--no-connect", "--", "chat", "-q", "hello"); err != nil {
		t.Fatalf("%q, %v", stderr, err)
	}

	wantFile(t, "arguments", "--cli\nchat\n-q\nhello\n")
	wantFile(t, "environment", "Balto never deploys.")

	if _, err := os.Stat("briefing"); !os.IsNotExist(err) {
		t.Errorf("a terminal has the briefing in a file: %v", err)
	}

	if _, stderr, err := run(t, fake, "agent", "run", "--no-connect", "--", "gateway", "run"); err != nil {
		t.Fatalf("%q, %v", stderr, err)
	}

	wantFile(t, "arguments", "gateway\nrun\n--no-supervise\n--external-supervisor\n")
	wantFile(t, "environment", "Balto never deploys.")
	wantFile(t, "briefing", "Balto never deploys.")

	if note := wantFile(t, "note", `"state":"TOLD","reason":null`); strings.Contains(note, "Balto") {
		t.Errorf("the note has words of the charter: %s", note)
	}

	for _, gone := range []string{left, os.Getenv("CHARTER_NOTE")} {
		if _, err := os.Stat(gone); !os.IsNotExist(err) {
			t.Errorf("%s outlived the run: %v", gone, err)
		}
	}

	_, _, err := run(t, fake, "agent", "run", "--no-connect", "--", "--continue")
	clitest.WantExit(t, err, clierrors.ExitUsage, "might not be told its charter")
}

func TestAgentRunReportsHermes(t *testing.T) {
	fake, _ := besideHermes(t)
	fake.SignIn(t)
	endsOnceReported(t, fake)

	_, stderr, err := run(t, fake, "agent", "run")
	if err != nil {
		t.Fatalf("%q, %v", stderr, err)
	}

	clitest.WantAll(t, stderr, "runs on Hermes 1.1.0, connected to Musher\n")
	wantReports(t, fake, 1)
}

// TestHermesWithoutASpecIsToldNothing: neither a run that was killed nor whoever started
// musher hands it a charter.
func TestHermesWithoutASpecIsToldNothing(t *testing.T) {
	fake, home := besideHermes(t)
	left := filepath.Join(home, ".musher-agent")

	if err := os.Mkdir(left, 0o700); err != nil {
		t.Fatal(err)
	}

	for name, content := range map[string]string{".lock": "", "briefing.md": "An earlier charter."} {
		if err := os.WriteFile(filepath.Join(left, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	t.Setenv("HERMES_EPHEMERAL_SYSTEM_PROMPT", "Another charter.")

	absent := filepath.Join(t.TempDir(), "none.yaml")

	_, stderr, err := run(t, fake, "agent", "run", absent, "--allow-no-spec", "--harness", "hermes", "--", "gateway", "run")
	if err != nil {
		t.Fatalf("%q, %v", stderr, err)
	}

	if !strings.Contains(stderr, "new conversations are told no charter") || !strings.Contains(stderr, "left its charter in") {
		t.Errorf("it said %q", stderr)
	}

	wantFile(t, "arguments", "gateway\nrun\n")
	wantFile(t, "note", `"state":"UNKNOWN"`)

	if content := wantFile(t, "environment", "HERMES_EPHEMERAL_SYSTEM_PROMPT=\n"); strings.Contains(content, "Another charter.") {
		t.Error("it was told the charter of whoever started musher")
	}

	if _, err := os.Stat("briefing"); !os.IsNotExist(err) {
		t.Errorf("it found the earlier charter: %v", err)
	}
}

// TestHermesIsNotStartedUntold: what these files say counts for more than what Hermes is
// started with.
func TestHermesIsNotStartedUntold(t *testing.T) {
	fake, home := besideHermes(t)
	managed := t.TempDir()
	t.Setenv("HERMES_MANAGED_DIR", managed)

	work := filepath.Join(home, "profiles", "work")
	if err := os.MkdirAll(work, 0o700); err != nil {
		t.Fatal(err)
	}

	write := func(file, content string) {
		t.Helper()

		if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	write(filepath.Join(home, ".env"), "API_SERVER_KEY=x\n")
	write(filepath.Join(home, "active_profile"), "work\n")

	if _, stderr, err := run(t, fake, "agent", "run", "--no-connect"); err != nil {
		t.Fatalf("with other lines in its .env: %q, %v", stderr, err)
	}

	if err := os.Remove("arguments"); err != nil {
		t.Fatal(err)
	}

	for _, file := range []string{
		filepath.Join(home, ".env"), filepath.Join(home, "config.yaml"), filepath.Join(work, ".env"), filepath.Join(managed, ".env"),
	} {
		write(file, "HERMES_EPHEMERAL_SYSTEM_PROMPT=\n")

		for _, own := range [][]string{{"chat"}, {"gateway", "run"}} {
			_, _, err := run(t, fake, append([]string{"agent", "run", "--no-connect", "--"}, own...)...)
			clitest.WantExit(t, err, clierrors.ExitConfig, file)
		}

		write(file, "")
	}

	if _, err := os.Stat("arguments"); !os.IsNotExist(err) {
		t.Errorf("it was started: %v", err)
	}
}
