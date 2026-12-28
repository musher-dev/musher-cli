package machine

import (
	"encoding/json"
	"testing"

	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	"github.com/musher-dev/musher-cli/internal/cli/kit"
)

func TestDoctorCmdRejectsArgs(t *testing.T) {
	cmd := NewDoctor(kit.Factory{})
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true
	cmd.SetArgs([]string{"extra"})

	if err := cmd.Execute(); err == nil {
		t.Error("expected error for extra args")
	}
}

func TestDoctorAnswersWithJSON(t *testing.T) {
	t.Setenv("MUSHER_HOME", t.TempDir())
	t.Setenv("MUSHER_API_URL", "http://127.0.0.1:1")
	t.Setenv("MUSHER_API_KEY", "")

	stdout, stderr, err := clitest.Execute(t, NewDoctor(kit.Factory{}), true)
	if err != nil || stderr != "" {
		t.Fatalf("err = %v, stderr = %q", err, stderr)
	}

	var report struct {
		Checks []struct{ Name, Status, Message string }
		Passed int
		Failed int
	}
	if err = json.Unmarshal([]byte(stdout), &report); err != nil || len(report.Checks) == 0 || report.Failed == 0 {
		t.Errorf("report = %+v, %v, want the checks, with the API unreachable", report, err)
	}
}
