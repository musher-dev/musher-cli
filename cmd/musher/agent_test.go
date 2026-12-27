package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/platform"
)

// fakeHealthReports takes the reports of an agent, or refuses them.
type fakeHealthReports struct {
	platform.API

	refused error
	reports []*client.AgentHealthReport
}

func (*fakeHealthReports) ListOrganizations(context.Context) ([]client.Organization, error) {
	return []client.Organization{{ID: "org-1", Handle: "acme"}}, nil
}

func (f *fakeHealthReports) ReportAgentHealth(
	_ context.Context, _ string, report *client.AgentHealthReport,
) (*client.AgentHealthReceipt, error) {
	f.reports = append(f.reports, report)

	return &client.AgentHealthReceipt{NextReportAfterSeconds: 60}, f.refused
}

// besideClaude gives the command a machine of its own, with a Claude Code that is
// signed in and waits for a person.
func besideClaude(t *testing.T) {
	t.Helper()

	if runtime.GOOS == "windows" {
		t.Skip("the fake claude is a shell script")
	}

	home := t.TempDir()
	script := `#!/bin/sh
case "$1" in
--version) echo "2.1.354 (Claude Code)" ;;
auth) echo '{"loggedIn": true, "email": "person@example.com"}' ;;
agents) echo '[{"status": "waiting", "cwd": "/home/person/secret"}]' ;;
esac
`

	if err := os.WriteFile(filepath.Join(home, "claude"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}

	t.Setenv("PATH", home+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("MUSHER_STATE_HOME", filepath.Join(home, "state"))
	t.Setenv("MUSHER_RUNTIME_DIR", filepath.Join(home, "run"))
}

func TestAgentReportOnce(t *testing.T) {
	besideClaude(t)

	api := &fakeHealthReports{}

	stdout, stderr, err := runAgainst(t, api, "agent", "report", "--once")
	if err != nil || stdout != "" || !strings.Contains(stderr, "Musher took the report") {
		t.Errorf("got %q, %q, %v", stdout, stderr, err)
	}

	if len(api.reports) != 1 || api.reports[0].Working.State != client.AgentWaits || *api.reports[0].Harness.Version != "2.1.354" {
		t.Errorf("reports = %+v", api.reports)
	}

	api.refused = &client.HTTPStatusError{Status: 403}

	_, stderr, err = runAgainst(t, api, "agent", "report", "--once")
	if strings.Contains(stderr, "took the report") {
		t.Errorf("a refused report was said to be taken: %q", stderr)
	}

	var cliErr *clierrors.CLIError
	if !clierrors.As(err, &cliErr) || cliErr.Code != clierrors.ExitPermission {
		t.Errorf("error = %v", err)
	}

	if len(api.reports) != 2 || api.reports[0].Reporter.ReporterID != api.reports[1].Reporter.ReporterID {
		t.Errorf("the reporter did not keep its id: %+v", api.reports)
	}
}

func TestAgentReportEndsWhenSuperseded(t *testing.T) {
	besideClaude(t)

	api := &fakeHealthReports{refused: &client.HTTPStatusError{
		Status: 409, Problem: &client.Problem{Type: "https://api.musher.dev/errors/agent-reporter-superseded"},
	}}

	stdout, _, err := runAgainst(t, api, "agent", "report")

	var cliErr *clierrors.CLIError
	if !clierrors.As(err, &cliErr) || cliErr.Code != clierrors.ExitSuperseded || stdout != "" || len(api.reports) != 1 {
		t.Errorf("stdout = %q, reports = %d, error = %v", stdout, len(api.reports), err)
	}
}

func TestAgentReportDryRun(t *testing.T) {
	besideClaude(t)

	api := &fakeHealthReports{}

	stdout, stderr, err := runAgainst(t, api, "agent", "report", "--dry-run")
	if err != nil || stderr != "" || len(api.reports) != 0 || strings.Count(stdout, "\n") != 1 {
		t.Fatalf("got %q, %q, %v, and sent %d", stdout, stderr, err, len(api.reports))
	}

	var report client.AgentHealthReport
	if err := json.Unmarshal([]byte(stdout), &report); err != nil || report.Working.ConversationsWaiting != 1 {
		t.Errorf("report = %+v, %v", report, err)
	}

	for _, private := range []string{"person", "example.com", "secret"} {
		if strings.Contains(stdout, private) {
			t.Errorf("stdout holds %q: %s", private, stdout)
		}
	}
}

func TestAgentReportersSkipTheUpdater(t *testing.T) {
	root := newRootCmd()

	for _, name := range []string{"report", "link"} {
		reporter, _, err := root.Find([]string{"agent", name})
		if err != nil {
			t.Fatal(err)
		}

		if !isAgentReporter(reporter) || shouldShowUpdateNotice(reporter) {
			t.Errorf("musher agent %s looks for updates", name)
		}
	}
}
