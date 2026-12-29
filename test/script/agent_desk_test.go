//go:build unix

package script_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"syscall"
	"testing"
)

// deskPlatform is a platform with the desk Platform, which the caller staffs. It says
// when it is asked which desk that is, and answers nothing while it is held.
func deskPlatform(t *testing.T, held bool) (url string, asked <-chan struct{}) {
	t.Helper()

	reached := make(chan struct{}, 10)
	answers := map[string]string{
		"/v1/organizations": `{"data": [{"id": "org-1", "name": "Acme", "handle": "acme"}], "meta": {"hasMore": false}}`,
		"/v1/organizations/org-1/desk-staffings/mine": `{"data": [{"id": "staffing-1", "deskId": "desk-1", "agentId": "agent-1", "phase": "ACTIVE"}],
			"meta": {"hasMore": false}}`,
		"/v1/organizations/org-1/desks/desk-1/document": `{"deskId": "desk-1", "handle": "platform", "name": "Platform", "purpose": "Keeps CI working.",
			"charter": "## Never\n\nMerge a change to CI."}`,
		"/v1/organizations/org-1/agents/mine/health-report": `{"inForceUntil": "2026-12-26T14:05:00Z", "nextReportAfterSeconds": 60}`,
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/mine") {
			reached <- struct{}{}

			if held {
				<-r.Context().Done()
			}
		}

		w.Header().Set("Content-Type", "application/json")

		answer, known := answers[r.URL.Path]
		if !known {
			w.WriteHeader(http.StatusNotFound)
		}

		_, _ = io.WriteString(w, answer)
	}))
	t.Cleanup(server.Close)

	return server.URL, reached
}

// TestAgentRunAtADesk runs the real binary for an agent that staffs a desk on Musher: the
// harness is told both charters, and stopping while Musher is asked starts nothing.
func TestAgentRunAtADesk(t *testing.T) {
	t.Parallel()
	forEachEdition(t, func(t *testing.T, _, binary string) {
		t.Helper()

		machineAt := func(t *testing.T, url string) *machine {
			t.Helper()

			return newMachine(t, "MUSHER_API_KEY=mush_test", "MUSHER_API_URL="+url)
		}

		t.Run("it is told the desk", func(t *testing.T) {
			t.Parallel()

			url, _ := deskPlatform(t, false)
			here := machineAt(t, url)

			said, err := here.command(t, binary, "agent", "run", "atlas", "--", `cat "$2"`).CombinedOutput()
			if err != nil {
				t.Fatalf("%v: %s", err, said)
			}

			for _, want := range []string{
				"runs on Claude Code 2.1.354, at the desk Platform from Musher, connected to Musher\n",
				"<agent-charter>\nAtlas never deploys.\n</agent-charter>", "<desk-charter>\n## Never\n\nMerge a change to CI.\n</desk-charter>",
			} {
				if !strings.Contains(string(said), want) {
					t.Errorf("it said %q, want %q", said, want)
				}
			}

			here.wantNoRuns(t)
		})

		t.Run("Ctrl-C while Musher is asked", func(t *testing.T) {
			t.Parallel()

			url, asked := deskPlatform(t, true)
			here := machineAt(t, url)
			screen := onScreen(t, here.command(t, binary, "agent", "run", "atlas", "--", "echo started"))

			<-asked
			screen.press(ctrlC)

			if code := screen.exitCode(); code != 130 || !strings.Contains(screen.text(), "Interrupted, so the agent was not started") ||
				strings.Contains(screen.text(), "runs on") {
				t.Errorf("exit code %d, and the terminal shows %q", code, screen.text())
			}

			here.wantNoRuns(t)
		})

		t.Run("SIGTERM while Musher is asked", func(t *testing.T) {
			t.Parallel()

			url, asked := deskPlatform(t, true)
			here := machineAt(t, url)

			var stdout, stderr output

			running := here.command(t, binary, "agent", "run", "atlas", "--", "echo started")
			running.Stdout, running.Stderr = stdout.file(t), stderr.file(t)

			if err := running.Start(); err != nil {
				t.Fatal(err)
			}

			<-asked

			if err := running.Process.Signal(syscall.SIGTERM); err != nil {
				t.Error(err)
			}

			// The exit code is what is looked at, and Wait only repeats it.
			_ = running.Wait()

			if got := running.ProcessState.ExitCode(); got != 130 || stdout.read(t) != "" || !strings.Contains(stderr.read(t), "the agent was not started") {
				t.Errorf("exit code %d, stdout %q, stderr %q", got, stdout.read(t), stderr.read(t))
			}

			here.wantNoRuns(t)
		})
	})
}
