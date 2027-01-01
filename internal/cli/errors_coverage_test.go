package cli

import (
	"errors"
	"strings"
	"testing"

	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

func TestRenderHealthProbe(t *testing.T) {
	// Use a non-routable address to ensure the probe completes quickly.
	t.Setenv("MUSHER_API_URL", "http://192.0.2.1:1")

	out, _, _ := newTestWriter()

	cliErr := &clierrors.CLIError{
		Message: "auth error",
		Code:    clierrors.ExitAuth,
		Cause:   errors.New("credential failure"),
		Hint:    "Try re-authenticating",
	}

	// renderHealthProbe should not panic.
	renderHealthProbe(out, cliErr)
}

func TestRenderHealthProbeUnreachable(t *testing.T) {
	// Nothing answers on this port.
	t.Setenv("MUSHER_API_URL", "http://127.0.0.1:1")

	out, stdout, stderr := newTestWriter()

	cliErr := &clierrors.CLIError{
		Hint:    "Start it from a file",
		Message: "network error",
		Code:    clierrors.ExitNetwork,
		Cause:   errors.New("connection refused"),
	}

	renderHealthProbe(out, cliErr)

	for _, want := range []string{"is not reachable", "Start it from a file"} {
		if said := stdout.String() + stderr.String(); !strings.Contains(said, want) {
			t.Errorf("%q is not in %q", want, said)
		}
	}
}
