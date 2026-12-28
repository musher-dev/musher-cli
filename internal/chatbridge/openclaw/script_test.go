package openclaw

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/musher-dev/musher-cli/internal/chatbridge/loose"
	"github.com/musher-dev/musher-cli/internal/chatbridge/wire"
	"github.com/musher-dev/musher-cli/internal/testutil/bridgetest"
)

// recorded is what the script that this bridge replaces did in a case: the requests it
// made of OpenClaw, the events it sent, its answers to the commands, and the threads it
// knew afterwards when those changed.
//
// The files turn-text, turn-tool and turn-approval-*, and two of the histories in
// commands.json, were recorded from a real OpenClaw. The others were written for what
// those lack. The script then ran on a gateway that played them.
type recorded struct {
	Calls   []call           `json:"calls"`
	Events  []map[string]any `json:"events"`
	Results []map[string]any `json:"results"`
	Threads []string         `json:"threads"`
}

func readTestdata(t *testing.T, name string, into any) {
	t.Helper()

	text, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}

	if err := json.Unmarshal(text, into); err != nil {
		t.Fatal(err)
	}
}

func scriptOf(t *testing.T) map[string]recorded {
	t.Helper()

	var all map[string]recorded

	readTestdata(t, "script.json", &all)

	return all
}

// played is a turn as OpenClaw told of it, and its history afterwards.
type played struct {
	threadID, turnID string
	frames           []json.RawMessage
	history          json.RawMessage
}

func turnIn(t *testing.T, name string) *played {
	t.Helper()

	text, err := os.ReadFile(filepath.Join("testdata", name+".jsonl"))
	if err != nil {
		t.Fatal(err)
	}

	turn := &played{}

	for line := range strings.Lines(string(text)) {
		var row struct {
			Frame   json.RawMessage `json:"frame"`
			History json.RawMessage `json:"history"`
		}
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			t.Fatal(err)
		}

		if row.Frame == nil {
			turn.history = row.History

			continue
		}

		if turn.frames = append(turn.frames, row.Frame); len(turn.frames) == 1 {
			frame, _ := loose.Parse(row.Frame)
			turn.threadID = loose.Value(frame.Object("payload").Text("sessionKey"))
			turn.turnID = loose.Value(frame.Object("payload").Text("runId"))
		}
	}

	return turn
}

// compare holds what the driver did to what the script did, member by member.
func (d *driven) compare(name string, want *recorded, results []*wire.CommandResult) {
	t := d.fake.t
	t.Helper()

	d.fake.mu.Lock()
	defer d.fake.mu.Unlock()

	if !slices.EqualFunc(d.fake.calls, want.Calls, func(one, other call) bool { return reflect.DeepEqual(one, other) }) {
		t.Errorf("%s: asked\n%v, want\n%v", name, d.fake.calls, want.Calls)
	}

	var events, answers []map[string]any

	for _, event := range d.events {
		// The driver says that it is connected too, which the script was not asked to.
		if _, isStatus := event.(*wire.BridgeStatus); !isStatus {
			events = append(events, asSent(t, event))
		}
	}

	for _, result := range results {
		answers = append(answers, asSent(t, result))
	}

	for what, pair := range map[string][2][]map[string]any{"event": {events, want.Events}, "result": {answers, want.Results}} {
		got, want := pair[0], pair[1]
		if len(got) != len(want) {
			t.Errorf("%s: %d of the kind %s, want %d", name, len(got), what, len(want))

			continue
		}

		for index := range got {
			if !reflect.DeepEqual(got[index], want[index]) {
				t.Errorf("%s: %s %d is\n%v, want\n%v", name, what, index+1, got[index], want[index])
			}
		}
	}
}

// asSent is an event as the relay gets it, without its number and time.
func asSent(t *testing.T, event wire.Event) map[string]any {
	t.Helper()

	fitting, ok := wire.Conform(event)
	if !ok {
		t.Fatalf("%+v cannot be sent", event)
	}

	text, err := (&wire.Envelope{Seq: 1, At: time.Now(), Event: fitting}).Encode()
	if err != nil {
		t.Fatal(err)
	}

	bridgetest.Check(t, bridgetest.Schema(t, "event-batch"),
		fmt.Appendf(nil, `{"instance":%q,"harness":%q,"bridgeVersion":"1","events":[%s]}`, commandID, Name, text))

	var sent map[string]any
	if err := json.Unmarshal(text, &sent); err != nil {
		t.Fatal(err)
	}

	delete(sent, "seq")
	delete(sent, "at")

	// The script left it out, and the contract takes either.
	if summary, ok := sent["summary"]; ok && summary == nil {
		delete(sent, "summary")
	}

	return sent
}

// asResult is the result of a command, as dispatching it makes it.
func asResult(outcome *wire.Outcome, err error) *wire.CommandResult {
	if err == nil {
		return &wire.CommandResult{CommandID: commandID, OK: true, Result: outcome}
	}

	code := wire.HarnessError

	if known, ok := err.(*wire.CommandError); ok { //nolint:errorlint // as it is
		code = known.Code
	}

	return wire.Failed(commandID, code, err.Error())
}

// TestTurnsAreAsTheScriptHadThem plays each turn through the whole driver.
func TestTurnsAreAsTheScriptHadThem(t *testing.T) {
	t.Parallel()

	seen := 0

	for name, want := range scriptOf(t) {
		if !strings.HasPrefix(name, "turn-") {
			continue
		}

		seen++

		t.Run(name, func(t *testing.T) {
			t.Parallel()

			turn := turnIn(t, name)
			dir := home(t, turn.threadID)

			synctest.Test(t, func(t *testing.T) { replay(t, dir, name, turn, &want) })
		})
	}

	if seen != 13 {
		t.Errorf("replayed %d turns", seen)
	}
}

func replay(t *testing.T, dir, name string, turn *played, want *recorded) {
	t.Helper()

	settled := make(chan struct{})
	isAsked := strings.HasPrefix(name, "turn-approval")

	play := func(from *client) {
		for _, frame := range turn.frames {
			from.write(frame)

			if isAsked && strings.Contains(string(frame), "exec.approval.requested") {
				<-settled
			}
		}
	}

	f := &fake{t: t, answer: func(from *client, asked call) map[string]any {
		switch asked.Method {
		case "chat.send":
			time.AfterFunc(time.Millisecond, func() { play(from) })

			return good(map[string]any{"runId": turn.turnID, "status": "started"})
		case "chat.history":
			if turn.history == nil {
				return bad("INTERNAL", "no")
			}

			return good(turn.history)
		case "approval.resolve":
			close(settled)
		}

		return good(map[string]any{})
	}}
	d := drive(t, dir, f)

	choice := wire.Once
	if strings.HasSuffix(name, "deny") {
		choice = wire.Deny
	}

	resolved := make(chan *wire.CommandResult, 1)
	d.saw = func(event wire.Event) {
		if asked, ok := event.(*wire.ApprovalRequested); ok && isAsked {
			go func() {
				resolved <- asResult(&wire.Outcome{}, d.ResolveApproval(t.Context(), asked.ApprovalID, choice))
			}()
		}
	}

	defer d.running()()

	time.Sleep(time.Second)

	turnID, err := d.Send(t.Context(), turn.threadID, "hello", commandID)
	results := []*wire.CommandResult{asResult(&wire.Outcome{TurnID: turnID}, err)}

	if isAsked {
		results = append(results, <-resolved)
	}

	time.Sleep(time.Second)

	d.compare(name, want, results)
}

// TestCommandsAreAsTheScriptHadThem does the same for the commands that start no turn.
func TestCommandsAreAsTheScriptHadThem(t *testing.T) {
	t.Parallel()

	var cases map[string]struct {
		Known   []string                    `json:"known"`
		Command wire.Command                `json:"command"`
		Answers map[string][]map[string]any `json:"answers"`
	}

	readTestdata(t, "commands.json", &cases)

	all := scriptOf(t)

	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			dir, want := home(t, test.Known...), all[name]

			synctest.Test(t, func(t *testing.T) {
				f := &fake{t: t, answer: func(_ *client, asked call) map[string]any {
					answers := test.Answers[asked.Method]
					if len(answers) == 0 {
						return good(map[string]any{})
					}

					if len(answers) > 1 {
						test.Answers[asked.Method] = answers[1:]
					}

					return answers[0]
				}}
				d := drive(t, dir, f)

				defer d.running()()

				time.Sleep(time.Second)
				d.compare(name, &want, []*wire.CommandResult{d.run(&test.Command)})
			})

			if want.Threads != nil {
				wantThreads(t, dir, want.Threads...)
			}
		})
	}

	if got := len(all) - 1 - 13; len(cases) != got {
		t.Errorf("%d cases, and the script had %d", len(cases), got)
	}
}

func (d *driven) run(command *wire.Command) *wire.CommandResult {
	t := d.fake.t
	t.Helper()

	ctx := t.Context()

	switch command.Type {
	case wire.ThreadCreate:
		id, err := d.CreateThread(ctx)

		return asResult(&wire.Outcome{Thread: &wire.ThreadRef{ID: id}}, err)
	case wire.ThreadList:
		threads, err := d.ListThreads(ctx)

		return asResult(&wire.Outcome{Threads: append([]wire.ThreadSummary{}, threads...)}, err)
	case wire.ThreadMessages:
		messages, err := d.Messages(ctx, command.ThreadID)

		return asResult(&wire.Outcome{Messages: append([]wire.ThreadMessage{}, messages...)}, err)
	case wire.MessageSend:
		id, err := d.Send(ctx, command.ThreadID, command.Text, commandID)

		return asResult(&wire.Outcome{TurnID: id}, err)
	case wire.TurnAbort:
		return asResult(&wire.Outcome{}, d.Abort(ctx, command.ThreadID, command.TurnID))
	case wire.ApprovalResolve:
		return asResult(&wire.Outcome{}, d.ResolveApproval(ctx, command.ApprovalID, command.Choice))
	default:
		t.Fatalf("no command %s", command.Type)

		return nil
	}
}
