package agent

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/config"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/harness"
	"github.com/musher-dev/musher-cli/internal/healthreport"
	"github.com/musher-dev/musher-cli/internal/oauth"
	"github.com/musher-dev/musher-cli/internal/observability"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/service"
	"github.com/musher-dev/musher-cli/internal/testutil/authtest"
)

// keepsWhatItGot is a harness that leaves its arguments, its environment and its
// briefing behind, for want to read.
const keepsWhatItGot = `printf '%s\n' "$@" > arguments; env > environment; cat "$2" > briefing`

// newStartPlatform is a platform and a folder with the agent Balto, who is the caller,
// beside a harness.
func newStartPlatform(t *testing.T, does string) *authtest.AgentPlatform {
	t.Helper()

	fake := newLinkPlatform(t, baltoSpec+"  charter: Balto never deploys.\n  parts: {harness: {name: Claude Code}}\n")
	besideHarness(t, does)

	return fake
}

// begin starts the agent here as `musher agent run` does, with parts of a test's own.
// What musher logs is in the file log.
func begin(t *testing.T, change func(*starter)) (stderr string, err error) {
	t.Helper()

	return beginIn(t.Context(), t, change)
}

// beginIn is begin until parent ends.
func beginIn(parent context.Context, t *testing.T, change func(*starter)) (stderr string, err error) {
	t.Helper()

	log, err := os.Create("log")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = log.Close() })

	out, _, said := clitest.Writer(false, false)
	out.NoInput = true

	starter := newStarter(kit.SignedIn, false)
	if change != nil {
		change(starter)
	}

	ctx := config.WithContext(out.WithContext(parent), config.LoadWithOverrides(config.Overrides{}))
	err = starter.start(observability.WithLogger(ctx, slog.New(slog.NewTextHandler(log, nil))), out, &runFlags{})

	return said.String(), err
}

// briefly asks Musher for a moment only, in a test of one that does not answer.
func briefly(starter *starter) { starter.patience = 200 * time.Millisecond }

func wantFile(t *testing.T, name string, parts ...string) string {
	t.Helper()

	content, err := os.ReadFile(name)
	if err != nil {
		t.Fatalf("the harness was not started: %v", err)
	}

	clitest.WantAll(t, string(content), parts...)

	return string(content)
}

// wantNoRuns checks that no run left its folder behind.
func wantNoRuns(t *testing.T) {
	t.Helper()

	left, err := os.ReadDir(filepath.Join(os.Getenv("MUSHER_RUNTIME_DIR"), "agent", "runs"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}

	if len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
}

// firstLine is the line that says what is started.
func firstLine(t *testing.T, stderr string) string {
	t.Helper()

	first, _, _ := strings.Cut(stderr, "\n")
	if !strings.Contains(first, "Balto, Looks after the platform from .musher/agent.yaml runs on Claude Code 2.1.354, ") {
		t.Fatalf("the first line is %q, of %q", first, stderr)
	}

	return first
}

const (
	connected    = ", connected to Musher"
	notConnected = ", not connected to Musher"
)

func wantConnected(t *testing.T, stderr, want string) {
	t.Helper()

	if first := firstLine(t, stderr); !strings.HasSuffix(first, want) {
		t.Errorf("the first line is %q, want it to end with %q", first, want)
	}
}

// TestAgentRunStartsTheHarness runs the whole command line, and looks at what the
// harness was given.
func TestAgentRunStartsTheHarness(t *testing.T) {
	fake := newStartPlatform(t, keepsWhatItGot)

	t.Setenv("MUSHER_AGENT_BRIEFED", "somebody-else")
	t.Setenv("OF_THE_PERSON", "kept")

	stdout, stderr, err := run(t, fake, "agent", "run", "--no-connect", "--", "-p", "a prompt; $(x)")
	if err != nil || stdout != "" {
		t.Fatalf("got %q, %q, %v", stdout, stderr, err)
	}

	wantConnected(t, stderr, notConnected)

	if strings.Count(stderr, "\n") != 1 || fake.Calls() != "" {
		t.Errorf("without Musher it said %q and called %q", stderr, fake.Calls())
	}

	wantFile(t, "briefing", "You are Balto")
	wantFile(t, "arguments", "--append-system-prompt-file\n", "-p\na prompt; $(x)\n")

	environment := wantFile(t, "environment", "\nMUSHER_AGENT_BRIEFED=balto\n", "\nOF_THE_PERSON=kept\n")
	clitest.WantNone(t, environment, "somebody-else")
	wantNoRuns(t)
}

// TestTheHarnessGetsNoCredential compares its environment with this command's own, which
// has one more variable: the agent is told, and gets nothing to sign in with.
func TestTheHarnessGetsNoCredential(t *testing.T) {
	fake := newStartPlatform(t, keepsWhatItGot)
	fake.SignIn(t)

	stderr, err := begin(t, nil)
	if err != nil {
		t.Fatal(err)
	}

	wantConnected(t, stderr, connected)

	inherited := os.Environ()

	for line := range strings.Lines(wantFile(t, "environment")) {
		line = strings.TrimSuffix(line, "\n")
		name, _, _ := strings.Cut(line, "=")

		// The last ones are what sh sets for itself.
		if slices.Contains(inherited, line) || slices.Contains([]string{"PWD", "OLDPWD", "SHLVL", "_"}, name) {
			continue
		}

		if line != "MUSHER_AGENT_BRIEFED=balto" {
			t.Errorf("the harness got %q", line)
		}
	}

	stored, _ := fake.KeptSession()
	for _, name := range []string{"environment", "arguments", "briefing"} {
		clitest.WantNone(t, wantFile(t, name), "="+stored.AccessToken, "="+stored.RefreshToken, fake.URL+"\n"+stored.AccessToken)
	}
}

// TestAgentRunEndsAsTheHarnessDid is the table of docs/decisions/0008, as far as the
// harness decides.
func TestAgentRunEndsAsTheHarnessDid(t *testing.T) {
	for does, want := range map[string]struct {
		code int
		says string
	}{
		"exit 0":        {},
		"exit 3":        {clierrors.ExitExecution, "Claude Code ended with exit code 3"},
		"exit 130":      {clierrors.ExitInterrupted, "Claude Code was interrupted"},
		"kill -INT $$":  {clierrors.ExitInterrupted, "Claude Code was interrupted"},
		"kill -KILL $$": {clierrors.ExitExecution, "Claude Code was ended by a signal: killed"},
	} {
		t.Run(does, func(t *testing.T) {
			fake := newStartPlatform(t, does)

			_, _, err := run(t, fake, "agent", "run", "--no-connect")
			if want.code != 0 {
				clitest.WantExit(t, err, want.code, want.says)
			} else if err != nil {
				t.Error(err)
			}

			wantNoRuns(t)
		})
	}
}

// TestResultOfAStop is about a harness that this command told to stop, whatever it then
// ended with.
func TestResultOfAStop(t *testing.T) {
	t.Parallel()

	for _, ending := range []service.Ending{
		{Asked: true}, {Asked: true, Code: 143}, {Asked: true, Code: -1, Signal: "terminated"}, {Asked: true, Code: 130, Interrupted: true},
	} {
		if err := resultOf("Claude Code", &ending, time.Second); err != nil {
			t.Errorf("%+v: %v", ending, err)
		}
	}

	err := resultOf("Claude Code", &service.Ending{Asked: true, Killed: true, Code: -1, Signal: "killed"}, 7*time.Second)
	clitest.WantExit(t, err, clierrors.ExitExecution, "Claude Code did not stop within 7s and was killed")
}

func TestAgentRunWithoutTheHarness(t *testing.T) {
	inAgentsFolder(t)
	t.Setenv("PATH", t.TempDir())
	t.Setenv("MUSHER_RUNTIME_DIR", filepath.Join(t.TempDir(), "run"))

	_, stderr, err := runAgainst(t, nil, "agent", "run", "agents/atlas", "--no-connect")
	clitest.WantCLIError(t, err, clierrors.ExitConfig, "claude is not on the PATH, so the agent was not started", "Install Claude Code")

	if stderr != "" {
		t.Errorf("it said %q", stderr)
	}

	wantNoRuns(t)
}

// TestAgentRunNeedsASafeFolder: without its briefing an agent is not started.
func TestAgentRunNeedsASafeFolder(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("permissions refuse nothing here")
	}

	for name, mode := range map[string]os.FileMode{"others can write in it": 0o777, "nobody can write in it": 0o500} {
		t.Run(name, func(t *testing.T) {
			fake := newStartPlatform(t, keepsWhatItGot)

			parent := os.Getenv("MUSHER_RUNTIME_DIR")
			if err := os.Mkdir(parent, 0o700); err != nil {
				t.Fatal(err)
			}

			// Mkdir's mode is without what the umask takes away.
			if err := os.Chmod(parent, mode); err != nil {
				t.Fatal(err)
			}

			t.Cleanup(func() { _ = os.Chmod(parent, 0o700) })

			_, _, err := run(t, fake, "agent", "run")
			clitest.WantCLIError(t, err, clierrors.ExitConfig, "cannot be kept safely", "MUSHER_RUNTIME_DIR")

			if _, err := os.Stat("briefing"); !os.IsNotExist(err) || fake.Calls() != "" {
				t.Errorf("it went on: %v, %q", err, fake.Calls())
			}
		})
	}
}

// TestAgentRunSaysWhetherMusherIsTold is about the first line, which is all that a person
// sees before the harness has the terminal. The harness starts each time.
func TestAgentRunSaysWhetherMusherIsTold(t *testing.T) {
	type setting = func(*testing.T, *authtest.AgentPlatform)

	const later = "musher goes on trying while the agent runs"

	signedIn := func(t *testing.T, fake *authtest.AgentPlatform) { t.Helper(); fake.SignIn(t) }
	withKey := func(t *testing.T, _ *authtest.AgentPlatform) {
		t.Helper()
		t.Setenv("MUSHER_API_KEY", "mush_the-agents-own")
	}
	away := func(_ *testing.T, fake *authtest.AgentPlatform) { fake.Close() }
	answers := func(path string, status int) setting {
		return func(_ *testing.T, fake *authtest.AgentPlatform) { fake.Statuses[path] = status }
	}

	for name, given := range map[string]struct {
		set  []setting
		line string
		says string
		// asks is nil where Musher is asked as long as it takes.
		asks func(*starter)
	}{
		"signed in":              {set: []setting{signedIn}, line: connected},
		"signed in, Musher away": {set: []setting{signedIn, away}, line: notConnected, says: later, asks: briefly},
		// It is asked again for two seconds, and what it last answered is looked at.
		"signed in, Musher in trouble": {set: []setting{signedIn, answers(authtest.AgentsPath, 500)}, line: notConnected, says: later},
		"signed in, and refused": {
			set: []setting{signedIn, answers(authtest.OrganizationsPath, 401)}, line: notConnected, says: "musher auth logout",
		},
		"a key":                    {set: []setting{withKey}, line: connected},
		"a key, Musher away":       {set: []setting{withKey, away}, line: notConnected, says: later, asks: briefly},
		"a key, Musher in trouble": {set: []setting{withKey, answers(authtest.OrganizationsPath, 503)}, line: notConnected, says: later, asks: briefly},
		"a key that is refused": {
			set: []setting{withKey, answers(authtest.OrganizationsPath, 401)}, line: notConnected, says: "Musher refuses the API key",
		},
		"nobody signed in, nobody to do it": {line: notConnected, says: "nobody can approve it without an interactive terminal"},
	} {
		t.Run(name, func(t *testing.T) {
			fake := newStartPlatform(t, keepsWhatItGot)
			for _, set := range given.set {
				set(t, fake)
			}

			stderr, err := begin(t, given.asks)
			if err != nil {
				t.Fatal(err)
			}

			wantFile(t, "briefing", "You are Balto")
			wantConnected(t, stderr, given.line)

			if _, after, _ := strings.Cut(stderr, "\n"); !strings.Contains(after, given.says) || strings.Count(after, "\n") > 1 || (given.says == "" && after != "") {
				t.Errorf("after the first line it said %q, want %q", after, given.says)
			}
		})
	}
}

// TestAgentRunWaitsForMusherOnlySoLong is about one that takes the call and never
// answers it.
func TestAgentRunWaitsForMusherOnlySoLong(t *testing.T) {
	newStartPlatform(t, keepsWhatItGot)

	silent := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	t.Cleanup(silent.Close)
	t.Setenv("MUSHER_API_URL", silent.URL)
	t.Setenv("MUSHER_API_KEY", "mush_the-agents-own")

	began := time.Now()

	stderr, err := begin(t, briefly)
	if err != nil {
		t.Fatal(err)
	}

	wantFile(t, "briefing", "You are Balto")
	wantConnected(t, stderr, notConnected)

	if took := time.Since(began); took > checkPatience/2 {
		t.Errorf("it took %s", took)
	}
}

// TestTheFirstRunIsApproved is the first run of an agent, with a person who answers.
func TestTheFirstRunIsApproved(t *testing.T) {
	const waitsForAReport = `until [ -f reported ]; do sleep 0.05; done; ` + keepsWhatItGot

	for name, given := range map[string]struct {
		as   string
		says string
	}{
		"as it asked": {"Balto", ""},
		"renamed":     {"Baldur", "approved as Baldur. Make that the displayName in its spec"},
	} {
		t.Run(name, func(t *testing.T) {
			fake := newStartPlatform(t, waitsForAReport)

			reported, err := filepath.Abs("reported")
			if err != nil {
				t.Fatal(err)
			}

			var asked *oauth.Agent

			go func() {
				for !strings.Contains(fake.Calls(), healthPath) {
					if t.Context().Err() != nil {
						return
					}

					time.Sleep(10 * time.Millisecond)
				}

				_ = os.WriteFile(reported, nil, 0o600)
			}()

			stderr, err := begin(t, func(starter *starter) {
				starter.approve = func(_ context.Context, _ *output.Writer, agent *oauth.Agent) (*client.Agent, error) {
					asked = agent

					fake.SignIn(t)

					return &client.Agent{DisplayName: given.as}, nil
				}
			})
			if err != nil {
				t.Fatal(err)
			}

			if asked == nil || asked.Name != "Balto" || asked.Title != "Looks after the platform" {
				t.Errorf("asked for %+v", asked)
			}

			wantConnected(t, stderr, connected)

			if !strings.Contains(stderr, given.says) || (given.says == "") != (strings.Count(stderr, "\n") == 1) {
				t.Errorf("stderr = %q, want %q", stderr, given.says)
			}

			wantReports(t, fake, 1)
		})
	}
}

func TestADeclinedApprovalKeepsNoAgentFromStarting(t *testing.T) {
	fake := newStartPlatform(t, keepsWhatItGot)

	stderr, err := begin(t, func(starter *starter) {
		starter.approve = func(context.Context, *output.Writer, *oauth.Agent) (*client.Agent, error) {
			return nil, clierrors.New(clierrors.ExitAuth, "You declined the sign-in")
		}
	})
	if err != nil {
		t.Fatal(err)
	}

	wantFile(t, "briefing", "You are Balto")
	wantConnected(t, stderr, notConnected)
	clitest.WantAll(t, stderr, "You declined the sign-in")
	wantReports(t, fake, 0)
}

// TestAgentRunLeavesTheSignInOfOthers: the agent starts, and does not report as somebody
// else.
func TestAgentRunLeavesTheSignInOfOthers(t *testing.T) {
	fake := newStartPlatform(t, keepsWhatItGot)
	fake.SignIn(t)
	fake.Answers[authtest.AgentsPath] = authtest.PageOf(authtest.SomeoneElse)

	stderr, err := begin(t, nil)
	if err != nil {
		t.Fatal(err)
	}

	wantFile(t, "briefing", "You are Balto")
	wantConnected(t, stderr, notConnected)
	clitest.WantAll(t, stderr, "acts as a person, not as the agent Balto", "MUSHER_PROFILE=balto")
	wantReports(t, fake, 0)

	if kept, _ := fake.KeptSession(); kept.RefreshToken != "refresh" {
		t.Errorf("the stored sign-in was touched: %+v", kept)
	}
}

// TestAgentRunSaysWhatMusherMissed is about trouble that begins while the harness runs.
// It has the terminal, so nothing is said before it ends.
func TestAgentRunSaysWhatMusherMissed(t *testing.T) {
	for name, given := range map[string]struct {
		status int
		answer string
		says   string
	}{
		"Musher refuses":        {403, `{}`, "Only the agent itself can report"},
		"another one took over": {409, `{"type": "https://api.musher.dev/errors/agent-reporter-superseded"}`, "Another reporter that started later"},
	} {
		t.Run(name, func(t *testing.T) {
			fake := newStartPlatform(t, `until grep -q "$SAYS" log; do sleep 0.05; done; exit 3`)
			fake.SignIn(t)
			fake.Statuses[healthPath], fake.Answers[healthPath] = given.status, given.answer

			t.Setenv("SAYS", given.says)

			stderr, err := begin(t, nil)
			clitest.WantExit(t, err, clierrors.ExitExecution, "exit code 3")
			wantConnected(t, stderr, connected)

			_, after, _ := strings.Cut(stderr, "\n")
			if strings.Count(after, "\n") != 1 || !strings.Contains(after, "Musher was not told how the agent was since ") ||
				!strings.Contains(after, given.says) || !strings.Contains(after, "The log is in ") {
				t.Errorf("after the harness it said %q", after)
			}
		})
	}
}

func TestWhatIsNotedOfTheCharter(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		plan          runPlan
		state, reason string
	}{
		"told":                       {runPlan{Plan: &harness.Plan{}}, healthreport.CharterTold, ""},
		"its settings leave it out":  {runPlan{Plan: &harness.Plan{Untold: "off"}}, healthreport.CharterNotTold, healthreport.CharterSettingsOff},
		"its limits could cut it":    {runPlan{Plan: &harness.Plan{Untold: "long", TooLong: true}}, healthreport.CharterNotTold, healthreport.CharterTooLong},
		"no spec":                    {runPlan{Plan: &harness.Plan{}, lacks: "none"}, healthreport.CharterNotTold, healthreport.CharterNoSpec},
		"an earlier one was left":    {runPlan{Plan: &harness.Plan{}, lacks: "none", left: []string{"x"}}, healthreport.CharterUnknown, ""},
		"nobody knows what was left": {runPlan{Plan: &harness.Plan{}, lacks: "none", unsure: true}, healthreport.CharterUnknown, ""},
	} {
		if state, reason := test.plan.told(); state != test.state || reason != test.reason {
			t.Errorf("%s: %s %s", name, state, reason)
		}
	}
}
