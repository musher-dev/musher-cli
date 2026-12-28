package wire

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// CommandType says what a command asks for.
type CommandType string

// The commands that the relay sends.
const (
	ThreadCreate    CommandType = "thread.create"
	ThreadList      CommandType = "thread.list"
	ThreadMessages  CommandType = "thread.messages"
	MessageSend     CommandType = "message.send"
	TurnAbort       CommandType = "turn.abort"
	ApprovalResolve CommandType = "approval.resolve"

	superseded CommandType = "stream.superseded"
)

// Command is one command of the relay. A member that is missing or no text is empty.
type Command struct {
	ID         string
	Type       CommandType
	ThreadID   string
	TurnID     string
	Text       string
	ApprovalID string
	Choice     Choice
}

const (
	// usualAway is how long to stay off when the relay does not say.
	usualAway   = 300 * time.Second
	longestAway = time.Hour
)

// Frame is what one frame of the command stream says.
type Frame struct {
	// Command is nil when the frame has none that can be answered.
	Command *Command
	// Away is how long to stay off, because a newer stream replaced this one.
	Away time.Duration
}

// ParseFrame reads the data of a frame. It reports false for what is no command.
func ParseFrame(data string) (Frame, bool) {
	var members map[string]any
	if err := json.Unmarshal([]byte(data), &members); err != nil {
		return Frame{}, false
	}

	text := func(name string) string {
		value, _ := members[name].(string) //nolint:errcheck // what is no text is empty

		return value
	}

	command := &Command{
		ID: text("commandId"), Type: CommandType(text("type")), ThreadID: text("threadId"), TurnID: text("turnId"),
		Text: text("text"), ApprovalID: text("approvalId"), Choice: Choice(text("choice")),
	}

	if command.Type == superseded {
		return Frame{Away: away(members["retryAfterSec"])}, true
	}

	// The relay takes no answer to a command without a UUID.
	if uuid.Validate(command.ID) != nil || command.Type == "" {
		return Frame{}, false
	}

	return Frame{Command: command}, true
}

func away(asked any) time.Duration {
	seconds, ok := asked.(float64)
	if !ok || seconds < 1 {
		return usualAway
	}

	return time.Duration(min(seconds, longestAway.Seconds()) * float64(time.Second))
}
