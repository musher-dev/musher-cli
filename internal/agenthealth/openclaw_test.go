package agenthealth

import (
	"testing"

	"github.com/musher-dev/musher-cli/internal/healthreport"
)

func TestOpenClawStanding(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		version string
		err     error
		want    Standing
	}{
		"as it writes it": {version: "OpenClaw 2026.12.24 (f9a7b8a)\n", want: Standing{Version: "2026.12.24", Ready: good, SignedIn: unknown}},
		"a trial version": {version: "OpenClaw 2026.12.24-beta.1 (f9a7b8a)\n", want: Standing{Version: "2026.12.24-beta.1", Ready: good, SignedIn: unknown}},
		"other words":     {version: "hello\n", want: Standing{Ready: unknown, SignedIn: unknown}},
		"not there":       {err: errNotInstalled, want: Standing{Ready: bad(healthreport.ReasonNotInstalled), SignedIn: unknown}},
	} {
		reader := &OpenClaw{versionOnly{version: openClawVersion, ask: said{"--version": {stdout: test.version, err: test.err}}.claude().ask}}

		if got := reader.Standing(t.Context()); got != test.want {
			t.Errorf("%s: got %+v, want %+v", name, got, test.want)
		}

		if reader.Conversations(t.Context()).Known {
			t.Errorf("%s: its conversations are known", name)
		}
	}
}
