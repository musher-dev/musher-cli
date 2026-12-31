package opencode

import (
	"slices"
	"strings"

	"github.com/musher-dev/musher-cli/internal/chatbridge/loose"
	"github.com/musher-dev/musher-cli/internal/chatbridge/wire"
)

const (
	maxDetail  = 300
	maxSummary = 2000
)

// replies are OpenCode's words for the answers to an approval.
var replies = map[wire.Choice]string{wire.Once: "once", wire.Always: "always", wire.Deny: "reject"}

func choiceOf(reply *string) *wire.Choice {
	for choice, word := range replies {
		if loose.Value(reply) == word {
			return &choice
		}
	}

	return nil
}

// requestedOf is a request for approval. The answer that lasts can allow more than what
// is asked for now, such as each command that begins alike, so the summary says what.
func requestedOf(asked loose.Object, doing wire.Doing) *wire.ApprovalRequested {
	wanted, lasting := textsOf(asked["resources"]), textsOf(asked["save"])

	summary := strings.Join(wanted, "\n")
	if summary == "" {
		summary = loose.Spelled(asked["message"], loose.Value(asked.Text("action")))
	}

	kind := "plugin"
	if loose.Value(asked.Text("action")) == "shell" {
		kind = wire.ApprovalOfCommand
	}

	choices := []wire.Choice{wire.Once, wire.Deny}

	if len(lasting) > 0 {
		choices = []wire.Choice{wire.Once, wire.Always, wire.Deny}

		if !slices.Equal(wanted, lasting) {
			more := "\n\n“Always” allows: " + wire.Clip(strings.Join(lasting, ", "), maxDetail)
			summary = wire.Clip(summary, maxSummary-len(more)) + more
		}
	}

	return &wire.ApprovalRequested{
		Doing: doing, ApprovalID: loose.Value(asked.Text("id")), Kind: kind, Summary: wire.Clip(summary, maxSummary), Choices: choices,
	}
}

func textsOf(list any) []string {
	items, _ := list.([]any) //nolint:errcheck // what is no list has no texts

	var texts []string

	for _, item := range items {
		if text, ok := item.(string); ok {
			texts = append(texts, text)
		}
	}

	return texts
}

// summaryOf is what a tool was asked to do, in the one of its inputs that says most.
func summaryOf(input loose.Object) *string {
	for _, name := range []string{"command", "path", "filePath", "pattern", "query", "url", "description"} {
		if text := input.Text(name); text != nil {
			return new(wire.Clip(*text, maxSummary))
		}
	}

	return nil
}

func detailOf(problem loose.Object, other string) string {
	return wire.Clip(loose.Spelled(problem["message"], other), maxDetail)
}

func threadOf(row loose.Object) wire.ThreadSummary {
	times := row.Object("time")

	return wire.ThreadSummary{
		ID: loose.Value(row.Text("id")), Title: row.Text("title"),
		CreatedAt: loose.MomentOf(times["created"]), UpdatedAt: loose.MomentOf(times["updated"]),
	}
}

// messagesOf leaves out what is no message, such as that another model was chosen. One
// row of an assistant can have a text and the tools that it used then.
func messagesOf(rows []loose.Object) []wire.ThreadMessage {
	var messages []wire.ThreadMessage

	for _, row := range rows {
		message := wire.ThreadMessage{ID: row.Text("id"), CreatedAt: loose.MomentOf(row.Object("time")["created"])}

		switch loose.Value(row.Text("type")) {
		case ofPerson:
			message.Role, message.Origin, message.Text = wire.User, wire.Member, loose.Value(row.Text("text"))
			messages = append(messages, message)
		case "synthetic":
			message.Role, message.Origin, message.Text = wire.User, "harness", loose.Value(row.Text("text"))
			message.Note = row.Object("metadata").Text("source")
			messages = append(messages, message)
		case "assistant":
			message.Role, message.Text = wire.Assistant, textIn(row)
			if message.Text != "" {
				messages = append(messages, message)
			}

			messages = append(messages, toolsIn(row)...)
		}
	}

	return messages
}

// textIn is what the assistant said in one call of the model.
func textIn(row loose.Object) string {
	var said []string

	for _, part := range row.Rows("content") {
		if text := part.Text("text"); text != nil && loose.Value(part.Text("type")) == "text" {
			said = append(said, *text)
		}
	}

	return strings.Join(said, "\n\n")
}

func toolsIn(row loose.Object) []wire.ThreadMessage {
	var used []wire.ThreadMessage

	for _, part := range row.Rows("content") {
		if loose.Value(part.Text("type")) != "tool" {
			continue
		}

		state := part.Object("state")

		text := loose.TextOf(state["content"])
		if text == "" {
			text = loose.Value(state.Object("error").Text("message"))
		}

		// The id of a call is the model's, and another call may have the same.
		id := loose.Value(row.Text("id")) + "/" + loose.Value(part.Text("id"))

		used = append(used, wire.ThreadMessage{
			ID: &id, CreatedAt: loose.MomentOf(part.Object("time")["created"]), Role: wire.Tool, Text: text, ToolName: part.Text("name"),
		})
	}

	return used
}
