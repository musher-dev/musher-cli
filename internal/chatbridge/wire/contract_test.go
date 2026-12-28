package wire_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/musher-dev/musher-cli/internal/chatbridge/wire"
	"github.com/musher-dev/musher-cli/internal/testutil/bridgetest"
)

const commandID = "6b3f0f8e-5c1a-4d7e-9a5e-0d6c1c1f0a01"

// TestVendoredSchemasMatchTheirPin proves that the schemas are the release's, byte for
// byte.
//
//go:fix inline
func TestVendoredSchemasMatchTheirPin(t *testing.T) {
	t.Parallel()

	vendor := filepath.Join(bridgetest.Root(t), bridgetest.Vendor)

	raw, err := os.ReadFile(filepath.Join(vendor, "chat-bridge.json"))
	if err != nil {
		t.Fatal(err)
	}

	var pin struct {
		Interfaces []struct {
			Files []struct{ Path, SHA256 string }
		}
	}
	if err := json.Unmarshal(raw, &pin); err != nil || len(pin.Interfaces) != 1 || len(pin.Interfaces[0].Files) != 2 {
		t.Fatalf("the record: %v, %v", pin, err)
	}

	for _, file := range pin.Interfaces[0].Files {
		data, err := os.ReadFile(filepath.Join(vendor, file.Path))
		if err != nil {
			t.Fatal(err)
		}

		if sum := sha256.Sum256(data); hex.EncodeToString(sum[:]) != file.SHA256 {
			t.Errorf("%s has sha256 %x, the record says %s", file.Path, sum, file.SHA256)
		}
	}
}

// batchOf is a request with these events, each made to fit first.
func batchOf(t *testing.T, events ...wire.Event) []byte {
	t.Helper()

	encoded := make([]string, 0, len(events))

	for index, event := range events {
		fitting, ok := wire.Conform(event)
		if !ok {
			t.Fatalf("%T cannot be sent", event)
		}

		body, err := (&wire.Envelope{Seq: int64(index + 1), At: time.Now(), Event: fitting}).Encode()
		if err != nil {
			t.Fatal(err)
		}

		encoded = append(encoded, string(body))
	}

	return fmt.Appendf(nil, `{"instance":%q,"harness":"hermes","bridgeVersion":"1","events":[%s]}`, commandID, strings.Join(encoded, ","))
}

// everyEvent has one event of each kind, with every text and time that a harness
// decides as given.
func everyEvent(text string, number int64) []wire.Event {
	turn := wire.Turn{ThreadID: "t", TurnID: "r"}
	doing := wire.Doing{ThreadID: "t", TurnID: &text}

	return []wire.Event{
		&wire.BridgeStatus{State: wire.Unavailable},
		wire.Failed(commandID, wire.NotFound, text),
		&wire.CommandResult{CommandID: commandID, OK: true, Result: &wire.Outcome{Thread: &wire.ThreadRef{ID: "t"}}},
		&wire.CommandResult{CommandID: commandID, OK: true, Result: &wire.Outcome{TurnID: "r"}},
		&wire.CommandResult{CommandID: commandID, OK: true, Result: &wire.Outcome{}},
		&wire.CommandResult{CommandID: commandID, OK: true, Result: &wire.Outcome{Threads: []wire.ThreadSummary{
			{ID: "t", Title: &text, CreatedAt: &text, UpdatedAt: &text}, {ID: ""}, {ID: strings.Repeat("x", 257)},
		}}},
		&wire.CommandResult{CommandID: commandID, OK: true, Result: &wire.Outcome{Messages: []wire.ThreadMessage{
			{ID: &text, CreatedAt: &text, Role: wire.User, Text: text, Origin: wire.Member, Note: &text},
			{Role: wire.Assistant},
			{Role: wire.Tool, ToolName: &text},
		}}},
		&wire.TurnStarted{Turn: turn, CommandID: commandID},
		&wire.MessageDelta{Turn: turn, Text: "x"},
		&wire.MessageSnapshot{Turn: turn, Text: "x"},
		&wire.ToolStarted{Doing: doing, ToolCallID: &text, Name: &text, Summary: &text},
		&wire.ToolCompleted{Doing: doing, ToolCallID: &text, Name: &text, Status: wire.ToolOK},
		&wire.ApprovalRequested{
			Doing: doing, ApprovalID: "a", Kind: wire.ApprovalOfCommand, Summary: text, ExpiresAt: &text,
			Choices: []wire.Choice{wire.Once, wire.Once, wire.Deny},
		},
		&wire.ApprovalSettled{Doing: doing, ApprovalID: "a"},
		&wire.ApprovalSettled{Doing: doing, ApprovalID: "a", Choice: new(wire.Always)},
		&wire.TurnCompleted{Turn: turn},
		&wire.TurnCompleted{Turn: turn, Text: &text, Usage: &wire.Usage{
			InputTokens: &number, OutputTokens: &number, CacheReadTokens: &number, CacheWriteTokens: &number, ModelCalls: &number,
		}},
		&wire.TurnFailed{Turn: turn, Problem: wire.Problem{Code: wire.HarnessError, Detail: text}},
		&wire.TurnAborted{Turn: turn},
	}
}

func TestEveryEventIsAsTheContractSays(t *testing.T) {
	t.Parallel()

	schema := bridgetest.Schema(t, "event-batch")

	for name, text := range map[string]string{
		"usual": "2026-12-28T00:00:00.000Z", "empty": "", "long": strings.Repeat("é😀", 2000),
	} {
		for _, number := range []int64{-1, 0, 7} {
			body := batchOf(t, everyEvent(text, number)...)
			bridgetest.Check(t, schema, body)

			if strings.Contains(string(body), "\uFFFD") {
				t.Errorf("%s: a character was cut", name)
			}
		}
	}
}

func TestAnEventWithoutAnIDIsNotSent(t *testing.T) {
	t.Parallel()

	long := strings.Repeat("x", 257)

	for _, event := range []wire.Event{
		&wire.TurnStarted{ThreadID: "t", TurnID: "r", CommandID: "no uuid"},
		&wire.TurnAborted{ThreadID: "", TurnID: "r"},
		&wire.TurnFailed{ThreadID: "t", TurnID: long},
		&wire.TurnCompleted{ThreadID: "t"},
		&wire.MessageDelta{ThreadID: "t", TurnID: "r"},
		&wire.MessageSnapshot{ThreadID: "t", TurnID: "r"},
		&wire.ToolStarted{}, &wire.ToolCompleted{},
		&wire.ApprovalRequested{ThreadID: "t", ApprovalID: long, Choices: []wire.Choice{wire.Once}},
		&wire.ApprovalRequested{ThreadID: "t", ApprovalID: "a"},
		&wire.ApprovalSettled{ThreadID: "t"},
		wire.Failed("", wire.NotFound, "x"),
	} {
		if _, ok := wire.Conform(event); ok {
			t.Errorf("%T %+v can be sent", event, event)
		}
	}

	// A command is answered all the same.
	got, ok := wire.Conform(&wire.CommandResult{CommandID: commandID, OK: true, Result: &wire.Outcome{TurnID: long}})
	if result, _ := got.(*wire.CommandResult); !ok || result.OK || result.Result != nil || result.Error.Code != wire.HarnessError {
		t.Errorf("a result with an id too long: %+v, %v", got, ok)
	}
}

func TestEveryCommandOfTheContractIsRead(t *testing.T) {
	t.Parallel()

	schema := bridgetest.Schema(t, "command")

	for text, want := range map[string]wire.Command{
		`{"type":"thread.create"}`:                           {Type: wire.ThreadCreate},
		`{"type":"thread.list"}`:                             {Type: wire.ThreadList},
		`{"type":"thread.messages","threadId":"t"}`:          {Type: wire.ThreadMessages, ThreadID: "t"},
		`{"type":"message.send","threadId":"t","text":"hi"}`: {Type: wire.MessageSend, ThreadID: "t", Text: "hi"},
		`{"type":"turn.abort","threadId":"t","turnId":"r"}`:  {Type: wire.TurnAbort, ThreadID: "t", TurnID: "r"},
		`{"type":"approval.resolve","approvalId":"a","choice":"once"}`: {
			Type: wire.ApprovalResolve, ApprovalID: "a", Choice: wire.Once,
		},
	} {
		text = `{"commandId":"` + commandID + `",` + text[1:]
		bridgetest.Check(t, schema, []byte(text))

		want.ID = commandID
		if frame, ok := wire.ParseFrame(text); !ok || frame.Command == nil || *frame.Command != want {
			t.Errorf("%s was read as %+v", text, frame.Command)
		}
	}

	for _, text := range []string{"", "[]", "null", `{}`, `{"type":"thread.list"}`, `{"commandId":7,"type":"thread.list"}`, `{"commandId":"` + commandID + `"}`} {
		if frame, ok := wire.ParseFrame(text); ok {
			t.Errorf("%q was read as %+v", text, frame)
		}
	}
}

func TestClipKeepsCharactersWhole(t *testing.T) {
	t.Parallel()

	for text, want := range map[string]string{"": "", "ab": "ab", "abc": "ab…", "é😀": "é😀", "é😀é": "é😀…"} {
		if got := wire.Clip(text, 2); got != want {
			t.Errorf("Clip(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestTextIsSentAsItIs(t *testing.T) {
	t.Parallel()

	body := string(batchOf(t, &wire.MessageDelta{ThreadID: "t", TurnID: "r", Text: "<a & b>\u2028"}))
	if !strings.Contains(body, `<a & b>`) {
		t.Errorf("sent %s", body)
	}

	if kinds := strings.Count(body, `"type"`); kinds != 1 || !slices.Contains([]string{"{"}, body[:1]) {
		t.Errorf("sent %s", body)
	}
}
