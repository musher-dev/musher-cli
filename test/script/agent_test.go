package script_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

// agentPlatform is the part of the platform that a reporter meets. It answers a
// report with status and body, and passes on what it was sent.
func agentPlatform(t *testing.T, status int, body string) (url string, reports <-chan map[string]any) {
	t.Helper()

	received := make(chan map[string]any, 100)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/organizations", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data": [{"id": "org-1", "name": "Acme", "handle": "acme"}], "meta": {"hasMore": false}}`)
	})
	mux.HandleFunc("PUT /v1/organizations/org-1/agents/mine/health-report", func(w http.ResponseWriter, r *http.Request) {
		var report map[string]any
		if err := json.NewDecoder(r.Body).Decode(&report); err != nil {
			t.Error(err)
		}

		received <- report

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	return server.URL, received
}

// TestAgentReport runs the real binary beside nobody's agent, as `agent report` and
// as `agent link` with a key: each goes on until it is told to stop, or until the one
// answer that ends it, and never writes to stdout.
func TestAgentReport(t *testing.T) {
	t.Parallel()
	forEachEdition(t, agentReports)
}

func agentReports(t *testing.T, _, binary string) {
	t.Helper()

	if runtime.GOOS == "windows" {
		t.Skip("Windows has no SIGTERM to send")
	}

	folder := filepath.Join(t.TempDir(), "balto")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}

	const spec = "specVersion: v2\nkind: AGENT\nmetadata: {slug: balto}\nspec: {profile: {displayName: Balto}}\n"
	if err := os.WriteFile(filepath.Join(folder, "agent.yaml"), []byte(spec), 0o600); err != nil {
		t.Fatal(err)
	}

	const problem = `{"type": "https://api.musher.dev/errors/%s", "status": 409, "detail": "x"}`

	for name, test := range map[string]struct {
		status int
		body   string
		// goesOn is false for the answer that ends the reporter by itself.
		goesOn bool
		exit   int
		says   string
	}{
		"it is taken":         {200, `{"inForceUntil": "2026-12-26T14:05:00Z", "nextReportAfterSeconds": 60}`, true, 0, "took the report"},
		"it runs on Musher":   {409, fmt.Sprintf(problem, "resource-conflict"), true, 0, "at most 1h0m0s apart"},
		"a later one reports": {409, fmt.Sprintf(problem, "agent-reporter-superseded"), false, 16, "Another reporter"},
		"Musher is down":      {503, `{}`, true, 0, "at most 5m0s apart"},
	} {
		// Before it reports, link says what it read, what is not sent and who signs in.
		for _, command := range []struct {
			args  []string
			lines int
		}{{[]string{"agent", "report"}, 1}, {[]string{"agent", "link", folder}, 4}} {
			t.Run(command.args[1]+", "+name, func(t *testing.T) {
				t.Parallel()

				url, reports := agentPlatform(t, test.status, test.body)
				home := t.TempDir()

				var stdout, stderr bytes.Buffer

				reporter := exec.CommandContext(t.Context(), binary, command.args...)
				reporter.Stdout, reporter.Stderr = &stdout, &stderr

				reporter.Env = append(os.Environ(),
					"HOME="+home, "PATH="+home, "MUSHER_API_KEY=mush_test", "MUSHER_API_URL="+url, "MUSHER_RUNTIME_DIR="+home)

				for _, kind := range []string{"CONFIG", "DATA", "CACHE", "STATE"} {
					reporter.Env = append(reporter.Env, "MUSHER_"+kind+"_HOME="+filepath.Join(home, strings.ToLower(kind)))
				}

				if err := reporter.Start(); err != nil {
					t.Fatal(err)
				}

				select {
				case report := <-reports:
					if working, _ := report["working"].(map[string]any); working["state"] != "UNKNOWN" {
						t.Errorf("without a claude it reported %v", report)
					}
				case <-time.After(time.Minute):
					t.Error("it sent nothing")
				}

				if test.goesOn {
					// The answer is on its way back when the signal comes.
					time.Sleep(time.Second)

					if err := reporter.Process.Signal(syscall.SIGTERM); err != nil {
						t.Error(err)
					}
				}

				// The exit code is what is looked at, and Wait only repeats it.
				_ = reporter.Wait()

				if got := reporter.ProcessState.ExitCode(); got != test.exit {
					t.Errorf("exit code = %d, want %d", got, test.exit)
				}

				if stdout.Len() > 0 || !strings.Contains(stderr.String(), test.says) {
					t.Errorf("stdout = %q, stderr = %q", stdout.String(), stderr.String())
				}

				if test.goesOn && strings.Count(stderr.String(), "\n") != command.lines {
					t.Errorf("it said more or less than %d lines: %q", command.lines, stderr.String())
				}
			})
		}
	}
}
