package agenthealth

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/musher-dev/musher-cli/internal/healthreport"
)

var testNow = time.Date(2026, 12, 26, 14, 0, 0, 0, time.UTC)

// leave writes files into a conditions directory.
func leave(t *testing.T, files map[string]string) string {
	t.Helper()

	dir := t.TempDir()

	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	return dir
}

func encoded(t *testing.T, conditions []healthreport.AgentCondition) string {
	t.Helper()

	data, err := json.Marshal(conditions)
	if err != nil {
		t.Fatal(err)
	}

	return string(data)
}

const disconnected = `{"type":"CHANNEL_CONNECTED","status":"FALSE","reason":"Disconnected","since":"2026-12-26T13:00:00Z","resetsAt":null}`

func TestReadContributions(t *testing.T) {
	t.Parallel()

	file := func(conditions, validUntil string) string {
		return `{"conditions": [` + conditions + `], "validUntil": "` + validUntil + `"}`
	}

	const later = "2026-12-26T14:05:00Z"

	limited := `{"type":"WITHIN_USAGE_LIMIT","status":"FALSE","reason":"LimitReached",` +
		`"since":"2026-12-26T08:30:00-05:00","resetsAt":"2026-12-26T18:00:00Z","note":"someone@example.com"}`

	for name, test := range map[string]struct {
		files map[string]string
		want  string
	}{
		"one": {map[string]string{"inbox.json": file(disconnected, later)}, "[" + disconnected + "]"},
		"times in UTC, and nothing it does not know": {
			map[string]string{"limit.json": file(limited, later)},
			`[{"type":"WITHIN_USAGE_LIMIT","status":"FALSE","reason":"LimitReached",` +
				`"since":"2026-12-26T13:30:00Z","resetsAt":"2026-12-26T18:00:00Z"}]`,
		},
		"an unknown reason goes, and its condition stays": {
			map[string]string{"a.json": file(strings.Replace(disconnected, "Disconnected\"", "see /home/me\"", 1), later)},
			"[" + strings.Replace(disconnected, `"Disconnected"`, "null", 1) + "]",
		},
		"a reason of what is true goes": {
			map[string]string{"a.json": file(strings.Replace(disconnected, "FALSE", "TRUE", 1), later)},
			"[" + strings.Replace(strings.Replace(disconnected, "FALSE", "TRUE", 1), `"Disconnected"`, "null", 1) + "]",
		},
		"an unknown type or status, and no since": {
			map[string]string{"a.json": file(
				strings.Replace(disconnected, "CHANNEL_CONNECTED", "MOOD", 1)+","+
					strings.Replace(disconnected, "FALSE", "MAYBE", 1)+","+
					strings.Replace(disconnected, `"2026-12-26T13:00:00Z"`, "null", 1), later)},
			"null",
		},
		"out of date":       {map[string]string{"a.json": file(disconnected, "2026-12-26T14:00:00Z")}, "null"},
		"never valid":       {map[string]string{"a.json": `{"conditions": [` + disconnected + `]}`}, "null"},
		"half written":      {map[string]string{"a.json": file(disconnected, later)[:40]}, "null"},
		"too large":         {map[string]string{"a.json": file(disconnected, later) + strings.Repeat(" ", mostContribution)}, "null"},
		"another extension": {map[string]string{"a.json.tmp": file(disconnected, later)}, "null"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if got := encoded(t, readContributions(leave(t, test.files), testNow)); got != test.want {
				t.Errorf("got  %s\nwant %s", got, test.want)
			}
		})
	}

	if got := readContributions(filepath.Join(t.TempDir(), "none"), testNow); got != nil {
		t.Errorf("no directory gave %+v", got)
	}
}

func TestContributionsArePlainFiles(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("a symbolic link needs a right of its own on Windows")
	}

	content := `{"conditions": [` + disconnected + `], "validUntil": "2026-12-26T14:05:00Z"}`
	elsewhere := leave(t, map[string]string{"real.json": content})
	dir := t.TempDir()

	if err := os.Symlink(filepath.Join(elsewhere, "real.json"), filepath.Join(dir, "link.json")); err != nil {
		t.Fatal(err)
	}

	if err := os.Mkdir(filepath.Join(dir, "directory.json"), 0o700); err != nil {
		t.Fatal(err)
	}

	if got := readContributions(dir, testNow); got != nil {
		t.Errorf("got %+v", got)
	}
}

func TestMergeConditions(t *testing.T) {
	t.Parallel()

	of := func(status string, minute int) healthreport.AgentCondition {
		return healthreport.AgentCondition{
			Type: healthreport.MachineHealthy, Status: status, Since: wireTime(testNow.Add(time.Duration(minute) * time.Minute)),
		}
	}

	for name, test := range map[string]struct{ own, file, want healthreport.AgentCondition }{
		"false from a file wins":    {of("TRUE", 1), of("FALSE", 2), of("FALSE", 2)},
		"false from the CLI wins":   {of("FALSE", 1), of("TRUE", 2), of("FALSE", 1)},
		"true wins over unknown":    {of("UNKNOWN", 1), of("TRUE", 2), of("TRUE", 2)},
		"unknown wins over nothing": {of("TRUE", 1), of("UNKNOWN", 2), of("TRUE", 1)},
		"the CLI's own comes first": {of("FALSE", 1), of("FALSE", 2), of("FALSE", 1)},
	} {
		got := mergeConditions([]healthreport.AgentCondition{test.own}, []healthreport.AgentCondition{test.file})
		if len(got) != 1 || got[0] != test.want {
			t.Errorf("%s: got %+v, want %+v", name, got, test.want)
		}
	}
}
