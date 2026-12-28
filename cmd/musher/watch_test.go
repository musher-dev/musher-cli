package main

import (
	"strings"
	"testing"
	"time"
)

func TestDeployInterruptWindow(t *testing.T) {
	t.Parallel()

	guard := &deployInterrupt{}
	start := time.Now()

	if guard.record(start) {
		t.Error("the first interrupt is a detach, not an abort")
	}

	if !guard.interrupted() || guard.aborted() {
		t.Errorf("after one interrupt: interrupted=%v aborted=%v", guard.interrupted(), guard.aborted())
	}

	if !guard.record(start.Add(time.Second)) {
		t.Error("a second interrupt inside the window must abort")
	}

	if guard.interrupted() || !guard.aborted() {
		t.Errorf("after two interrupts: interrupted=%v aborted=%v", guard.interrupted(), guard.aborted())
	}
}

func TestDeployInterruptOutsideTheWindowIsAnotherDetach(t *testing.T) {
	t.Parallel()

	guard := &deployInterrupt{}
	start := time.Now()

	guard.record(start)

	if guard.record(start.Add(10 * time.Second)) {
		t.Error("a late second interrupt is not a deliberate double Ctrl-C")
	}
}

func TestWatchWithInterruptCancelsOnStop(t *testing.T) {
	t.Parallel()

	out, _, _ := testWriter(false, false)

	ctx, guard, stop := watchWithInterrupt(t.Context(), out, "api")
	stop()

	<-ctx.Done()

	if guard.interrupted() || guard.aborted() {
		t.Error("stopping the guard is not an interrupt")
	}

	// Stopping twice must be safe: it happens on every deferred cleanup path.
	stop()
}

func TestRenderDetachNoticeNamesTheResumeCommands(t *testing.T) {
	t.Parallel()

	out, stdout, stderr := testWriter(true, false)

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
