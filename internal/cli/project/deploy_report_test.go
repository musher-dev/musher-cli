package project

import (
	"strings"
	"testing"
	"time"

	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	"github.com/musher-dev/musher-cli/internal/workflow"
)

func TestDeployReporterRoutesEverythingToStderr(t *testing.T) {
	t.Parallel()

	out, stdout, stderr := clitest.Writer(true, false)
	reporter := newDeployReporter(out)

	reporter.Step(workflow.StepValidate, workflow.StateDone, "ghcr.io/acme/api:v1")
	reporter.Step(workflow.StepDeploy, workflow.StateFailed, "rejected")
	reporter.Step(workflow.StepWatch, workflow.StateSkipped, "detached")
	reporter.Step(workflow.StepResolve, workflow.StateRunning, "")
	reporter.Step("unknown-step", workflow.StateDone, "")
	reporter.Activity("IMAGE", "pulling image", time.Now())
	reporter.Note(workflow.NoteWarn, "stream unavailable")
	reporter.Note(workflow.NoteInfo, "carrying on")

	if stdout.Len() != 0 {
		t.Errorf("stdout = %q, want the narrative on stderr only", stdout.String())
	}

	story := stderr.String()
	for _, want := range []string{"Checking the request", "pulling image", "stream unavailable", "unknown-step"} {
		if !strings.Contains(story, want) {
			t.Errorf("stderr %q missing %q", story, want)
		}
	}
}

func TestDeployReporterIsSilentInMachineModes(t *testing.T) {
	t.Parallel()

	for _, mode := range []string{"json", "quiet"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()

			out, stdout, stderr := clitest.Writer(true, mode == "json")
			out.Quiet = mode == "quiet"

			reporter := newDeployReporter(out)
			reporter.Step(workflow.StepValidate, workflow.StateDone, "x")
			reporter.Activity("IMAGE", "pulling", time.Now())
			reporter.Note(workflow.NoteWarn, "careful")

			if stdout.Len() != 0 || stderr.Len() != 0 {
				t.Errorf("stdout=%q stderr=%q, want silence", stdout.String(), stderr.String())
			}
		})
	}
}

func TestDeployReporterStampsNonInteractiveOutput(t *testing.T) {
	t.Parallel()

	out, _, stderr := clitest.Writer(false, false)

	reporter := newDeployReporter(out)
	reporter.now = func() time.Time { return time.Date(2026, 4, 1, 9, 41, 5, 0, time.UTC) }

	reporter.Step(workflow.StepValidate, workflow.StateDone, "")
	reporter.Note(workflow.NoteInfo, "note")
	reporter.Activity("", "activity", time.Date(2026, 4, 1, 9, 42, 0, 0, time.UTC))

	story := stderr.String()
	if !strings.Contains(story, "09:41:05") {
		t.Errorf("stderr = %q, want a wall-clock stamp", story)
	}

	if !strings.Contains(story, "09:42:00") {
		t.Errorf("stderr = %q, want the activity's own timestamp", story)
	}
}

func TestDeployReporterDropsEmptyActivity(t *testing.T) {
	t.Parallel()

	out, _, stderr := clitest.Writer(true, false)

	newDeployReporter(out).Activity("KIND", "   ", time.Now())

	if stderr.Len() != 0 {
		t.Errorf("stderr = %q, want blank activity dropped", stderr.String())
	}
}
