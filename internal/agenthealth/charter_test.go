package agenthealth

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/musher-dev/musher-cli/internal/env"
	"github.com/musher-dev/musher-cli/internal/healthreport"
)

func TestTheNoteAboutTheCharterIsReportedUntilItIsTakenAway(t *testing.T) {
	t.Parallel()

	file := filepath.Join(t.TempDir(), "agent", "charter.json")
	monitor := testMonitor(t, workingWell(), t.TempDir())
	monitor.charterFile = file

	if got := monitor.Read(t.Context()).Charter; got != nil {
		t.Errorf("without a note: %+v", got)
	}

	forget := KeepCharterNote(t.Context(), file, healthreport.CharterNotTold, healthreport.CharterTooLong)

	got := monitor.Read(t.Context()).Charter
	if got == nil || got.State != healthreport.CharterNotTold || got.Reason == nil || *got.Reason != healthreport.CharterTooLong {
		t.Fatalf("reported %+v", got)
	}

	if age := time.Since(got.ReadAt.Time); age < 0 || age > time.Minute {
		t.Errorf("read at %v", got.ReadAt)
	}

	forget()
	forget()

	if got := monitor.Read(t.Context()).Charter; got != nil {
		t.Errorf("after the harness ended: %+v", got)
	}
}

func TestANoteThatCannotBeUsedSaysNothing(t *testing.T) {
	t.Parallel()

	const at = `"readAt":"2027-01-01T10:00:00Z"`

	for name, test := range map[string]struct {
		content string
		want    string
	}{
		"no JSON":                  {"told", ""},
		"another state":            {`{"state":"my secret",` + at + `}`, ""},
		"no time":                  {`{"state":"TOLD"}`, ""},
		"told":                     {`{"state":"TOLD",` + at + `}`, "TOLD"},
		"a reason of its own":      {`{"state":"NOT_TOLD","reason":"my secret",` + at + `}`, "NOT_TOLD"},
		"a reason that is not its": {`{"state":"TOLD","reason":"NO_SPEC",` + at + `}`, "TOLD"},
		"too long":                 {`{"state":"TOLD",` + at + `,"x":"` + string(make([]byte, mostCharterNote)) + `"}`, ""},
	} {
		file := filepath.Join(t.TempDir(), "charter.json")
		if err := os.WriteFile(file, []byte(test.content), 0o600); err != nil {
			t.Fatal(err)
		}

		got := readCharter(file)

		switch {
		case test.want == "" && got != nil:
			t.Errorf("%s: %+v", name, got)
		case test.want != "" && (got == nil || got.State != test.want || got.Reason != nil):
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestAHarnessBesideAConnectionIsReadyWhenItAnswersThere(t *testing.T) {
	t.Parallel()

	answers := false
	harness := workingWell()
	beside := Beside(harness, func() bool { return answers })

	if got := beside.Standing(t.Context()); got.Ready != bad(healthreport.ReasonNotAnswering) || got.Version == "" {
		t.Errorf("while it does not answer: %+v", got)
	}

	answers = true

	if got := beside.Standing(t.Context()).Ready; got != good {
		t.Errorf("while it answers: %+v", got)
	}

	// What is known to be wrong already says more.
	answers, harness.standing.Ready = false, bad(healthreport.ReasonNotInstalled)

	if got := beside.Standing(t.Context()).Ready; got != bad(healthreport.ReasonNotAnswering) {
		t.Errorf("before its program is asked again: %+v", got)
	}

	beside = Beside(harness, func() bool { return answers })

	if got := beside.Standing(t.Context()).Ready; got != bad(healthreport.ReasonNotInstalled) {
		t.Errorf("not installed: %+v", got)
	}
}

func TestTheProgramBesideAConnectionIsStartedNowAndThen(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		harness := workingWell()
		harness.standing.SignedIn = unknown // as of each harness beside a connection
		monitor := testMonitor(t, Beside(harness, func() bool { return true }), t.TempDir())

		for range 15 {
			monitor.Read(t.Context())
			time.Sleep(time.Minute)
		}

		if harness.standingRead != 1 {
			t.Errorf("asked %d times in 15 minutes", harness.standingRead)
		}

		monitor.Read(t.Context())

		if harness.standingRead != 2 {
			t.Errorf("asked %d times after them", harness.standingRead)
		}

		harness.standing.Ready = bad(healthreport.ReasonNotInstalled)

		time.Sleep(standingLasts)
		monitor.Read(t.Context())
		monitor.Read(t.Context())

		if harness.standingRead != 4 {
			t.Errorf("asked %d times, and one that is not there is looked for each time", harness.standingRead)
		}
	})
}

func TestAHarnessIsAskedWithoutTheKeysOfMusher(t *testing.T) {
	t.Parallel()

	given := environmentOf([]string{"PATH=/bin", env.APIKey + "=a", env.ChatKey + "=b", env.ChatKeyFile + "=/run/key"}, []string{"X=1"})

	// The name of the file is no secret, and the harness could find it out anyhow.
	if want := []string{"PATH=/bin", env.ChatKeyFile + "=/run/key", "X=1"}; !slices.Equal(given, want) {
		t.Errorf("given %q", given)
	}
}
