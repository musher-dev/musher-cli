package main

import (
	"encoding/json"
	"testing"
)

func TestNewDoctorCmdRegistered(t *testing.T) {
	root := newRootCmd()

	found := false

	for _, cmd := range root.Commands() {
		if cmd.Name() == "doctor" {
			found = true

			break
		}
	}

	if !found {
		t.Fatal("doctor command not registered")
	}
}

func TestDoctorCmdRejectsArgs(t *testing.T) {
	cmd := newDoctorCmd()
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

	stdout, stderr, err := execute(t, newDoctorCmd(), true)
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
