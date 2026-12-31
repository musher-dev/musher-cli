package opencode

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/chatbridge/loose"
	"github.com/musher-dev/musher-cli/internal/chatbridge/wire"
)

const (
	hello  = "Hello from the stub model. You said: Say hi."
	read   = "I read the file. The stub says: done reading."
	remove = "rm -r /tmp/probe"
	asked  = "ApprovalRequested " + remove + "\n\n“Always” allows: rm * [once always deny]"
)

// TestRecordings has the driver hear what the real OpenCode said.
func TestRecordings(t *testing.T) {
	t.Parallel()

	reading := []string{"MessageDelta I read t", "MessageDelta he file. The stub says: ", "MessageDelta done reading."}
	during := func(before []string, after ...string) []string { return append(append(before, reading...), after...) }

	for name, want := range map[string][]string{
		"turn-text": {
			"TurnStarted", "MessageDelta Hello fr", "MessageDelta om the stub model. You s", "MessageDelta aid: Say hi.", "TurnCompleted " + hello,
		},
		"turn-tool": during([]string{"TurnStarted", "ToolStarted read /work/hello.txt", "ToolCompleted read ok"}, "TurnCompleted "+read),
		"turn-approval-once": during([]string{
			"TurnStarted", "ToolStarted shell " + remove, asked, "ApprovalSettled once", "ToolCompleted shell ok",
		}, "TurnCompleted "+read),
		"turn-approval-deny": during([]string{
			"TurnStarted", "ToolStarted shell " + remove, asked, "ApprovalSettled deny", "ToolCompleted shell error",
		}, "TurnCompleted "+read),
		"turn-aborted": {"TurnStarted", "TurnAborted"},
		"turn-failed":  {"TurnStarted", "TurnFailed The model refused the request"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			withFake(t, func(f *fake) {
				f.sent()
				f.replay(name)
				f.wants(want...)
			})
		})
	}
}

// replay sends a message, and has OpenCode say what it said in a recording. The sessions
// are the thread and an agent that it started.
func (f *fake) replay(name string) {
	f.t.Helper()

	lines := recording(f.t, name)
	names := map[string]string{}

	for _, line := range lines {
		event, _ := loose.Parse([]byte(line))
		data := event.Object("data")

		if parent := data.Text("parentID"); parent != nil {
			names[*parent], names[loose.Value(data.Text("sessionID"))] = "t", "helper"
		} else if len(names) == 0 {
			names[loose.Value(data.Text("sessionID"))] = "t"
		}

		if id := data.Text("inboxID"); id != nil && len(names) == 1 && names[idOf(commandID)] == "" {
			names[*id], names[idOf(commandID)] = idOf(commandID), "-"
		}
	}

	delete(names, idOf(commandID))
	f.send(commandID)

	for _, line := range lines {
		for old, now := range names {
			line = strings.ReplaceAll(line, old, now)
		}

		f.streams(line)
	}
}

func TestATurnLastsUntilItsAgentsReport(t *testing.T) {
	t.Parallel()

	withFake(t, func(f *fake) {
		f.sent()
		f.replay("turn-delegated")

		got := f.sent()
		if len(got) == 0 || !strings.HasPrefix(got[len(got)-1], "TurnCompleted Hello from the stub model. You said: <background-result") {
			f.t.Errorf("sent %q", got)
		}

		all := strings.Join(got, "\n")
		for text, times := range map[string]int{"TurnStarted": 1, "TurnCompleted": 1, "ToolStarted": 1, "ApprovalRequested": 1, "ApprovalSettled once": 1} {
			if found := strings.Count(all, text); found != times {
				f.t.Errorf("%d of %s, want %d", found, text, times)
			}
		}
	})
}

func TestUsageIsThatOfEachCall(t *testing.T) {
	t.Parallel()

	var spent reply

	for _, text := range []string{
		`{"input":10,"output":2,"reasoning":5,"cache":{"read":100,"write":1}}`,
		`{"input":20,"output":3,"reasoning":0,"cache":{"read":200,"write":0}}`,
	} {
		tokens, _ := loose.Parse([]byte(text))
		spent.used(tokens)
	}

	spent.used(nil)

	text, err := json.Marshal(spent.completed(wire.Turn{}).Usage)
	if err != nil || string(text) != `{"inputTokens":30,"outputTokens":10,"cacheReadTokens":300,"cacheWriteTokens":1,"modelCalls":2}` {
		t.Errorf("used %s, %v", text, err)
	}
}
