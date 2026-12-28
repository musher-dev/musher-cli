package main

import (
	"testing"

	"github.com/musher-dev/musher-cli/internal/runner"
)

func TestRunnerModeIsHidden(t *testing.T) {
	runnerCmd, _, err := newRootCmd().Find([]string{"runner"})
	if err != nil {
		t.Fatal(err)
	}

	if !runnerCmd.Hidden {
		t.Error("musher runner is listed in help; it is for the host agent only")
	}
}

func TestRunnerBuildKitHostIgnoresTheGenericVariable(t *testing.T) {
	t.Setenv("BUILDKIT_HOST", "tcp://elsewhere:1234")
	t.Setenv("MUSHER_BUILDKIT_HOST", "")

	if got := runnerBuildKitHost(""); got != runner.DefaultBuildKitHost {
		t.Fatalf("runnerBuildKitHost = %q, want the guest socket", got)
	}

	t.Setenv("MUSHER_BUILDKIT_HOST", "unix:///tmp/bk.sock")

	if got := runnerBuildKitHost(""); got != "unix:///tmp/bk.sock" {
		t.Fatalf("runnerBuildKitHost = %q, want MUSHER_BUILDKIT_HOST", got)
	}

	if got := runnerBuildKitHost("tcp://flag:1"); got != "tcp://flag:1" {
		t.Fatalf("runnerBuildKitHost = %q, want the flag", got)
	}
}
