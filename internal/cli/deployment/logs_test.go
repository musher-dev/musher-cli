package deployment

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/client"
)

func logEntry(message, severity, replica string) client.LogEntry {
	return client.LogEntry{
		Message:   message,
		Severity:  severity,
		ReplicaID: replica,
		Stream:    client.LogStreamRuntime,
		Timestamp: client.APITime{Time: time.Date(2026, 4, 1, 10, 0, 0, 0, time.UTC)},
	}
}

func TestLogTimestampsPrefixTheLine(t *testing.T) {
	t.Parallel()

	out, stdout, _ := clitest.Writer(true, false)
	entry := logEntry("hello", "INFO", "r1")

	writeLogEntry(out, &entry, true)
	writeLogEntry(out, &entry, false)

	if stdout.String() != "2026-04-01T10:00:00Z hello\nhello\n" {
		t.Errorf("stdout = %q, want a timestamp prefix when asked for", stdout.String())
	}
}

func TestLogJSONModeWritesOneObjectPerLine(t *testing.T) {
	t.Parallel()

	out, stdout, _ := clitest.Writer(false, true)

	for _, message := range []string{"first", "second"} {
		entry := logEntry(message, "INFO", "r1")
		writeLogEntry(out, &entry, false)
	}

	lines := strings.Split(strings.TrimRight(stdout.String(), "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("lines = %d, want JSON Lines", len(lines))
	}

	for _, line := range lines {
		var payload logPayload
		if err := json.Unmarshal([]byte(line), &payload); err != nil {
			t.Fatalf("line %q is not JSON: %v", line, err)
		}
	}
}

func TestLogsCommandShape(t *testing.T) {
	t.Parallel()

	cmd := NewLogs(kit.Factory{})

	if cmd.Name() != "logs" {
		t.Errorf("name = %q", cmd.Name())
	}

	for _, flag := range []string{"follow", "stream", "replica", "severity", "tail", "timestamps"} {
		if cmd.Flags().Lookup(flag) == nil {
			t.Errorf("missing flag --%s", flag)
		}
	}

	for flag, short := range map[string]string{"follow": "f", "tail": "n"} {
		if got := cmd.Flags().Lookup(flag).Shorthand; got != short {
			t.Errorf("--%s shorthand = %q, want %q", flag, got, short)
		}
	}
}
