package agent

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/musher-dev/musher-cli/internal/healthreport"
)

// TestTheHarnessThatIsReportedOn: where several are installed, the order of harness.All
// says which one it is, so a new one goes last there. Otherwise an upgrade would have a
// running agent reported as another harness.
func TestTheHarnessThatIsReportedOn(t *testing.T) {
	for name, given := range map[string]struct {
		installed []string
		stated    string
		want      string
	}{
		"Claude Code before the rest":   {[]string{"claude", "codex", "openclaw", "hermes"}, "", healthreport.HarnessClaudeCode},
		"Claude Code before OpenClaw":   {[]string{"claude", "openclaw"}, "", healthreport.HarnessClaudeCode},
		"Claude Code before Hermes":     {[]string{"claude", "hermes"}, "", healthreport.HarnessClaudeCode},
		"Codex before OpenClaw, Hermes": {[]string{"codex", "openclaw", "hermes"}, "", healthreport.HarnessCodex},
		"none":                          {nil, "", healthreport.HarnessClaudeCode},
		"a spec that names Codex":       {[]string{"claude", "codex"}, "Codex", healthreport.HarnessCodex},
		"a spec that names OpenClaw":    {[]string{"claude", "openclaw"}, "OpenClaw", healthreport.HarnessOpenClaw},
		"a spec that names Hermes":      {[]string{"codex", "hermes"}, "Hermes", healthreport.HarnessHermes},
	} {
		t.Run(name, func(t *testing.T) {
			bin := t.TempDir()
			t.Setenv("PATH", bin)

			for _, program := range given.installed {
				if runtime.GOOS == "windows" {
					program += ".exe"
				}

				if err := os.WriteFile(filepath.Join(bin, program), nil, 0o700); err != nil {
					t.Fatal(err)
				}
			}

			reader, err := reportedOn(&reportFlags{}, given.stated)
			if err != nil || reader.Kind() != given.want {
				t.Errorf("it reports on %v, %v, want %s", reader, err, given.want)
			}
		})
	}
}
