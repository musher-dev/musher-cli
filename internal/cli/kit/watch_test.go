package kit

import (
	"strings"
	"testing"
	"time"

	"github.com/musher-dev/musher-cli/internal/cli/clitest"
)

func TestDeployInterruptWindow(t *testing.T) {
	t.Parallel()

	guard := &DeployInterrupt{}
	start := time.Now()

	if guard.record(start) {
		t.Error("the first interrupt is a detach, not an abort")
	}

	if !guard.Interrupted() || guard.Aborted() {
		t.Errorf("after one interrupt: interrupted=%v aborted=%v", guard.Interrupted(), guard.Aborted())
	}

	if !guard.record(start.Add(time.Second)) {
		t.Error("a second interrupt inside the window must abort")
	}

	if guard.Interrupted() || !guard.Aborted() {
		t.Errorf("after two interrupts: interrupted=%v aborted=%v", guard.Interrupted(), guard.Aborted())
	}
}

func TestDeployInterruptOutsideTheWindowIsAnotherDetach(t *testing.T) {
	t.Parallel()

	guard := &DeployInterrupt{}
	start := time.Now()

	guard.record(start)

	if guard.record(start.Add(10 * time.Second)) {
		t.Error("a late second interrupt is not a deliberate double Ctrl-C")
	}
}

func TestWatchWithInterruptCancelsOnStop(t *testing.T) {
	t.Parallel()

	out, _, _ := clitest.Writer(false, false)

	ctx, guard, stop := WatchWithInterrupt(t.Context(), out, "api")
	stop()

	<-ctx.Done()

	if guard.Interrupted() || guard.Aborted() {
		t.Error("stopping the guard is not an interrupt")
	}

	// Stopping twice must be safe: it happens on every deferred cleanup path.
	stop()
}

func TestRenderDetachNoticeNamesTheResumeCommands(t *testing.T) {
	t.Parallel()

	out, stdout, stderr := clitest.Writer(true, false)

	renderDetachNotice(out, "api")

	if stdout.Len() != 0 {
		t.Errorf("stdout = %q, want the notice on stderr only", stdout.String())
	}

	for _, want := range []string{"musher status api --watch", "musher logs api --follow"} {
		if !strings.Contains(stderr.String(), want) {
			t.Errorf("stderr %q missing %q", stderr.String(), want)
		}
	}
}
