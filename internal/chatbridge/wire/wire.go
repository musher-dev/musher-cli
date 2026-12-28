// Package wire is the contract between the chat bridge and Musher's relay: the
// commands that come down and the events that go up. The pinned schemas in
// contracts/vendor/platform-api are its source, and the tests hold every event to them.
//
// The texts are a member's messages and an agent's replies. Nothing here is logged.
package wire

import (
	"bytes"
	"encoding/json"
	"time"

	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
)

// What the relay takes in one request.
const (
	MaxBatchBytes  = 256 << 10
	MaxBatchEvents = 100
)

// Choice is an answer to a request for approval.
type Choice string

// The answers that a member can give.
const (
	Once   Choice = "once"
	Always Choice = "always"
	Deny   Choice = "deny"
)

// Code says why a command or a turn failed.
type Code string

// The codes that the relay knows.
const (
	HarnessUnavailable Code = "harness-unavailable"
	HarnessError       Code = "harness-error"
	NotFound           Code = "not-found"
	InvalidCommand     Code = "invalid-command"
	Unsupported        Code = "unsupported"
	CommandReused      Code = "command-reused"
)

// Problem is why a command or a turn failed.
type Problem struct {
	Code   Code   `json:"code"`
	Detail string `json:"detail"`
}

// CommandError is a failure with a code of its own. Any other error of a command is a
// HarnessError.
type CommandError struct{ Problem }

// Error implements error.
func (e *CommandError) Error() string { return e.Detail }

// Refuse makes a CommandError.
func Refuse(code Code, detail string) error {
	return &CommandError{Problem{Code: code, Detail: detail}}
}

// Event is one event for the relay.
type Event interface {
	// kind is the event's type in the contract.
	kind() string
	// conform is the event with what a harness said made to fit the contract, or false
	// when it cannot be sent.
	conform() (Event, bool)
}

// The states of a harness.
const (
	Connected   = "connected"
	Unavailable = "harness-unavailable"
)

// BridgeStatus says whether the harness answers.
type BridgeStatus struct {
	State string `json:"state"`
}

// CommandResult is the one answer to a command.
type CommandResult struct {
	CommandID string   `json:"commandId"`
	OK        bool     `json:"ok"`
	Result    *Outcome `json:"result,omitempty"`
	Error     *Problem `json:"error,omitempty"`
}

// Failed is the answer to a command that failed.
func Failed(commandID string, code Code, detail string) *CommandResult {
	return &CommandResult{CommandID: commandID, Error: &Problem{Code: code, Detail: detail}}
}

// Outcome is what a command answers with: the member that applies to its type.
type Outcome struct {
	Thread   *ThreadRef      `json:"thread,omitempty"`
	Threads  []ThreadSummary `json:"threads,omitzero"`
	Messages []ThreadMessage `json:"messages,omitzero"`
	TurnID   string          `json:"turnId,omitempty"`
}

// ThreadRef names a thread.
type ThreadRef struct {
	ID string `json:"id"`
}

// ThreadSummary is a thread in a list, with the harness's own times.
type ThreadSummary struct {
	ID        string  `json:"id"`
	Title     *string `json:"title"`
	CreatedAt *string `json:"createdAt"`
	UpdatedAt *string `json:"updatedAt"`
}

// Role is who a row of a history is from.
type Role string

// The roles that the relay knows.
const (
	User      Role = "user"
	Assistant Role = "assistant"
	Tool      Role = "tool"
)

// Member is the origin of what a member wrote. What the harness wrote itself has
// another.
const Member = "member"

// ThreadMessage is one row of a history. ToolName is for a tool's row, and Origin and
// Note are for a user's.
type ThreadMessage struct {
	ID        *string
	CreatedAt *string
	Role      Role
	Text      string
	ToolName  *string
	Origin    string
	Note      *string
}

// MarshalJSON implements json.Marshaler: each role has members of its own.
func (m ThreadMessage) MarshalJSON() ([]byte, error) { //nolint:gocritic // a slice of values is encoded through a value
	members := map[string]any{"id": m.ID, "createdAt": m.CreatedAt, "role": m.Role, "text": m.Text}

	switch m.Role {
	case User:
		members["origin"], members["note"] = m.Origin, m.Note
	case Tool:
		members["toolName"] = m.ToolName
	default:
	}

	return encode(members)
}

// Turn names a turn, in the events that only a turn has.
type Turn struct {
	ThreadID string `json:"threadId"`
	TurnID   string `json:"turnId"`
}

// Doing names the turn that a tool or an approval belongs to. OpenClaw does not always
// say which it is.
type Doing struct {
	ThreadID string  `json:"threadId"`
	TurnID   *string `json:"turnId"`
}

// TurnStarted is the turn that a message started.
type TurnStarted struct {
	Turn

	CommandID string `json:"commandId"`
}

// MessageDelta is text to add to the reply so far.
type MessageDelta struct {
	Turn

	Text string `json:"text"`
}

// MessageSnapshot is text that replaces the reply so far.
type MessageSnapshot struct {
	Turn

	Text string `json:"text"`
}

// ToolStarted is a tool that the agent began to use.
type ToolStarted struct {
	Doing

	ToolCallID *string `json:"toolCallId"`
	Name       *string `json:"name"`
	Summary    *string `json:"summary"`
}

// How a tool ended.
const (
	ToolOK    = "ok"
	ToolError = "error"
)

// ToolCompleted is a tool that ended.
type ToolCompleted struct {
	Doing

	ToolCallID *string `json:"toolCallId"`
	Name       *string `json:"name"`
	Status     string  `json:"status"`
}

// ApprovalOfCommand is the kind of approval that a command to run needs.
const ApprovalOfCommand = "command"

// ApprovalRequested is a harness that waits for a person.
type ApprovalRequested struct {
	Doing

	ApprovalID string   `json:"approvalId"`
	Kind       string   `json:"kind"`
	Summary    string   `json:"summary"`
	Choices    []Choice `json:"choices"`
	ExpiresAt  *string  `json:"expiresAt"`
}

// ApprovalSettled is an approval that anyone answered, or that ran out.
type ApprovalSettled struct {
	Doing

	ApprovalID string  `json:"approvalId"`
	Choice     *Choice `json:"choice"`
}

// TurnCompleted is the end of a turn. Its text replaces what was streamed.
type TurnCompleted struct {
	Turn

	Text  *string `json:"text"`
	Usage *Usage  `json:"usage"`
}

// Usage is what a turn's own model calls used, as the harness says.
type Usage struct {
	InputTokens      *int64 `json:"inputTokens"`
	OutputTokens     *int64 `json:"outputTokens"`
	CacheReadTokens  *int64 `json:"cacheReadTokens"`
	CacheWriteTokens *int64 `json:"cacheWriteTokens"`
	ModelCalls       *int64 `json:"modelCalls"`
}

// TurnFailed is a turn that failed.
type TurnFailed struct {
	Turn

	Problem Problem `json:"problem"`
}

// TurnAborted is a turn that was stopped.
type TurnAborted struct{ Turn }

func (*BridgeStatus) kind() string      { return "bridge.status" }
func (*CommandResult) kind() string     { return "command.result" }
func (*TurnStarted) kind() string       { return "turn.started" }
func (*MessageDelta) kind() string      { return "message.delta" }
func (*MessageSnapshot) kind() string   { return "message.snapshot" }
func (*ToolStarted) kind() string       { return "tool.started" }
func (*ToolCompleted) kind() string     { return "tool.completed" }
func (*ApprovalRequested) kind() string { return "approval.requested" }
func (*ApprovalSettled) kind() string   { return "approval.settled" }
func (*TurnCompleted) kind() string     { return "turn.completed" }
func (*TurnFailed) kind() string        { return "turn.failed" }
func (*TurnAborted) kind() string       { return "turn.aborted" }

// IsStreamed reports whether an event is text of a reply that its turn's end repeats.
func IsStreamed(event Event) bool {
	switch event.(type) {
	case *MessageDelta, *MessageSnapshot:
		return true
	default:
		return false
	}
}

// IsNeeded reports whether a member would wait for good without the event.
func IsNeeded(event Event) bool {
	switch event.(type) {
	case *CommandResult, *TurnCompleted, *TurnFailed, *TurnAborted:
		return true
	default:
		return false
	}
}

// Envelope is an event as it is sent.
type Envelope struct {
	// Seq counts from 1 in one run of the bridge.
	Seq   int64
	At    time.Time
	Event Event
}

// Kind is the event's type in the contract.
func (e *Envelope) Kind() string { return e.Event.kind() }

// Encode is the envelope as JSON.
func (e *Envelope) Encode() ([]byte, error) {
	head, err := encode(struct {
		Type string `json:"type"`
		Seq  int64  `json:"seq"`
		At   string `json:"at"`
	}{e.Kind(), e.Seq, Timestamp(e.At)})
	if err != nil {
		return nil, err
	}

	body, err := encode(e.Event)
	if err != nil {
		return nil, err
	}

	// Every event has a member, so the two objects join with a comma.
	return append(append(head[:len(head)-1], ','), body[1:]...), nil
}

// Timestamp is a time as the contract has it.
func Timestamp(at time.Time) string { return at.UTC().Format("2006-01-02T15:04:05.000Z") }

// encode leaves <, > and & alone. A page never shows this text, and each would count for
// six bytes of the little that a batch holds.
func encode(value any) ([]byte, error) {
	var text bytes.Buffer

	encoder := json.NewEncoder(&text)
	encoder.SetEscapeHTML(false)

	if err := encoder.Encode(value); err != nil {
		return nil, repoerrors.Errorf("encode for the relay: %w", err)
	}

	return bytes.TrimSuffix(text.Bytes(), []byte("\n")), nil
}
