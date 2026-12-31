package script_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

// scriptedClaude is a Claude Code that answers what musher asks it, and otherwise does
// what its last argument says, in the language of sh. `musher agent run` passes that on
// as it is, so each test says after -- what the harness does.
const scriptedClaude = `#!/bin/sh
case "$1" in
--version) echo "2.1.354 (Claude Code)"; exit ;;
auth) echo '{"loggedIn": true}'; exit ;;
agents) echo '[]'; exit ;;
esac
for does; do :; done
eval "$does"
`

const atlasSpec = `specVersion: v2
kind: AGENT
metadata: {slug: atlas}
spec:
  profile: {displayName: Atlas}
  charter: Atlas never deploys.
  parts: {harness: {name: Claude Code}}
`

// machine is a home with an agent and a harness on it.
type machine struct {
	home string
	env  []string
}

// newMachine makes one. What is set is added to its environment.
func newMachine(t *testing.T, set ...string) *machine {
	t.Helper()

	if runtime.GOOS == "windows" {
		t.Skip("the fake claude is a shell script")
	}

	home := t.TempDir()

	// Nobody else may write above the files of a run, whatever the umask is.
	if err := os.Chmod(home, 0o700); err != nil {
		t.Fatal(err)
	}

	for _, folder := range []string{"bin", "atlas"} {
		if err := os.Mkdir(filepath.Join(home, folder), 0o700); err != nil {
			t.Fatal(err)
		}
	}

	for name, content := range map[string]string{"bin/claude": scriptedClaude, "atlas/agent.yaml": atlasSpec} {
		if err := os.WriteFile(filepath.Join(home, name), []byte(content), 0o700); err != nil {
			t.Fatal(err)
		}
	}

	made := &machine{home: home}

	// In CI nobody is asked anything, and a test plays a person.
	for _, each := range os.Environ() {
		if name, _, _ := strings.Cut(each, "="); name != "CI" && name != "MUSHER_NO_INPUT" {
			made.env = append(made.env, each)
		}
	}

	made.env = append(made.env, "HOME="+home, "PATH="+filepath.Join(home, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"),
		"MUSHER_RUNTIME_DIR="+filepath.Join(home, "run"))

	for _, kind := range []string{"CONFIG", "DATA", "CACHE", "STATE"} {
		made.env = append(made.env, "MUSHER_"+kind+"_HOME="+filepath.Join(home, strings.ToLower(kind)))
	}

	made.env = append(made.env, set...)

	return made
}

// command is a program that runs in the home of a machine.
func (m *machine) command(t *testing.T, name string, args ...string) *exec.Cmd {
	t.Helper()

	cmd := exec.CommandContext(t.Context(), name, args...)
	cmd.Dir, cmd.Env = m.home, m.env

	return cmd
}

// create makes an empty file, which a harness can wait for.
func (m *machine) create(t *testing.T, name string) {
	t.Helper()

	if err := os.WriteFile(filepath.Join(m.home, name), nil, 0o600); err != nil {
		t.Error(err)
	}
}

// waitsFor is what a harness does to wait until a test creates a file.
func waitsFor(name string) string { return "until [ -f " + name + " ]; do sleep 0.05; done; " }

// wantNoRuns checks that no run left its briefing behind.
func (m *machine) wantNoRuns(t *testing.T) {
	t.Helper()

	left, err := filepath.Glob(filepath.Join(m.home, "run", "agent", "runs", "*"))
	if err != nil || len(left) > 0 {
		t.Errorf("left behind: %v, %v", left, err)
	}
}

// eventually waits until something is so.
func eventually(t *testing.T, what string, isSo func() bool) {
	t.Helper()

	for limit := time.Now().Add(30 * time.Second); !isSo(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(limit) {
			t.Fatalf("it never came to this: %s", what)
		}
	}
}

// TestAgentRun runs the real binary around a harness, without a terminal: how it ends,
// what it says, and that being told to stop reaches the harness.
func TestAgentRun(t *testing.T) {
	t.Parallel()
	forEachEdition(t, agentRuns)
}

func agentRuns(t *testing.T, _, binary string) {
	t.Helper()

	const (
		begins  = "Atlas from atlas/agent.yaml runs on Claude Code 2.1.354, not connected to Musher\n"
		traps   = `trap 'echo "got TERM"; exit 9' TERM; trap 'echo "got HUP"; exit 9' HUP; echo ready; `
		forever = "while :; do sleep 0.05; done"
	)

	for name, given := range map[string]struct {
		does string
		// tell is sent to musher alone, once the harness is ready.
		tell   syscall.Signal
		exit   int
		stdout string
		says   string
	}{
		"it ends well":            {does: `cat "$2"; exit 0`, stdout: "Atlas never deploys.", says: begins},
		"it fails":                {does: "exit 3", exit: 6, says: begins + "✗ Claude Code ended with exit code 3\n"},
		"musher is told to stop":  {does: traps + forever, tell: syscall.SIGTERM, stdout: "ready\ngot TERM\n", says: begins},
		"the terminal goes away":  {does: traps + forever, tell: syscall.SIGHUP, stdout: "ready\ngot HUP\n", says: begins},
		"musher alone gets a ^C":  {does: `trap 'echo "got INT"' INT; echo ready; ` + waitsFor("go"), tell: syscall.SIGINT, stdout: "ready\n", says: begins},
		"it lets the signal kill": {does: "echo ready; " + forever, tell: syscall.SIGTERM, stdout: "ready\n", says: begins},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			here := newMachine(t)

			var stdout, stderr output

			running := here.command(t, binary, "agent", "run", "atlas", "--no-connect", "--", given.does)
			running.Stdout, running.Stderr = stdout.file(t), stderr.file(t)

			if err := running.Start(); err != nil {
				t.Fatal(err)
			}

			if given.tell != 0 {
				eventually(t, "the harness is ready", func() bool { return strings.Contains(stdout.read(t), "ready") })

				if err := running.Process.Signal(given.tell); err != nil {
					t.Error(err)
				}

				if given.tell == syscall.SIGINT {
					time.Sleep(200 * time.Millisecond)
					here.create(t, "go")
				}
			}

			// The exit code is what is looked at, and Wait only repeats it.
			_ = running.Wait()

			if got := running.ProcessState.ExitCode(); got != given.exit {
				t.Errorf("exit code = %d, want %d", got, given.exit)
			}

			if got := stdout.read(t); !strings.Contains(got, given.stdout) || (strings.HasPrefix(given.stdout, "ready") && got != given.stdout) {
				t.Errorf("stdout = %q, want %q", got, given.stdout)
			}

			if got := stderr.read(t); strings.TrimPrefix(got, "ℹ ") != given.says {
				t.Errorf("stderr = %q, want %q", got, given.says)
			}

			here.wantNoRuns(t)
		})
	}

	// As in a container that was given no spec, and gives it a time of its own to stop.
	t.Run("there is no spec", func(t *testing.T) {
		t.Parallel()

		here := newMachine(t)

		var stdout, stderr output

		running := here.command(t, binary, "agent", "run", "none.yaml", "--allow-no-spec", "--harness", "claude-code",
			"--stop-timeout", "1s", "--", "trap '' TERM; echo ready; "+forever)
		running.Stdout, running.Stderr = stdout.file(t), stderr.file(t)

		if err := running.Start(); err != nil {
			t.Fatal(err)
		}

		eventually(t, "the harness is ready", func() bool { return strings.Contains(stdout.read(t), "ready") })

		if err := running.Process.Signal(syscall.SIGTERM); err != nil {
			t.Error(err)
		}

		_ = running.Wait()

		want := "No spec was given (none.yaml is not there), so Claude Code 2.1.354 runs as it is, and is told no charter\n" +
			"✗ Claude Code did not stop within 1s and was killed\n"
		if got := strings.TrimPrefix(stderr.read(t), "ℹ "); got != want || running.ProcessState.ExitCode() != 6 {
			t.Errorf("exit code %d, stderr = %q, want %q", running.ProcessState.ExitCode(), got, want)
		}

		here.wantNoRuns(t)
	})

	t.Run("there is no harness", func(t *testing.T) {
		t.Parallel()

		here := newMachine(t, "PATH="+t.TempDir())
		running := here.command(t, binary, "agent", "run", "atlas")

		said, _ := running.CombinedOutput()
		if running.ProcessState.ExitCode() != 4 || !bytes.Contains(said, []byte("claude is not on the PATH, so the agent was not started")) {
			t.Errorf("exit code %d, %q", running.ProcessState.ExitCode(), said)
		}

		here.wantNoRuns(t)
	})

	t.Run("Musher is told", func(t *testing.T) {
		t.Parallel()

		url, reports := agentPlatform(t, 200, `{"inForceUntil": "2026-12-26T14:05:00Z", "nextReportAfterSeconds": 60}`)
		here := newMachine(t, "MUSHER_API_KEY=mush_test", "MUSHER_API_URL="+url)

		var stderr output

		running := here.command(t, binary, "agent", "run", "atlas", "--", waitsFor("go"))
		running.Stderr = stderr.file(t)

		if err := running.Start(); err != nil {
			t.Fatal(err)
		}

		select {
		case report := <-reports:
			if harness, _ := report["harness"].(map[string]any); harness["version"] != "2.1.354" {
				t.Errorf("it reported %v", report)
			}
		case <-time.After(time.Minute):
			t.Error("it sent nothing")
		}

		here.create(t, "go")

		if err := running.Wait(); err != nil {
			t.Error(err)
		}

		if got := stderr.read(t); !strings.HasSuffix(got, "runs on Claude Code 2.1.354, connected to Musher\n") || strings.Count(got, "\n") != 1 {
			t.Errorf("stderr = %q", got)
		}
	})
}

// output is a file that a program writes to, as a harness needs one, and a test reads
// meanwhile.
type output struct{ path string }

func (o *output) file(t *testing.T) *os.File {
	t.Helper()

	o.path = filepath.Join(t.TempDir(), "output")

	file, err := os.Create(o.path)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = file.Close() })

	return file
}

func (o *output) read(t *testing.T) string {
	t.Helper()

	content, err := os.ReadFile(o.path)
	if err != nil {
		t.Fatal(err)
	}

	return string(content)
}
