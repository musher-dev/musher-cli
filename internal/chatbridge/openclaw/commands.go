package openclaw

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/musher-dev/musher-cli/internal/backoff"
	"github.com/musher-dev/musher-cli/internal/chatbridge/loose"
	"github.com/musher-dev/musher-cli/internal/chatbridge/wire"
)

const (
	// startingFor is how long a command waits for an OpenClaw that is still starting. The
	// relay gives a command up after 30 seconds, and one that ran after that would
	// surprise the member who was told that it had failed.
	startingFor = 20 * time.Second

	// page is how many threads or messages are read.
	page = 200
)

// request makes a request of a command.
//
// OpenClaw lets the bridge in a little before it serves chats, and until then it refuses
// a method without running it. That is waited for here, so that a member who writes just
// after a restart gets a late answer and no error.
func (o *OpenClaw) request(ctx context.Context, method string, params map[string]any, then func(answer any)) (any, error) {
	until := time.Now().Add(startingFor)

	for {
		opened := o.current()
		if opened == nil {
			return nil, errGone
		}

		answer, err := opened.ask(ctx, method, params, then)

		var refusal *refused
		if !errors.As(err, &refusal) || !refusal.isStarting {
			return answer, err
		}

		if !time.Now().Before(until) {
			return nil, wire.Refuse(wire.HarnessUnavailable, refusal.Error())
		}

		if err := backoff.Sleep(ctx, backoff.BridgeStarting.Delay(1, 0)); err != nil {
			return nil, err //nolint:wrapcheck // the command is over
		}
	}
}

// CreateThread opens a session.
func (o *OpenClaw) CreateThread(ctx context.Context) (threadID string, err error) {
	answer, err := o.request(ctx, "sessions.create", map[string]any{"category": category}, nil)
	if err != nil {
		return "", err
	}

	id := firstText(loose.Of(answer), "key", "sessionKey")
	if id == nil {
		return "", wire.Refuse(wire.HarnessError, "sessions.create returned no key")
	}

	o.threads.add(*id)

	return *id, nil
}

// ListThreads has the sessions of the chat, in the order of OpenClaw.
func (o *OpenClaw) ListThreads(ctx context.Context) ([]wire.ThreadSummary, error) {
	answer, err := o.request(ctx, "sessions.list", map[string]any{"limit": page}, nil)
	if err != nil {
		return nil, err
	}

	var (
		found []wire.ThreadSummary
		ids   []string
	)

	for _, row := range loose.Of(answer).Rows("sessions", "rows") {
		thread := threadOf(row)
		if thread.ID != "" && (loose.Value(row.Text("category")) == category || o.threads.has(thread.ID)) {
			found = append(found, thread)
			ids = append(ids, thread.ID)
		}
	}

	o.threads.add(ids...)

	return found, nil
}

// own refuses a session that is none of the chat's.
func (o *OpenClaw) own(threadID string) error {
	if !o.threads.has(threadID) {
		return wire.Refuse(wire.NotFound, "no such thread")
	}

	return nil
}

// Messages is the history of a thread.
func (o *OpenClaw) Messages(ctx context.Context, threadID string) ([]wire.ThreadMessage, error) {
	if err := o.own(threadID); err != nil {
		return nil, err
	}

	answer, err := o.request(ctx, "chat.history", map[string]any{"sessionKey": threadID, "limit": page}, nil)
	if err != nil {
		return nil, err
	}

	return messagesOf(loose.Of(answer).Rows("messages")), nil
}

// Send starts a run. OpenClaw starts only one for a commandID.
func (o *OpenClaw) Send(ctx context.Context, threadID, text, commandID string) (turnID string, err error) {
	if ownErr := o.own(threadID); ownErr != nil {
		return "", ownErr
	}

	// The turn starts before anything that OpenClaw says of it is read.
	started := func(answer any) {
		turnID = commandID
		if id := loose.Of(answer).Text("runId"); id != nil {
			turnID = *id
		}

		turn := wire.Turn{ThreadID: threadID, TurnID: turnID}
		o.turns.begin(turn)
		o.emit(&wire.TurnStarted{Turn: turn, CommandID: commandID})
	}

	_, err = o.request(ctx, "chat.send", map[string]any{"sessionKey": threadID, "message": text, "idempotencyKey": commandID}, started)
	if err != nil {
		return "", err
	}

	return turnID, nil
}

// Abort stops a run.
func (o *OpenClaw) Abort(ctx context.Context, threadID, turnID string) error {
	if err := o.own(threadID); err != nil {
		return err
	}

	_, err := o.request(ctx, "chat.abort", map[string]any{"sessionKey": threadID, "runId": turnID}, nil)

	return err
}

// ResolveApproval answers OpenClaw, when it waits for a person in a thread of the chat.
func (o *OpenClaw) ResolveApproval(ctx context.Context, approvalID string, choice wire.Choice) error {
	o.mu.Lock()
	asked, ok := o.approvals[approvalID]
	o.mu.Unlock()

	if !ok {
		found, err := o.lookUp(ctx, approvalID)
		if err != nil {
			return err
		}

		asked = *found
	}

	_, err := o.request(ctx, "approval.resolve", map[string]any{"id": approvalID, "kind": asked.kind, "decision": decisions[choice]}, nil)

	return err
}

// lookUp finds an approval that was asked for before this bridge started.
func (o *OpenClaw) lookUp(ctx context.Context, approvalID string) (*approval, error) {
	for _, kind := range []string{ofCommand, ofPlugin} {
		answer, err := o.request(ctx, kind+".approval.list", map[string]any{}, nil)
		if err != nil {
			return nil, err
		}

		rows := loose.RowsOf(answer)
		if rows == nil {
			rows = loose.Of(answer).Rows("approvals")
		}

		index := slices.IndexFunc(rows, func(row loose.Object) bool { return loose.Value(row.Text("id")) == approvalID })
		if index < 0 {
			continue
		}

		if asked := approvalOf(kind, rows[index]); o.hold(&asked) {
			return &asked, nil
		}

		break
	}

	return nil, wire.Refuse(wire.NotFound, "no such approval")
}
