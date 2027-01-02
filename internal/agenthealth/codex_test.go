package agenthealth

import (
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/harness"
	"github.com/musher-dev/musher-cli/internal/healthreport"
)

func (s said) codex() *Codex { return &Codex{ask: s.claude().ask} }

func TestCodexStanding(t *testing.T) {
	t.Parallel()

	const version = "codex-cli 0.163.0\n"

	// As Codex 0.163.0 writes it, among other checks.
	auth := func(status string) string {
		return `{"overallStatus": "fail", "checks": {
			"state.paths": {"category": "state", "status": "fail", "details": {"CODEX_HOME": "/home/person/.codex"}},
			"auth.login": {"category": "auth", "status": "` + status + `", "summary": "x"}}}`
	}

	for name, test := range map[string]struct {
		version    string
		versionErr error
		statusErr  error
		doctor     string
		want       Standing
	}{
		"signed in": {
			version: version, doctor: auth("fail"),
			want: Standing{Version: "0.163.0", Ready: good, SignedIn: good},
		},
		"signed out": {
			version: version, statusErr: errExit, doctor: auth("fail"),
			want: Standing{Version: "0.163.0", Ready: good, SignedIn: bad(healthreport.ReasonSignedOut)},
		},
		"no sign-in needed": {
			version: version, statusErr: errExit, doctor: auth("ok"),
			want: Standing{Version: "0.163.0", Ready: good, SignedIn: good},
		},
		"a word it never had": {
			version: version, statusErr: errExit, doctor: auth("perhaps"),
			want: Standing{Version: "0.163.0", Ready: good, SignedIn: unknown},
		},
		"no doctor": {
			version: "codex 0.180.0-alpha.1", statusErr: errExit, doctor: "error: unrecognized subcommand",
			want: Standing{Version: "0.180.0-alpha.1", Ready: good, SignedIn: unknown},
		},
		"a version of another shape": {version: "Codex, spring edition", want: Standing{Ready: unknown, SignedIn: good}},
		"not installed": {
			versionErr: errNotInstalled, want: Standing{Ready: bad(healthreport.ReasonNotInstalled), SignedIn: unknown},
		},
		"does not answer": {
			version: version, versionErr: errExit, want: Standing{Ready: bad(healthreport.ReasonNotAnswering), SignedIn: unknown},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got := said{
				"--version": {test.version, test.versionErr}, "login status": {"", test.statusErr}, "doctor --json": {test.doctor, errExit},
			}.codex().Standing(t.Context())

			if got != test.want {
				t.Errorf("got %+v, want %+v", got, test.want)
			}
		})
	}
}

// Codex says nothing of its conversations, which is no guess that none is open.
func TestCodexReport(t *testing.T) {
	t.Parallel()

	codex := said{"--version": {"codex-cli 0.163.0", nil}}.codex()
	report := testMonitor(t, codex, t.TempDir()).Read(t.Context())

	if report.Harness.Kind != "CODEX" || *report.Harness.Version != "0.163.0" || report.Working.State != healthreport.AgentUnknown {
		t.Errorf("report = %+v", report)
	}
}

// ReaderOf has a reader for every harness that musher runs an agent on.
func TestEveryHarnessHasAReader(t *testing.T) {
	t.Parallel()

	for _, each := range harness.All() {
		want := strings.ToUpper(strings.ReplaceAll(each.Name(), "-", "_"))
		if got := ReaderOf(each.Name()).Kind(); got != want {
			t.Errorf("%s is read as %s", each.Name(), got)
		}
	}
}
