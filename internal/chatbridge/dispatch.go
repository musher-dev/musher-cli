package chatbridge

import (
	"context"
	"errors"
	"strings"

	"github.com/musher-dev/musher-cli/internal/chatbridge/wire"
)

// maxDetail is the longest error of a harness that is passed on, in characters.
const maxDetail = 300

// Driver talks to one kind of harness.
//
// A failure that has a code of its own is a wire.CommandError. A driver that cannot
// reach its harness answers with wire.HarnessUnavailable, and only when nothing ran.
type Driver interface {
	// Run keeps in touch with the harness, and follows its turns to their end. It
	// sends what happens in them, and each change of Ready. It returns after ctx has
	// ended, when every turn that it followed has an end.
	Run(ctx context.Context)
	// Ready reports whether the harness takes commands now.
	Ready() bool

	CreateThread(ctx context.Context) (threadID string, err error)
	// ListThreads has the thread with the latest activity first.
	ListThreads(ctx context.Context) ([]wire.ThreadSummary, error)
	// Messages has the oldest first.
	Messages(ctx context.Context, threadID string) ([]wire.ThreadMessage, error)
	// Send starts a turn and does not wait for its end. The harness starts only one for
	// a commandID.
	Send(ctx context.Context, threadID, text, commandID string) (turnID string, err error)
	Abort(ctx context.Context, threadID, turnID string) error
	ResolveApproval(ctx context.Context, approvalID string, choice wire.Choice) error
}

// dispatch runs one command. Each has exactly one result.
func dispatch(ctx context.Context, driver Driver, command *wire.Command) *wire.CommandResult {
	outcome, err := run(ctx, driver, command)
	if err == nil {
		return &wire.CommandResult{CommandID: command.ID, OK: true, Result: outcome}
	}

	if ctx.Err() != nil {
		return wire.Failed(command.ID, wire.HarnessError, "the chat bridge stopped before the harness answered")
	}

	var known *wire.CommandError
	if errors.As(err, &known) {
		return wire.Failed(command.ID, known.Code, wire.Clip(known.Detail, maxDetail))
	}

	return wire.Failed(command.ID, wire.HarnessError, wire.Clip(err.Error(), maxDetail))
}

// run takes an error of the driver as it is, because its text goes to a member.
//
//nolint:wrapcheck // see above
func run(ctx context.Context, driver Driver, command *wire.Command) (*wire.Outcome, error) {
	if !driver.Ready() {
		return nil, wire.Refuse(wire.HarnessUnavailable, "the harness is not ready")
	}

	if err := check(command); err != nil {
		return nil, err
	}

	switch command.Type {
	case wire.ThreadCreate:
		id, err := driver.CreateThread(ctx)

		return &wire.Outcome{Thread: &wire.ThreadRef{ID: id}}, err
	case wire.ThreadList:
		threads, err := driver.ListThreads(ctx)

		return &wire.Outcome{Threads: append([]wire.ThreadSummary{}, threads...)}, err
	case wire.ThreadMessages:
		messages, err := driver.Messages(ctx, command.ThreadID)

		return &wire.Outcome{Messages: append([]wire.ThreadMessage{}, messages...)}, err
	case wire.MessageSend:
		id, err := driver.Send(ctx, command.ThreadID, command.Text, command.ID)

		return &wire.Outcome{TurnID: id}, err
	case wire.TurnAbort:
		return &wire.Outcome{}, driver.Abort(ctx, command.ThreadID, command.TurnID)
	case wire.ApprovalResolve:
		return &wire.Outcome{}, driver.ResolveApproval(ctx, command.ApprovalID, command.Choice)
	default:
		return nil, wire.Refuse(wire.Unsupported, "unknown command type "+wire.Clip(string(command.Type), 64))
	}
}

// check looks for what the type of a command needs.
func check(command *wire.Command) error {
	needs := map[string]string{}

	switch command.Type {
	case wire.ThreadMessages:
		needs["threadId"] = command.ThreadID
	case wire.MessageSend:
		if strings.TrimSpace(command.Text) == "" {
			return wire.Refuse(wire.InvalidCommand, "text is required")
		}

		needs["threadId"] = command.ThreadID
	case wire.TurnAbort:
		needs["threadId"], needs["turnId"] = command.ThreadID, command.TurnID
	case wire.ApprovalResolve:
		switch command.Choice {
		case wire.Once, wire.Always, wire.Deny:
		default:
			return wire.Refuse(wire.InvalidCommand, "choice must be once, always or deny")
		}

		needs["approvalId"] = command.ApprovalID
	default:
	}

	for _, name := range []string{"threadId", "turnId", "approvalId"} {
		if id, needed := needs[name]; needed && !wire.IsID(id) {
			return wire.Refuse(wire.InvalidCommand, name+" is required")
		}
	}

	return nil
}
