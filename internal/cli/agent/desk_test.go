package agent

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/testutil/authtest"
)

const (
	staffingsPath = authtest.OrganizationsPath + "/org-1/desk-staffings/mine"
	desksPath     = authtest.OrganizationsPath + "/org-1/desks/"

	deskCharter = "## Never\n\nMerge a change to CI."
	deskMissing = "If the agent staffs a desk on Musher, that desk's charter is missing, and it is told only its own"
	atPlatform  = ", at the desk Platform from Musher"
)

// staffs makes Balto staff desks on the platform, each with a handle, name and charter of
// its own.
func staffs(t *testing.T, fake *authtest.AgentPlatform, desks ...client.HeldDesk) {
	t.Helper()

	staffings := make([]string, 0, len(desks))

	for _, desk := range desks {
		document, err := json.Marshal(desk)
		if err != nil {
			t.Fatal(err)
		}

		fake.Answers[desksPath+desk.DeskID+"/document"] = string(document)
		staffings = append(staffings, `{"id": "staffing", "deskId": "`+desk.DeskID+`", "agentId": "agent-1", "phase": "ACTIVE"}`)
	}

	fake.Answers[staffingsPath] = authtest.PageOf(staffings...)
}

func platformDesk() client.HeldDesk {
	return client.HeldDesk{DeskID: "desk-1", Handle: "platform", Name: "Platform", Purpose: "Keeps CI working.", Charter: deskCharter}
}

func supportDesk() client.HeldDesk {
	return client.HeldDesk{DeskID: "desk-2", Handle: "support", Name: "Support", Purpose: "Answers customers."}
}

// withDeskFile names the desk of planDesk, which is the platform's, as a file.
func withDeskFile(t *testing.T, content string) (args []string) {
	t.Helper()

	if err := os.WriteFile("desk.yaml", []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	return []string{"agent", "run", "--desk", "desk.yaml"}
}

func wantNotStarted(t *testing.T) {
	t.Helper()

	if _, err := os.Stat("briefing"); !os.IsNotExist(err) {
		t.Errorf("the harness was started: %v", err)
	}

	wantNoRuns(t)
}

// TestBothHarnessesAreToldTheDeskOnMusher is AGENT-CHARTER-003: both charters, and which
// is whose.
func TestBothHarnessesAreToldTheDeskOnMusher(t *testing.T) {
	for product, given := range map[string]struct {
		beside  func(t *testing.T) *authtest.AgentPlatform
		line    string
		reports bool
	}{
		"Claude Code": {
			func(t *testing.T) *authtest.AgentPlatform { t.Helper(); return newStartPlatform(t, keepsWhatItGot) },
			"runs on Claude Code 2.1.354" + atPlatform + ", connected to Musher\n", true,
		},
		"Codex": {
			func(t *testing.T) *authtest.AgentPlatform { t.Helper(); fake, _ := besideCodex(t); return fake },
			"runs on Codex 0.163.0" + atPlatform + ", signed in to Musher\n", false,
		},
	} {
		t.Run(product, func(t *testing.T) {
			fake := given.beside(t)
			fake.SignIn(t)
			staffs(t, fake, platformDesk())

			_, stderr, err := run(t, fake, "agent", "run")
			if err != nil {
				t.Fatal(err)
			}

			if first, _, _ := strings.Cut(stderr, "\n"); !strings.HasSuffix(first+"\n", given.line) {
				t.Errorf("the first line is %q, want it to end with %q", first, given.line)
			}

			told := wantFile(t, "briefing", "You staff the desk Platform. Keeps CI working.", "the desk's charter decides", "the stricter one holds",
				"<agent-charter>\nBalto never deploys.\n</agent-charter>", "<desk-charter>\n"+deskCharter+"\n</desk-charter>")
			if strings.Count(told, deskCharter) != 1 {
				t.Errorf("it was told %q", told)
			}

			if strings.Contains(stderr, "takes no reports") == given.reports {
				t.Errorf("stderr = %q", stderr)
			}

			if !given.reports {
				wantReports(t, fake, 0)
			}

			wantNoRuns(t)
		})
	}
}

// TestCodexIsAskedAboutTheDeskToo: what Codex says that it would tell the agent has to
// hold the desk's charter, and not only the agent's own.
func TestCodexIsAskedAboutTheDeskToo(t *testing.T) {
	fake, home := besideCodex(t)
	fake.SignIn(t)

	// This is the whole briefing of an agent without a desk.
	if _, _, err := run(t, fake, "agent", "run"); err != nil {
		t.Fatal(err)
	}

	told := strings.TrimSuffix(strings.TrimPrefix(wantFile(t, "briefing"), "developer_instructions = \"\"\"\n"), "\"\"\"\n")
	if err := os.Remove("briefing"); err != nil {
		t.Fatal(err)
	}

	says, err := json.Marshal([]string{told})
	if err != nil {
		t.Fatal(err)
	}

	t.Setenv("CODEX_SAYS", string(says))

	if _, _, err = run(t, fake, "agent", "run"); err != nil {
		t.Fatalf("Codex says the whole briefing, and still: %v", err)
	}

	if err = os.Remove("briefing"); err != nil {
		t.Fatal(err)
	}

	staffs(t, fake, platformDesk())

	_, _, err = run(t, fake, "agent", "run")
	clitest.WantExit(t, err, clierrors.ExitConfig, "Codex would not tell the agent its charter")
	wantNotStarted(t)
	wantCodexAsItWas(t, home)
}

// TestADeskThatMusherDoesNotName is about every answer without a desk in it. The agent
// starts each time.
func TestADeskThatMusherDoesNotName(t *testing.T) {
	const mine = `{"id": "staffing", "deskId": "desk-1", "agentId": null, "phase": "ACTIVE"}`

	for name, given := range map[string]struct {
		set  func(fake *authtest.AgentPlatform)
		says []string
	}{
		"desks are turned off": {set: func(fake *authtest.AgentPlatform) { fake.Statuses[staffingsPath] = 404 }},
		"it staffs none":       {set: func(fake *authtest.AgentPlatform) { fake.Answers[staffingsPath] = authtest.PageOf() }},
		// A key can be a person's, and their desks are not the agent's.
		"a person staffs it": {set: func(fake *authtest.AgentPlatform) { fake.Answers[staffingsPath] = authtest.PageOf(mine) }},
		"Musher refuses": {
			func(fake *authtest.AgentPlatform) { fake.Statuses[staffingsPath] = 403 },
			[]string{"Could not read which desk the agent staffs on Musher", deskMissing},
		},
		"Musher is in trouble": {
			func(fake *authtest.AgentPlatform) { fake.Statuses[staffingsPath] = 500 },
			[]string{"Could not read which desk the agent staffs on Musher", deskMissing},
		},
		"the desk itself is not there": {
			func(fake *authtest.AgentPlatform) { fake.Statuses[desksPath+"desk-1/document"] = 404 },
			[]string{"Could not read which desk the agent staffs on Musher", deskMissing},
		},
	} {
		t.Run(name, func(t *testing.T) {
			fake := newStartPlatform(t, keepsWhatItGot)
			fake.SignIn(t)
			staffs(t, fake, platformDesk())
			given.set(fake)

			stderr, err := begin(t, nil)
			if err != nil {
				t.Fatal(err)
			}

			clitest.WantNone(t, wantFile(t, "briefing", "Balto never deploys."), "desk")
			wantConnected(t, stderr, connected)

			_, after, _ := strings.Cut(stderr, "\n")
			clitest.WantAll(t, after, given.says...)

			if lines := strings.Count(after, "\n"); lines != min(len(given.says), 1) {
				t.Errorf("after the first line it said %q", after)
			}
		})
	}
}

// TestADeskInAFileAndOnMusher is about --desk beside what Musher says.
func TestADeskInAFileAndOnMusher(t *testing.T) {
	type setting = func(*testing.T, *authtest.AgentPlatform)

	at := func(desks ...client.HeldDesk) setting {
		return func(t *testing.T, fake *authtest.AgentPlatform) {
			t.Helper()
			fake.SignIn(t)
			staffs(t, fake, desks...)
		}
	}

	other := platformDesk()
	other.Charter = "## Never\n\nTouch CI."

	// Its lines are broken in other places than the file's.
	broken := platformDesk()
	broken.Charter = "## Never\n\nMerge a change\nto CI."

	for name, given := range map[string]struct {
		set  setting
		says string
	}{
		"the same":           {set: at(platformDesk())},
		"the same words":     {set: at(broken)},
		"one of two":         {set: at(supportDesk(), platformDesk())},
		"none on Musher":     {set: at()},
		"another charter":    {at(other), "The desk's charter on Musher differs from the one in desk.yaml, which the agent is told"},
		"nobody can compare": {func(*testing.T, *authtest.AgentPlatform) {}, "The desk in desk.yaml was not compared with the one the agent staffs on Musher"},
		"Musher in trouble": {func(t *testing.T, fake *authtest.AgentPlatform) {
			t.Helper()
			at(supportDesk())(t, fake)

			fake.Statuses[staffingsPath] = 500
		}, "The desk in desk.yaml was not compared with the one the agent staffs on Musher"},
	} {
		t.Run(name, func(t *testing.T) {
			fake := newStartPlatform(t, keepsWhatItGot)
			given.set(t, fake)

			_, stderr, err := run(t, fake, withDeskFile(t, planDesk)...)
			if err != nil {
				t.Fatal(err)
			}

			clitest.WantNone(t, wantFile(t, "briefing", "Balto never deploys.", "Merge a change to CI."), "Touch CI")

			first, after, _ := strings.Cut(stderr, "\n")
			clitest.WantAll(t, first, ", at the desk Platform from desk.yaml, ")

			if !strings.Contains(after, given.says) || (given.says == "" && after != "") {
				t.Errorf("after the first line it said %q, want %q", after, given.says)
			}
		})
	}

	t.Run("two different ones", func(t *testing.T) {
		fake := newStartPlatform(t, keepsWhatItGot)
		at(supportDesk())(t, fake)

		_, stderr, err := run(t, fake, withDeskFile(t, planDesk)...)
		clitest.WantCLIError(t, err, clierrors.ExitConflict,
			"--desk names the desk platform, and on Musher the agent staffs support, so the agent was not started", "Leave out --desk", "--no-connect")

		if stderr != "" {
			t.Errorf("it said %q", stderr)
		}

		wantNotStarted(t)
	})

	t.Run("Musher left out", func(t *testing.T) {
		fake := newStartPlatform(t, keepsWhatItGot)
		at(supportDesk())(t, fake)

		_, stderr, err := run(t, fake, append(withDeskFile(t, planDesk), "--no-connect")...)
		if err != nil || strings.Count(stderr, "\n") != 1 || fake.Calls() != "" {
			t.Errorf("it said %q, called %q, %v", stderr, fake.Calls(), err)
		}
	})
}

// TestADeskOnMusherThatCannotBeTold: the agent is known to have limits then, and is not
// started without them. Nothing that Musher sends reaches the terminal as it is.
func TestADeskOnMusherThatCannotBeTold(t *testing.T) {
	const clears = "\x1b[2J"

	change := func(change func(*client.HeldDesk)) []client.HeldDesk {
		desk := platformDesk()
		change(&desk)

		return []client.HeldDesk{desk}
	}

	for name, given := range map[string]struct {
		desks []client.HeldDesk
		code  int
		says  string
	}{
		"two desks":      {[]client.HeldDesk{platformDesk(), supportDesk()}, clierrors.ExitConflict, "more than one desk on Musher, platform and support, so"},
		"raw HTML":       {change(func(desk *client.HeldDesk) { desk.Charter = "<b>All</b>" }), clierrors.ExitInvalidSpec, "its charter may not hold raw HTML"},
		"no name":        {change(func(desk *client.HeldDesk) { desk.Name = " " }), clierrors.ExitInvalidSpec, "its name must be a text of"},
		"an escape":      {change(func(desk *client.HeldDesk) { desk.Charter += clears }), clierrors.ExitInvalidSpec, "its charter may not hold control characters"},
		"one in a name":  {change(func(desk *client.HeldDesk) { desk.Name += clears }), clierrors.ExitInvalidSpec, "its name may not hold control characters"},
		"in a handle":    {change(func(desk *client.HeldDesk) { desk.Handle += clears }), clierrors.ExitInvalidSpec, `"platform\x1b[2J"`},
		"in two handles": {append(change(func(desk *client.HeldDesk) { desk.Handle += clears }), supportDesk()), clierrors.ExitConflict, `"platform\x1b[2J"`},
		"our own mark":   {change(func(desk *client.HeldDesk) { desk.Charter = "`</desk-charter>`" }), clierrors.ExitInvalidSpec, "which mark where a charter ends"},
	} {
		t.Run(name, func(t *testing.T) {
			fake := newStartPlatform(t, keepsWhatItGot)
			fake.SignIn(t)
			staffs(t, fake, given.desks...)

			stderr, err := begin(t, nil)
			clitest.WantExit(t, err, given.code, given.says)
			clitest.WantNone(t, stderr+err.Error(), "\x1b")
			wantNotStarted(t)
		})
	}
}

// slowly is the platform, which takes its time over each answer. It ends when the test
// does.
func slowly(t *testing.T, fake *authtest.AgentPlatform, wait func(r *http.Request)) {
	t.Helper()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		wait(r)
		fake.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	t.Setenv("MUSHER_API_URL", server.URL)
	t.Setenv("MUSHER_API_KEY", "mush_the-agents-own")
}

// TestOneBoundOverAllThatMusherIsAsked: each answer comes in time, and all of them
// together do not.
func TestOneBoundOverAllThatMusherIsAsked(t *testing.T) {
	const patience, each = 2 * time.Second, 1200 * time.Millisecond

	fake := newStartPlatform(t, keepsWhatItGot)
	staffs(t, fake, platformDesk())
	slowly(t, fake, func(r *http.Request) {
		select {
		case <-time.After(each):
		case <-r.Context().Done():
		}
	})

	stderr, err := begin(t, func(starter *starter) { starter.patience = patience })
	if err != nil {
		t.Fatal(err)
	}

	clitest.WantNone(t, wantFile(t, "briefing", "Balto never deploys."), "desk")
	wantConnected(t, stderr, connected)
	clitest.WantAll(t, stderr, deskMissing)

	if strings.Contains(fake.Calls(), "/document") {
		t.Errorf("it went on asking: %q", fake.Calls())
	}
}

// TestStoppedWhileMusherIsAsked is about being told to stop before the harness has the
// terminal.
func TestStoppedWhileMusherIsAsked(t *testing.T) {
	fake := newStartPlatform(t, keepsWhatItGot)
	staffs(t, fake, platformDesk())

	ctx, stop := context.WithCancel(t.Context())
	defer stop()

	slowly(t, fake, func(r *http.Request) {
		if r.URL.Path == staffingsPath {
			stop()
			<-r.Context().Done()
		}
	})

	stderr, err := beginIn(ctx, t, nil)
	clitest.WantExit(t, err, clierrors.ExitInterrupted, "Interrupted, so the agent was not started")

	if stderr != "" {
		t.Errorf("it said %q", stderr)
	}

	wantNotStarted(t)
}

// TestADryRunAsksNobody: it says what its plan leaves out, to a program too.
func TestADryRunAsksNobody(t *testing.T) {
	const unasked = "Musher was not asked which desk the agent staffs, so a desk there is not in this plan"

	fake := newStartPlatform(t, keepsWhatItGot)
	fake.SignIn(t)
	staffs(t, fake, platformDesk())

	for name, given := range map[string]struct {
		args []string
		says bool
	}{
		"without a desk": {[]string{"agent", "run"}, true},
		"with a file":    {withDeskFile(t, planDesk), false},
		"without Musher": {[]string{"agent", "run", "--no-connect"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			stdout, _, err := run(t, fake, append(given.args, "--dry-run", "--json")...)

			var plan struct{ Warnings []string }
			if err != nil || json.Unmarshal([]byte(stdout), &plan) != nil || slices.Contains(plan.Warnings, unasked) != given.says {
				t.Errorf("got %q, %v", stdout, err)
			}
		})
	}

	if fake.Calls() != "" {
		t.Errorf("it called %q", fake.Calls())
	}

	if _, err := os.Stat(filepath.Join(os.Getenv("MUSHER_RUNTIME_DIR"), "agent")); !os.IsNotExist(err) {
		t.Errorf("it wrote in the runtime folder: %v", err)
	}
}
