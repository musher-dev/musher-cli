package openclaw

import (
	"slices"
	"time"

	"github.com/musher-dev/musher-cli/internal/chatbridge/loose"
	"github.com/musher-dev/musher-cli/internal/chatbridge/wire"
)

// category is what the bridge files its sessions under. OpenClaw lists them beside those
// of its own pages.
const category = "musher-chat"

const maxSummary = 2000

// The kinds of approval that OpenClaw keeps apart.
const (
	ofCommand = "exec"
	ofPlugin  = "plugin"
)

// decisions are OpenClaw's words for the answers to an approval.
var decisions = map[wire.Choice]string{wire.Once: "allow-once", wire.Always: "allow-always", wire.Deny: "deny"}

func choiceOf(decision any) *wire.Choice {
	for choice, word := range decisions {
		if decision == word {
			return &choice
		}
	}

	return nil
}

// choicesOf are the answers that OpenClaw takes. It takes all when it says nothing, and
// one that it has no known word for can still be allowed once or denied.
func choicesOf(allowed any) []wire.Choice {
	words, ok := allowed.([]any)
	if !ok {
		return []wire.Choice{wire.Once, wire.Always, wire.Deny}
	}

	var choices []wire.Choice

	for _, word := range words {
		if choice := choiceOf(word); choice != nil {
			choices = append(choices, *choice)
		}
	}

	if len(choices) == 0 {
		return []wire.Choice{wire.Once, wire.Deny}
	}

	return choices
}

// chatOf is what an event of a turn means, and whether it is the turn's end. It is nil for
// one that a member need not see. What a completed turn used is not in its event.
func chatOf(payload loose.Object, turn wire.Turn) (meant wire.Event, isOver bool) {
	switch loose.Value(payload.Text("state")) {
	case "delta":
		text := payload.Text("deltaText")

		// OpenClaw replaces the text by nothing before each end, which has the whole text.
		if text == nil {
			return nil, false
		}

		if loose.IsTrue(payload["replace"]) {
			return &wire.MessageSnapshot{Turn: turn, Text: *text}, false
		}

		return &wire.MessageDelta{Turn: turn, Text: *text}, false
	case "final":
		text := loose.TextOf(payload.Object("message")["content"])

		return &wire.TurnCompleted{Turn: turn, Text: &text}, true
	case "error":
		detail := loose.Spelled(payload["errorMessage"], loose.Spelled(payload["errorKind"], "the turn failed"))

		return &wire.TurnFailed{Turn: turn, Problem: wire.Problem{Code: wire.HarnessError, Detail: wire.Clip(detail, maxDetail)}}, true
	case "aborted":
		return &wire.TurnAborted{Turn: turn}, true
	default:
		return nil, false
	}
}

// toolOf is what an event of a tool means. OpenClaw does not always name the turn.
func toolOf(payload loose.Object, threadID string) wire.Event {
	data := payload.Object("data")
	doing := wire.Doing{ThreadID: threadID, TurnID: payload.Text("runId")}
	call, name := firstText(data, "toolCallId", "id"), firstText(data, "name", "tool")

	switch loose.Value(data.Text("phase")) {
	case "start":
		return &wire.ToolStarted{Doing: doing, ToolCallID: call, Name: name}
	case "result", "end":
		status := wire.ToolOK
		if loose.IsTrue(data["isError"]) || loose.IsTrue(data["error"]) {
			status = wire.ToolError
		}

		return &wire.ToolCompleted{Doing: doing, ToolCallID: call, Name: name, Status: status}
	default:
		return nil
	}
}

// approval is a request for approval in a thread of the chat.
type approval struct {
	wire.Doing

	id, kind string
}

// approvalOf reads a request for approval, from its event or from a list of those that
// are open.
func approvalOf(kind string, payload loose.Object) approval {
	request := payload.Object("request")

	threadID := request.Text("sessionKey")
	if threadID == nil {
		threadID = payload.Text("sessionKey")
	}

	turnID := request.Text("runId")
	if turnID == nil {
		turnID = payload.Text("runId")
	}

	return approval{
		ThreadID: loose.Value(threadID), TurnID: turnID,
		id: loose.Value(firstText(payload, "id", "approvalId")), kind: kind,
	}
}

func requestedOf(asked *approval, payload loose.Object) *wire.ApprovalRequested {
	request := payload.Object("request")

	kind := ofPlugin
	if asked.kind == ofCommand {
		kind = wire.ApprovalOfCommand
	}

	summary := loose.Spelled(request["command"], loose.Spelled(payload["title"], loose.Spelled(request["title"], "")))

	var expiresAt *string
	if at := payload.Whole("expiresAtMs"); at != nil {
		expiresAt = new(wire.Timestamp(time.UnixMilli(*at)))
	}

	return &wire.ApprovalRequested{
		Doing: asked.Doing, ApprovalID: asked.id, Kind: kind, Summary: wire.Clip(summary, maxSummary),
		Choices: choicesOf(request["allowedDecisions"]), ExpiresAt: expiresAt,
	}
}

func firstText(from loose.Object, names ...string) *string {
	for _, name := range names {
		if text := from.Text(name); text != nil {
			return text
		}
	}

	return nil
}

func threadOf(row loose.Object) wire.ThreadSummary {
	return wire.ThreadSummary{
		ID: loose.Value(row.Text("key")), Title: firstText(row, "label", "title", "derivedTitle"),
		CreatedAt: loose.MomentOf(row["createdAt"]), UpdatedAt: loose.MomentOf(row["updatedAt"]),
	}
}

// ofHarness are the kinds of origin of a row that OpenClaw or another of its sessions
// wrote as if a person had. Any other row is the member's.
var ofHarness = []string{"internal_system", "inter_session"}

// originOf is who wrote a row of the user, and what kind of row it is.
func originOf(row loose.Object) (origin string, note *string) {
	from := row.Object("provenance")
	if !slices.Contains(ofHarness, loose.Value(from.Text("kind"))) {
		return wire.Member, nil
	}

	note = from.Text("sourceTool")
	if loose.Value(note) == "main_session_restart_recovery" {
		note = new("restart_recovery")
	}

	return "harness", note
}

// messagesOf leaves out what is no message, such as the row of an assistant that only
// used a tool.
func messagesOf(rows []loose.Object) []wire.ThreadMessage {
	var messages []wire.ThreadMessage

	for _, row := range rows {
		message := wire.ThreadMessage{ID: row.Object("__openclaw").Text("id"), CreatedAt: loose.MomentOf(row["timestamp"]), Text: loose.TextOf(row["content"])}
		if message.ID == nil {
			message.ID = row.Text("id")
		}

		switch loose.Value(row.Text("role")) {
		case "user":
			message.Role = wire.User
			message.Origin, message.Note = originOf(row)
		case "assistant":
			if message.Text == "" {
				continue
			}

			message.Role = wire.Assistant
		case "toolResult", "tool":
			message.Role = wire.Tool
			message.ToolName = firstText(row, "toolName", "name")
		default:
			continue
		}

		messages = append(messages, message)
	}

	return messages
}

// usageOf adds up what the model calls of a turn used. A turn that uses a tool has more
// than one. It is nil when the history has none of them.
func usageOf(rows []loose.Object, turnID string) *wire.Usage {
	calls := slices.DeleteFunc(callsIn(rows), func(row loose.Object) bool {
		return loose.Value(row.Object("__openclaw").Text("runId")) != turnID
	})

	if len(calls) == 0 {
		// Older rows do not name their turn. Then it is what came after the member's last
		// message. A row that OpenClaw wrote goes on with a turn, and starts none.
		start := 0

		for index, row := range rows {
			if origin, _ := originOf(row); origin == wire.Member && loose.Value(row.Text("role")) == "user" {
				start = index + 1
			}
		}

		calls = callsIn(rows[start:])
	}

	if len(calls) == 0 {
		return nil
	}

	sum := func(name string) *int64 {
		var total int64

		for _, row := range calls {
			total += loose.Value(row.Object("usage").Whole(name))
		}

		return &total
	}

	return &wire.Usage{
		InputTokens: sum("input"), OutputTokens: sum("output"), CacheReadTokens: sum("cacheRead"), CacheWriteTokens: sum("cacheWrite"),
		ModelCalls: new(int64(len(calls))),
	}
}

// answerOf is the last thing that the assistant said in a turn, after its last tool. It
// is empty when the history has no such thing: the agent may have chosen to say nothing.
func answerOf(rows []loose.Object, turnID string) string {
	var (
		answer string
		// follows means that a row comes after the message that the turn is for, and
		// before the next one. Not every row names its turn.
		follows bool
	)

	for _, row := range rows {
		isOfTurn := follows || loose.Value(row.Object("__openclaw").Text("runId")) == turnID

		switch wire.Role(loose.Value(row.Text("role"))) {
		case wire.User:
			if origin, _ := originOf(row); origin == wire.Member {
				follows = loose.Value(row.Text("idempotencyKey")) == turnID+":user"
			}
		case wire.Assistant:
			if text := loose.TextOf(row["content"]); isOfTurn && text != "" {
				answer = text
			}
		case "toolResult", wire.Tool:
			if isOfTurn {
				answer = ""
			}
		}
	}

	return answer
}

// callsIn are the rows that a call of the model left.
func callsIn(rows []loose.Object) []loose.Object {
	var calls []loose.Object

	for _, row := range rows {
		if loose.Value(row.Text("role")) == "assistant" && row.Object("usage") != nil {
			calls = append(calls, row)
		}
	}

	return calls
}
