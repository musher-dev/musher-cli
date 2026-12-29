//go:build unix

package script_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"

	"github.com/musher-dev/musher-cli/internal/testutil/authtest"
)

// screen is a pseudo-terminal, with a program that has it.
type screen struct {
	t      *testing.T
	cmd    *exec.Cmd
	keys   *os.File
	closed chan struct{}

	mu    sync.Mutex
	shown strings.Builder
}

// onScreen starts a program in a terminal of its own, whose Ctrl-C it then gets.
func onScreen(t *testing.T, cmd *exec.Cmd) *screen {
	t.Helper()

	keys, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 50, Cols: 200})
	if err != nil {
		t.Fatal(err)
	}

	made := &screen{t: t, cmd: cmd, keys: keys, closed: make(chan struct{})}

	go func() {
		defer close(made.closed)

		for part := make([]byte, 4096); ; {
			count, err := keys.Read(part)

			made.mu.Lock()
			made.shown.Write(part[:count])
			made.mu.Unlock()

			// Linux says that the last program has gone with an error.
			if err != nil {
				return
			}
		}
	}()

	t.Cleanup(func() {
		_ = keys.Close()
		// A test that failed can leave a harness that waits, and all that is in the session.
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	})

	return made
}

func (s *screen) text() string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return strings.ReplaceAll(s.shown.String(), "\r\n", "\n")
}

// wait waits until the terminal shows a text so often.
func (s *screen) wait(text string, times int) {
	s.t.Helper()

	for limit := time.Now().Add(30 * time.Second); strings.Count(s.text(), text) < times; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(limit) {
			s.t.Fatalf("the terminal shows %q, want %q %d times", s.text(), text, times)
		}
	}
}

func (s *screen) press(keys string) {
	s.t.Helper()

	if _, err := s.keys.WriteString(keys); err != nil {
		s.t.Fatal(err)
	}
}

const (
	ctrlC = "\x03"
	ctrlZ = "\x1a"
)

// exitCode waits until the program ends, and until all it wrote has been read.
func (s *screen) exitCode() int {
	s.t.Helper()

	ended := make(chan struct{})

	go func() {
		defer close(ended)

		_ = s.cmd.Wait() // the exit code is what is looked at
	}()

	select {
	case <-ended:
	case <-time.After(30 * time.Second):
		s.t.Fatalf("it did not end. The terminal shows %q", s.text())
	}

	<-s.closed

	return s.cmd.ProcessState.ExitCode()
}

func TestAgentRunInATerminal(t *testing.T) {
	t.Parallel()
	forEachEdition(t, func(t *testing.T, _, binary string) {
		t.Helper()

		run := func(t *testing.T, does string) (*machine, *screen) {
			t.Helper()

			here := newMachine(t)

			return here, onScreen(t, here.command(t, binary, "agent", "run", "atlas", "--no-connect", "--", does))
		}

		t.Run("the harness gets each Ctrl-C once", func(t *testing.T) {
			t.Parallel()

			here, screen := run(t, `trap 'echo "got it"' INT; echo ready; `+waitsFor("go")+"exit 3")
			screen.wait("ready", 1)

			for times := range 3 {
				screen.press(ctrlC)
				screen.wait("got it", times+1)
				// One that was passed on as well would be there by then.
				time.Sleep(200 * time.Millisecond)

				if got := strings.Count(screen.text(), "got it"); got != times+1 {
					t.Fatalf("the harness got %d after %d times Ctrl-C", got, times+1)
				}
			}

			here.create(t, "go")

			if code := screen.exitCode(); code != 6 || !strings.Contains(screen.text(), "Claude Code ended with exit code 3") {
				t.Errorf("exit code %d, and the terminal shows %q", code, screen.text())
			}

			here.wantNoRuns(t)
		})

		t.Run("Ctrl-C ends a harness that lets it", func(t *testing.T) {
			t.Parallel()

			here, screen := run(t, "echo ready; "+waitsFor("go"))
			screen.wait("ready", 1)
			screen.press(ctrlC)

			if code := screen.exitCode(); code != 130 || !strings.Contains(screen.text(), "Claude Code was interrupted") {
				t.Errorf("exit code %d, and the terminal shows %q", code, screen.text())
			}

			here.wantNoRuns(t)
		})

		t.Run("the terminal closes", func(t *testing.T) {
			t.Parallel()

			// There is no terminal to write to after that, so it says what it got in a file. It
			// goes on writing until then, because the terminal closes only once the reader of
			// this test has something to read.
			here, screen := run(t, `trap 'echo "got it" >> hangup' HUP; echo ready; until [ -f hangup ]; do echo .; sleep 0.05; done; sleep 0.3`)
			screen.wait("ready", 1)

			if err := screen.keys.Close(); err != nil {
				t.Fatal(err)
			}

			if code := screen.exitCode(); code != 0 {
				t.Errorf("exit code %d", code)
			}

			if got, err := os.ReadFile(filepath.Join(here.home, "hangup")); err != nil || string(got) != "got it\n" {
				t.Errorf("the harness got %q, %v", got, err)
			}

			here.wantNoRuns(t)
		})
	})
}

// TestAgentRunIsSuspended runs musher from a shell with job control. When the harness is
// suspended, in whatever way, the shell has to get its terminal back, and one fg has to
// be enough to go on.
func TestAgentRunIsSuspended(t *testing.T) {
	t.Parallel()

	const (
		runs = `set -m; "$MUSHER" agent run atlas --no-connect -- "$DOES"; echo "the shell is back"; `
		ends = `fg; echo "ended with $?"`
	)

	forEachEdition(t, func(t *testing.T, _, binary string) {
		t.Helper()

		for name, given := range map[string]struct {
			does, shell string
			press       string
		}{
			// As a program does that reads its keys itself.
			"it stops itself":          {does: "kill -STOP $$; echo resumed", shell: runs + ends},
			"it stops its whole group": {does: "kill -STOP 0; echo resumed", shell: runs + ends},
			"the terminal stops both":  {does: "echo ready; " + waitsFor("go") + "echo resumed", shell: runs + "touch go; " + ends, press: ctrlZ},
			// The harness was woken twice before it stops again.
			"once more after bg and fg": {
				does:  "kill -STOP $$; " + waitsFor("go") + "kill -STOP $$; echo resumed",
				shell: runs + `bg; sleep 0.5; (sleep 0.5; touch go) & fg %1; echo "the shell is back again"; fg %1; echo "ended with $?"`,
			},
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()

				here := newMachine(t, "MUSHER="+binary, "DOES="+given.does)
				screen := onScreen(t, here.command(t, "sh", "-c", given.shell))

				if given.press != "" {
					screen.wait("ready", 1)
					screen.press(given.press)
				}

				screen.exitCode()

				shown := screen.text()
				back, resumed, ended := strings.Index(shown, "the shell is back"), strings.Index(shown, "resumed\n"), strings.Index(shown, "ended with 0")

				if back < 0 || resumed < back || ended < resumed {
					t.Errorf("the terminal shows %q", shown)
				}

				here.wantNoRuns(t)
			})
		}
	})
}

// TestAgentRunIsApproved is the first run of an agent, at a terminal: a person reads what
// Musher will show, approves in a browser, and the harness then has the keyboard.
//
// Not parallel: the platform is in the environment of this process, where the sign-in
// that the program stores is removed from again.
func TestAgentRunIsApproved(t *testing.T) {
	const reportPath = authtest.AgentsPath + "/mine/health-report"

	binary, err := builds[full]()
	if err != nil {
		t.Fatal(err)
	}

	platform := authtest.NewAgentPlatform(t)
	platform.Answers[reportPath] = `{"inForceUntil": "2026-12-27T14:05:00Z", "nextReportAfterSeconds": 60}`

	here := newMachine(t)
	// The agent that the platform knows.
	spec := strings.NewReplacer("Atlas}", "Balto}").Replace(atlasSpec)

	if err := os.WriteFile(filepath.Join(here.home, "atlas", "agent.yaml"), []byte(spec), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, kind := range []string{"CONFIG", "DATA", "STATE"} {
		name := "MUSHER_" + kind + "_HOME"
		here.env = append(here.env, name+"="+os.Getenv(name))
	}

	screen := onScreen(t, here.command(t, binary, "agent", "run", "atlas", "--no-browser", "--", `read -r line; echo "the harness read $line"; `+waitsFor("go")))

	link := regexp.MustCompile(`/authorize\?\S+\n`)

	eventually(t, "the link is shown", func() bool { return link.MatchString(screen.text()) })

	before := screen.text()
	if !strings.Contains(before, "Musher will show the agent's name, title and health to the members of your organization") ||
		!strings.Contains(before, "--no-connect") || strings.Contains(before, "runs on") {
		t.Errorf("before the approval the terminal shows %q", before)
	}

	person := platform.Person(t)
	if _, err := fmt.Fprint(person, before); err != nil {
		t.Fatal(err)
	}

	person.Wait()
	screen.wait("Balto from atlas/agent.yaml runs on Claude Code 2.1.354, connected to Musher", 1)
	screen.press("a prompt\n")
	screen.wait("the harness read a prompt", 1)
	eventually(t, "a report arrives", func() bool { return strings.Contains(platform.Calls(), reportPath) })
	here.create(t, "go")

	if code := screen.exitCode(); code != 0 {
		t.Errorf("exit code %d, and the terminal shows %q", code, screen.text())
	}

	if name := platform.Link().Get("agent_name"); name != "Balto" {
		t.Errorf("it asked for %q", name)
	}
}
