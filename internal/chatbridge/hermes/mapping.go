package hermes

import (
	"slices"

	"github.com/musher-dev/musher-cli/internal/chatbridge/loose"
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
func mapEvent(event loose.Object, run wire.Turn) mapped {
	doing := wire.Doing{ThreadID: run.ThreadID, TurnID: &run.TurnID}

	switch name := event.Text("event"); loose.Value(name) {
	case "message.delta":
		if text := event.Text("delta"); text != nil {
			return mapped{events: []wire.Event{&wire.MessageDelta{Turn: run, Text: *text}}}
		}
	case "tool.started":
		return mapped{events: []wire.Event{&wire.ToolStarted{
			Doing: doing, ToolCallID: event.Text("tool_call_id"), Name: event.Text("tool"), Summary: event.Text("preview"),
		}}}
	case "tool.completed":
		status := wire.ToolOK
		if loose.IsTrue(event["error"]) {
			status = wire.ToolError
		}

		return mapped{events: []wire.Event{&wire.ToolCompleted{
			Doing: doing, ToolCallID: event.Text("tool_call_id"), Name: event.Text("tool"), Status: status,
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
		detail := wire.Clip(loose.Spelled(event["error"], "the run failed"), maxDetail)

		return mapped{over: true, events: []wire.Event{
			&wire.TurnFailed{Turn: run, Problem: wire.Problem{Code: wire.HarnessError, Detail: detail}},
		}}
	case "run.cancelled", "run.interrupted":
		return mapped{over: true, events: []wire.Event{&wire.TurnAborted{Turn: run}}}
	}

	return mapped{}
}

func approvalOf(event loose.Object, doing wire.Doing) mapped {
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

	summary := loose.Spelled(event["command"], loose.Spelled(event["description"], ""))

	return mapped{
		approvalID: id,
		approval:   &approval{turnID: loose.Value(doing.TurnID), generation: event["execution_generation"]},
		events: []wire.Event{&wire.ApprovalRequested{
			Doing: doing, ApprovalID: id, Kind: wire.ApprovalOfCommand, Summary: wire.Clip(summary, maxSummary), Choices: choices,
		}},
	}
}

func approvalID(event loose.Object) string {
	if id := event.Text("prompt_id"); id != nil {
		return *id
	}

	return loose.Value(event.Text("request_id"))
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
func completedOf(event loose.Object, run wire.Turn, before, after loose.Object) *wire.TurnCompleted {
	done := &wire.TurnCompleted{Turn: run}

	if text, ok := event["output"].(string); ok {
		done.Text = &text
	}

	usage := event.Object("usage")
	if usage == nil {
		return done
	}

	added := func(name string) *int64 {
		if before == nil || after == nil {
			return nil
		}

		return new(loose.Value(after.Whole(name)) - loose.Value(before.Whole(name)))
	}

	done.Usage = &wire.Usage{
		InputTokens:      usage.Whole("input_tokens"),
		OutputTokens:     usage.Whole("output_tokens"),
		CacheReadTokens:  added("cache_read_tokens"),
		CacheWriteTokens: added("cache_write_tokens"),
		ModelCalls:       added("api_call_count"),
	}

	return done
}

// sessionOf is the row of a session in an answer that is about it, or that lists it.
func sessionOf(answer loose.Object, threadID string) loose.Object {
	for _, row := range append([]loose.Object{answer.Object("session")}, answer.Rows("data", "sessions")...) {
		if loose.Value(row.Text("id")) == threadID {
			return row
		}
	}

	return nil
}

func threadOf(row loose.Object) wire.ThreadSummary {
	return wire.ThreadSummary{
		ID: loose.Spelled(row["id"], ""), Title: row.Text("title"),
		CreatedAt: loose.MomentOf(row["started_at"]), UpdatedAt: loose.MomentOf(row["last_active"]),
	}
}

// messagesOf leaves out what is no message: the rows that Hermes keeps for itself, and
// the empty ones that an assistant leaves when it only uses a tool.
func messagesOf(answer loose.Object) []wire.ThreadMessage {
	var messages []wire.ThreadMessage

	for _, row := range answer.Rows("data", "messages") {
		message := wire.ThreadMessage{Role: wire.Role(loose.Value(row.Text("role"))), Text: loose.TextOf(row["content"]), CreatedAt: loose.MomentOf(row["timestamp"])}
		if id := loose.Spelled(row["id"], ""); id != "" {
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
			message.ToolName = row.Text("tool_name")
		default:
			continue
		}

		messages = append(messages, message)
	}

	return messages
}
