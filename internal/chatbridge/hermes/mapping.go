package hermes

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/musher-dev/musher-cli/internal/chatbridge/wire"
)

const (
	maxDetail  = 300
	maxSummary = 2000
)

// mapped is what one event of a run means.
type mapped struct {
	events []wire.Event
	// approval is set when the run waits for a person.
	approval   *approval
	approvalID string
	// over means that the run has ended, and completed that it did what it was asked.
	// The end of a completed one needs the session too: see completedOf.
	over, completed bool
}

// mapEvent reads an event of a run. One that the relay has no word for means nothing.
func mapEvent(event object, run wire.Turn) mapped {
	doing := wire.Doing{ThreadID: run.ThreadID, TurnID: &run.TurnID}

	switch name := event.text("event"); value(name) {
	case "message.delta":
		if text := event.text("delta"); text != nil {
			return mapped{events: []wire.Event{&wire.MessageDelta{Turn: run, Text: *text}}}
		}
	case "tool.started":
		return mapped{events: []wire.Event{&wire.ToolStarted{
			Doing: doing, ToolCallID: event.text("tool_call_id"), Name: event.text("tool"), Summary: event.text("preview"),
		}}}
	case "tool.completed":
		status := wire.ToolOK
		if isTrue(event["error"]) {
			status = wire.ToolError
		}

		return mapped{events: []wire.Event{&wire.ToolCompleted{
			Doing: doing, ToolCallID: event.text("tool_call_id"), Name: event.text("tool"), Status: status,
		}}}
	case "approval.request":
		return approvalOf(event, doing)
	case "approval.settled":
		if id := approvalID(event); id != "" {
			return mapped{events: []wire.Event{&wire.ApprovalSettled{Doing: doing, ApprovalID: id, Choice: choiceOf(event["choice"])}}}
		}
	case "run.completed":
		return mapped{over: true, completed: true}
	case "run.failed":
		detail := wire.Clip(spelled(event["error"], "the run failed"), maxDetail)

		return mapped{over: true, events: []wire.Event{
			&wire.TurnFailed{Turn: run, Problem: wire.Problem{Code: wire.HarnessError, Detail: detail}},
		}}
	case "run.cancelled", "run.interrupted":
		return mapped{over: true, events: []wire.Event{&wire.TurnAborted{Turn: run}}}
	}

	return mapped{}
}

func approvalOf(event object, doing wire.Doing) mapped {
	id := approvalID(event)
	if id == "" {
		return mapped{}
	}

	var choices []wire.Choice

	// Hermes also offers "session". The relay has no answer that lasts for a thread, so
	// it is not offered.
	if offered, ok := event["choices"].([]any); ok {
		for _, item := range offered {
			if choice := choiceOf(item); choice != nil {
				choices = append(choices, *choice)
			}
		}
	}

	if len(choices) == 0 {
		choices = []wire.Choice{wire.Once, wire.Deny}
	}

	summary := spelled(event["command"], spelled(event["description"], ""))

	return mapped{
		approvalID: id,
		approval:   &approval{turnID: value(doing.TurnID), generation: event["execution_generation"]},
		events: []wire.Event{&wire.ApprovalRequested{
			Doing: doing, ApprovalID: id, Kind: wire.ApprovalOfCommand, Summary: wire.Clip(summary, maxSummary), Choices: choices,
		}},
	}
}

func approvalID(event object) string {
	if id := event.text("prompt_id"); id != nil {
		return *id
	}

	return value(event.text("request_id"))
}

func choiceOf(said any) *wire.Choice {
	text, _ := said.(string) //nolint:errcheck // what is no text is no choice

	choice := wire.Choice(text)
	if !slices.Contains([]wire.Choice{wire.Once, wire.Always, wire.Deny}, choice) {
		return nil
	}

	return &choice
}

// completedOf is the end of a run. What the run cost is partly in its last event, and
// partly the difference between two rows of its session.
func completedOf(event object, run wire.Turn, before, after object) *wire.TurnCompleted {
	done := &wire.TurnCompleted{Turn: run}

	if text, ok := event["output"].(string); ok {
		done.Text = &text
	}

	usage := event.object("usage")
	if usage == nil {
		return done
	}

	added := func(name string) *int64 {
		if before == nil || after == nil {
			return nil
		}

		return new(value(after.whole(name)) - value(before.whole(name)))
	}

	done.Usage = &wire.Usage{
		InputTokens:      usage.whole("input_tokens"),
		OutputTokens:     usage.whole("output_tokens"),
		CacheReadTokens:  added("cache_read_tokens"),
		CacheWriteTokens: added("cache_write_tokens"),
		ModelCalls:       added("api_call_count"),
	}

	return done
}

// sessionOf is the row of a session in an answer that is about it, or that lists it.
func sessionOf(answer object, threadID string) object {
	for _, row := range append([]object{answer.object("session")}, answer.rows("data", "sessions")...) {
		if value(row.text("id")) == threadID {
			return row
		}
	}

	return nil
}

func threadOf(row object) wire.ThreadSummary {
	return wire.ThreadSummary{
		ID: spelled(row["id"], ""), Title: row.text("title"),
		CreatedAt: momentOf(row["started_at"]), UpdatedAt: momentOf(row["last_active"]),
	}
}

// messagesOf leaves out what is no message: the rows that Hermes keeps for itself, and
// the empty ones that an assistant leaves when it only uses a tool.
func messagesOf(answer object) []wire.ThreadMessage {
	var messages []wire.ThreadMessage

	for _, row := range answer.rows("data", "messages") {
		message := wire.ThreadMessage{Role: wire.Role(value(row.text("role"))), Text: textOf(row["content"]), CreatedAt: momentOf(row["timestamp"])}
		if id := spelled(row["id"], ""); id != "" {
			message.ID = &id
		}

		switch message.Role {
		case wire.User:
			// Hermes marks a message that it wrote itself, and puts the same mark on those
			// that the bridge sent. So nothing tells the two apart.
			message.Origin = wire.Member
		case wire.Assistant:
			if message.Text == "" {
				continue
			}
		case wire.Tool:
			message.ToolName = row.text("tool_name")
		default:
			continue
		}

		messages = append(messages, message)
	}

	return messages
}

// textOf is the text of a message, which is one, or a list of parts.
func textOf(content any) string {
	if text, ok := content.(string); ok {
		return text
	}

	var text strings.Builder

	for _, part := range (object{"parts": content}).rows("parts") {
		if value(part.text("type")) == "text" {
			text.WriteString(value(part.text("text")))
		}
	}

	return text.String()
}

// momentOf is a time of Hermes: seconds or milliseconds since 1970, or already a text.
func momentOf(said any) *string {
	switch said := said.(type) {
	case string:
		return &said
	case json.Number:
		seconds, err := said.Float64()
		if err != nil {
			return nil
		}

		milliseconds := seconds * 1000
		if seconds > 1e12 {
			milliseconds = seconds
		}

		return new(wire.Timestamp(time.UnixMilli(int64(milliseconds))))
	default:
		return nil
	}
}

// spelled is what Hermes said as a text, and other when it said nothing.
func spelled(said any, other string) string {
	switch said := said.(type) {
	case nil:
		return other
	case string:
		return said
	case json.Number:
		return said.String()
	default:
		text, err := json.Marshal(said)
		if err != nil {
			return fmt.Sprint(said)
		}

		return string(text)
	}
}

// isTrue reports whether Hermes means yes: an error is either a flag or a text.
func isTrue(said any) bool {
	switch said := said.(type) {
	case nil:
		return false
	case bool:
		return said
	case string:
		return said != ""
	case json.Number:
		return said.String() != "0"
	default:
		return true
	}
}

// value is what a pointer leads to, or the zero value.
func value[T any](pointer *T) T {
	if pointer == nil {
		var zero T

		return zero
	}

	return *pointer
}
