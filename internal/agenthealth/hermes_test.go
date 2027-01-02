package agenthealth

import (
	"testing"

	"github.com/musher-dev/musher-cli/internal/healthreport"
)

func TestHermesStanding(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		version string
		err     error
		want    Standing
	}{
		"as it writes it": {
			version: "Hermes Agent v1.1.0 (2026.9.24) · upstream 064c0c9d\nInstall directory: /opt/hermes\n",
			want:    Standing{Version: "1.1.0", Ready: good, SignedIn: unknown},
		},
		"other words": {version: "hello\n", want: Standing{Ready: unknown, SignedIn: unknown}},
		"not there":   {err: errNotInstalled, want: Standing{Ready: bad(healthreport.ReasonNotInstalled), SignedIn: unknown}},
	} {
		reader := &Hermes{versionOnly{version: hermesVersion, ask: said{"--version": {stdout: test.version, err: test.err}}.claude().ask}}

		if got := reader.Standing(t.Context()); got != test.want {
			t.Errorf("%s: got %+v, want %+v", name, got, test.want)
		}

		if reader.Conversations(t.Context()).Known {
			t.Errorf("%s: its conversations are known", name)
		}
	}
}
