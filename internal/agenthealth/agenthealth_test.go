package agenthealth

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"

	"github.com/musher-dev/musher-cli/internal/computer"
	"github.com/musher-dev/musher-cli/internal/healthreport"
)

// fakeHarness answers what a test sets, and counts the questions.
type fakeHarness struct {
	standing      Standing
	conversations Conversations

	standingRead      int
	conversationsRead int
}

func (*fakeHarness) Kind() string { return healthreport.HarnessClaudeCode }

func (f *fakeHarness) Version(context.Context) (version string, ready Reading) {
	return f.standing.Version, f.standing.Ready
}

func (f *fakeHarness) Standing(context.Context) Standing {
	f.standingRead++

	return f.standing
}

func (f *fakeHarness) Conversations(context.Context) Conversations {
	f.conversationsRead++

	return f.conversations
}

const testReporterID = "3f0f7b1e-6f0a-4c55-9a35-0a8a7f7d2c11"

func testMonitor(t *testing.T, harness Harness, conditionsDir string) *Monitor {
	t.Helper()

	monitor := NewMonitor(&Options{ReporterID: testReporterID, Version: "0.8.0", Harness: harness, ConditionsDir: conditionsDir})
	monitor.machine = func() Reading { return good }
	monitor.usage = func() computer.Usage { return computer.Usage{} }

	return monitor
}

func workingWell() *fakeHarness {
	return &fakeHarness{
		standing:      Standing{Version: "2.1.354", Ready: good, SignedIn: good},
		conversations: Conversations{Known: true, Working: 1, Idle: 2},
	}
}

func conditionOf(t *testing.T, report *healthreport.AgentHealthReport, about string) healthreport.AgentCondition {
	t.Helper()

	for _, condition := range report.Conditions {
		if condition.Type == about {
			return condition
		}
	}

	t.Fatalf("no condition %s in %+v", about, report.Conditions)

	return healthreport.AgentCondition{}
}

// TestReportHoldsNothingPersonal builds a report from outputs full of what must
// never leave the machine, and one from outputs without any of it. They have to be
// the same to the byte.
func TestReportHoldsNothingPersonal(t *testing.T) {
	t.Parallel()

	host, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}

	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}

	const (
		email        = "person@example.com"
		organization = "Example Organization Ltd"
		prompt       = "Fix the login bug"
		conditions   = `{"validUntil": "2999-01-01T00:00:00Z", "conditions": [
			{"type": "WITHIN_USAGE_LIMIT", "status": "FALSE", "reason": "LimitReached", "since": "2026-12-26T13:00:00Z"},
			{"type": "WORK_BACKED_UP", "status": "FALSE", "since": "2026-12-26T13:00:00Z"}`
	)

	personal := strings.Join([]string{email, organization, prompt, host, home}, " ")
	quoted := func(text string) string {
		data, marshalErr := json.Marshal(text)
		if marshalErr != nil {
			t.Fatal(marshalErr)
		}

		return string(data)
	}

	build := func(t *testing.T, outputs said, file string) string {
		t.Helper()

		var data []byte

		synctest.Test(t, func(t *testing.T) {
			report := testMonitor(t, outputs.claude(), leave(t, map[string]string{"a.json": file})).Read(t.Context())

			data, err = json.Marshal(report)
			if err != nil {
				t.Fatal(err)
			}
		})

		return string(data)
	}

	clean := build(t, said{
		"--version":     {stdout: "2.1.354 (Claude Code)"},
		"auth status":   {stdout: `{"loggedIn": true, "loginExpiresAt": "2999-01-07T07:24:52.879Z"}`},
		"agents --json": {stdout: `[{"status": "waiting"}, {"status": "busy"}]`},
	}, conditions+"]}")

	got := build(t, said{
		"--version": {stdout: "2.1.354 (Claude Code) " + personal},
		"auth status": {stdout: `{"loggedIn": true, "loginExpiresAt": "2999-01-07T07:24:52.879Z", "email": "` + email +
			`", "orgName": "` + organization + `", "configDirectory": ` + quoted(filepath.Join(home, ".claude")) + `}`},
		"agents --json": {stdout: `[{"status": "waiting", "cwd": ` + quoted(home) + `, "name": "` + prompt + `"},
			{"status": "busy", "host": ` + quoted(host) + `, "sessionId": "0c9d"}]`},
	}, strings.Replace(conditions, `"FALSE", "since"`, `"FALSE", "reason": `+quoted(personal)+`, "since"`, 1)+
		`, {"type": `+quoted(personal)+`, "status": "FALSE", "since": "2026-12-26T13:00:00Z"},
		{"type": "CHANNEL_CONNECTED", "status": `+quoted(personal)+`, "since": "2026-12-26T13:00:00Z"}], "note": `+quoted(personal)+`}`)

	if got != clean {
		t.Errorf("what is personal changed the report:\n%s\n%s", got, clean)
	}

	for _, secret := range []string{email, "example.com", organization, prompt, home, host} {
		// A host can be called something that a report has a right to hold.
		if strings.Contains(got, secret) && !strings.Contains(clean, secret) {
			t.Errorf("the report holds %q: %s", secret, got)
		}
	}

	for _, part := range []string{`"state":"WAITING"`, `"LimitReached"`, `"WORK_BACKED_UP","status":"FALSE","reason":null`} {
		if !strings.Contains(got, part) {
			t.Errorf("the report lacks %s: %s", part, got)
		}
	}
}

func TestReportSaysSinceWhen(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		harness := workingWell()
		monitor := testMonitor(t, harness, "")
		began := time.Now().UTC()

		read := func() *healthreport.AgentHealthReport {
			time.Sleep(time.Minute)

			return monitor.Read(t.Context())
		}

		read()

		second := read()
		if got := second.Working; got.State != healthreport.AgentWorks || !got.Since.Equal(began.Add(time.Minute)) || got.ConversationsIdle != 2 {
			t.Errorf("working = %+v", got)
		}

		if !second.Reporter.StartedAt.Equal(began) || !second.ObservedAt.Equal(began.Add(2*time.Minute)) {
			t.Errorf("report = %+v", second)
		}

		harness.conversations = Conversations{Known: true, Working: 1, Waiting: 1}
		monitor.machine = func() Reading { return bad(healthreport.ReasonDiskLow) }
		third := read()

		if got := third.Working; got.State != healthreport.AgentWaits || !got.Since.Equal(began.Add(3*time.Minute)) {
			t.Errorf("working = %+v", got)
		}

		// It is still false, for another reason, so it has been false as long.
		monitor.machine = func() Reading { return bad(healthreport.ReasonMemoryLow) }

		healthy := conditionOf(t, read(), healthreport.MachineHealthy)
		if *healthy.Reason != healthreport.ReasonMemoryLow || !healthy.Since.Equal(began.Add(3*time.Minute)) {
			t.Errorf("machine = %+v", healthy)
		}

		harness.conversations = Conversations{Working: 7}
		if got := read().Working; got != (healthreport.AgentWorking{State: healthreport.AgentUnknown}) {
			t.Errorf("unreadable conversations = %+v", got)
		}

		harness.conversations = Conversations{Known: true}

		if got := read().Working; got.State != healthreport.AgentIdle || got.Since.IsZero() {
			t.Errorf("no conversations = %+v", got)
		}

		harness.conversations = Conversations{Known: true, Idle: 5000}

		if got := read().Working; got.ConversationsIdle != mostConversations {
			t.Errorf("many conversations = %+v", got)
		}
	})
}

// TestStandingIsReadAgain: every 15 minutes while all is well, and at every report
// while it is not.
func TestStandingIsReadAgain(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		harness := workingWell()
		monitor := testMonitor(t, harness, "")

		reads := func(reports int) int {
			before := harness.standingRead

			for range reports {
				monitor.Read(t.Context())
				time.Sleep(time.Minute)
			}

			return harness.standingRead - before
		}

		if got := reads(30); got != 2 || harness.conversationsRead != 30 {
			t.Errorf("in 30 minutes: %d and %d", got, harness.conversationsRead)
		}

		harness.standing = Standing{Ready: bad(healthreport.ReasonNotInstalled), SignedIn: unknown}
		asked := harness.conversationsRead

		if got := reads(5); got != 5 || harness.conversationsRead != asked {
			t.Errorf("not installed: read %d times, and its conversations %d", got, harness.conversationsRead-asked)
		}

		harness.standing = workingWell().standing
		harness.standing.SignInExpiresAt = time.Now().Add(150 * time.Second)

		if got := reads(3); got != 1 {
			t.Errorf("before the sign-in ends: %d", got)
		}

		if got := reads(1); got != 1 {
			t.Errorf("after the sign-in ended: %d", got)
		}
	})
}

func TestReporterVersion(t *testing.T) {
	t.Parallel()

	for version, want := range map[string]string{
		"0.8.0": "0.8.0", "dev": "dev", "0.8.0-rc.1+2": "0.8.0-rc.1+2",
		"": "unknown", "built at /home/me": "unknown", strings.Repeat("1", 51): "unknown",
	} {
		if got := reporterVersion(version); got != want {
			t.Errorf("%q: got %q, want %q", version, got, want)
		}
	}

	for goos, want := range map[string]string{"linux": "LINUX", "darwin": "MACOS", "windows": "WINDOWS"} {
		if got := operatingSystem(goos); got != want {
			t.Errorf("%s: got %s", goos, got)
		}
	}
}

func TestWireTimeLeavesOutWhatNoClockShows(t *testing.T) {
	t.Parallel()

	for _, at := range []time.Time{{}, time.Unix(0, 0), time.Date(9999, 12, 31, 23, 59, 0, 0, time.FixedZone("", -3600))} {
		if got := wireTime(at); !got.IsZero() {
			t.Errorf("%s became %s", at, got)
		}
	}
}

func TestReporterID(t *testing.T) {
	t.Parallel()

	file := filepath.Join(t.TempDir(), "agent", "reporter-id")

	made, err := ReporterID(file)
	if err != nil || uuid.Validate(made) != nil {
		t.Fatalf("made %q, %v", made, err)
	}

	if kept, keptErr := ReporterID(file); kept != made || keptErr != nil {
		t.Errorf("kept %q, %v, want %q", kept, keptErr, made)
	}

	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}

	if info.Mode().Perm()&0o077 != 0 && os.PathSeparator == '/' {
		t.Errorf("mode = %s", info.Mode())
	}

	if err = os.WriteFile(file, []byte("not an id"), 0o600); err != nil {
		t.Fatal(err)
	}

	if again, againErr := ReporterID(file); again == made || uuid.Validate(again) != nil || againErr != nil {
		t.Errorf("after damage: %q, %v", again, againErr)
	}

	// A directory where the file belongs: there is an id all the same.
	blocked := t.TempDir()
	if id, blockedErr := ReporterID(blocked); uuid.Validate(id) != nil || blockedErr == nil {
		t.Errorf("not kept: %q, %v", id, blockedErr)
	}
}
