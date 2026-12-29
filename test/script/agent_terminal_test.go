//go:build unix

package script_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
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
			s.t.Fatalf("the terminal shows %q, want %q %d times. Its programs:\n%s", s.text(), text, times, s.programs())
		}
	}
}

// programs says for a test that failed which of them are stopped, and who has the
// terminal.
func (s *screen) programs() []byte {
	name, err := exec.CommandContext(s.t.Context(), "ps", "-o", "tty=", "-p", strconv.Itoa(s.cmd.Process.Pid)).Output()
	if err != nil {
		return []byte(err.Error())
	}

	// What ps says of a failure is as good as its list.
	list, _ := exec.CommandContext(s.t.Context(), "ps", "-o", "pid,ppid,pgid,tpgid,stat,command", "-t", strings.TrimSpace(string(name))).CombinedOutput()

	return list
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
		s.t.Fatalf("it did not end. The terminal shows %q. Its programs:\n%s", s.text(), s.programs())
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

// TestAgentRunIsSuspended types at a shell, as a person does. When the harness is
// suspended, in whatever way, the shell has to get its terminal back, and one fg has to
// be enough to go on.
func TestAgentRunIsSuspended(t *testing.T) {
	t.Parallel()

	binary, err := builds[full]()
	if err != nil {
		t.Fatal(err)
	}

	// None reads a file of the person's.
	for shell, args := range map[string][]string{"sh": {"-i"}, "bash": {"--noprofile", "--norc", "-i"}, "zsh": {"-f", "-i"}} {
		if _, err := exec.LookPath(shell); err != nil {
			t.Logf("%s is not tried: %v", shell, err)

			continue
		}

		for name, given := range map[string]struct {
			does  string
			press string
			again bool
		}{
			// As a program does that reads its keys itself.
			"it stops itself":          {does: "kill -STOP $$; "},
			"it stops its whole group": {does: "kill -STOP 0; "},
			"the terminal stops both":  {does: "echo ready; " + waitsFor("go"), press: ctrlZ},
			// Both were woken twice before it stops again.
			"once more after bg and fg": {does: "kill -STOP $$; " + waitsFor("go") + "kill -STOP $$; ", again: true},
		} {
			t.Run(shell+"/"+name, func(t *testing.T) {
				t.Parallel()

				here := newMachine(t, "MUSHER="+binary, "DOES="+given.does+"echo resumed", "PS1="+asks, "TERM=dumb")
				at := &typist{screen: onScreen(t, here.command(t, shell, args...))}

				at.types(`"$MUSHER" agent run atlas --no-connect -- "$DOES"`)

				if given.press != "" {
					at.screen.wait("ready", 1)
					at.screen.press(given.press)
				}

				if given.again {
					at.types("bg")
					at.types("fg")
					// Without this it could stop before fg has woken it.
					time.Sleep(500 * time.Millisecond)
				} else {
					at.waits()

					if strings.Contains(at.screen.text(), "resumed") {
						t.Errorf("nothing was suspended: %q", at.screen.text())
					}
				}

				here.create(t, "go")
				at.types("fg")
				at.types(`echo "ended with $?"`)
				at.types("exit")
				at.screen.exitCode()

				if shown := at.screen.text(); !strings.Contains(shown, "resumed\n") || !strings.Contains(shown, "ended with 0") {
					t.Errorf("the terminal shows %q", shown)
				}

				here.wantNoRuns(t)
			})
		}
	}
}

// asks is what a shell shows when it has the terminal.
const asks = "next: "

// typist is a person at a shell, who waits until they are asked.
type typist struct {
	screen *screen
	asked  int
}

func (p *typist) waits() {
	p.screen.t.Helper()
	p.screen.wait(asks, p.asked+1)
}

func (p *typist) types(line string) {
	p.screen.t.Helper()
	p.waits()

	p.asked = strings.Count(p.screen.text(), asks)

	p.screen.press(line + "\n")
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

	// A Mac looks for its keychain in the home folder, and asks on the desktop where there is
	// none.
	for _, name := range []string{"HOME", "MUSHER_CONFIG_HOME", "MUSHER_DATA_HOME", "MUSHER_STATE_HOME"} {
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
