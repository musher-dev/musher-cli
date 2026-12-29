package openclaw

import (
	"context"

	"github.com/musher-dev/musher-cli/internal/chatbridge/loose"
	"github.com/musher-dev/musher-cli/internal/chatbridge/wire"
)

// endOfHistory has the rows of the turn that just ended.
const endOfHistory = 40

// heard is given each event of OpenClaw, in order, and may not wait: the answers to
// requests come on the same connection.
func (o *OpenClaw) heard(ctx context.Context, event string, payload loose.Object) {
	switch event {
	case "chat":
		o.heardChat(ctx, payload)
	case "agent":
		if loose.Value(payload.Text("stream")) == "tool" {
			o.heardTool(payload)
		}
	case "exec.approval.requested":
		o.heardRequest(ofCommand, payload)
	case "plugin.approval.requested":
		o.heardRequest(ofPlugin, payload)
	case "exec.approval.resolved", "plugin.approval.resolved":
		o.heardSettled(payload)
	}
}

func turnOf(payload loose.Object) wire.Turn {
	return wire.Turn{ThreadID: loose.Value(payload.Text("sessionKey")), TurnID: loose.Value(payload.Text("runId"))}
}

func (o *OpenClaw) heardChat(ctx context.Context, payload loose.Object) {
	turn := turnOf(payload)
	if turn.TurnID == "" || !o.isFollowed(turn) {
		return
	}

	meant, isOver := chatOf(payload, turn)
	if meant == nil {
		return
	}

	if !isOver {
		o.turns.begin(turn)
		o.emit(meant)

		return
	}

	o.turns.end(turn, false)

	if done, ok := meant.(*wire.TurnCompleted); ok {
		o.completing.Go(func() { o.complete(ctx, done) })
	} else {
		o.emit(meant)
	}
}

// isFollowed reports whether what happens in a turn is for the members who chat.
func (o *OpenClaw) isFollowed(turn wire.Turn) bool {
	return o.threads.has(turn.ThreadID) && !o.turns.isGivenUp(turn.TurnID)
}

// complete sends the end of a turn, with what the turn used if its history says so.
//
// OpenClaw leaves the answer out of an end when it has saved it already, as it can do in
// the first turn after a start. Then the history has it, and when that cannot be read
// the relay hears that the text is not known, and not that it is empty.
func (o *OpenClaw) complete(ctx context.Context, done *wire.TurnCompleted) {
	answer, err := o.request(ctx, "chat.history", map[string]any{"sessionKey": done.ThreadID, "limit": endOfHistory}, nil)
	if err == nil {
		done.Usage = usageOf(loose.Of(answer).Rows("messages"), done.TurnID)
	}

	if loose.Value(done.Text) == "" {
		done.Text = nil

		if err == nil {
			done.Text = new(answerOf(loose.Of(answer).Rows("messages"), done.TurnID))
		}
	}

	o.emit(done)
}

func (o *OpenClaw) heardTool(payload loose.Object) {
	turn := turnOf(payload)
	if !o.isFollowed(turn) {
		return
	}

	used := toolOf(payload, turn.ThreadID)
	if used == nil {
		return
	}

	if turn.TurnID != "" {
		o.turns.begin(turn)
	}

	o.emit(used)
}

func (o *OpenClaw) heardRequest(kind string, payload loose.Object) {
	if asked := approvalOf(kind, payload); o.hold(&asked) {
		o.emit(requestedOf(&asked, payload))
	}
}

// hold remembers an approval that was asked for in a thread of the chat. One that
// OpenClaw's own pages show is not for a member to answer.
func (o *OpenClaw) hold(asked *approval) bool {
	if asked.id == "" || !o.threads.has(asked.ThreadID) {
		return false
	}

	o.mu.Lock()
	defer o.mu.Unlock()

	o.approvals[asked.id] = *asked

	return true
}

func (o *OpenClaw) heardSettled(payload loose.Object) {
	id := loose.Value(firstText(payload, "id", "approvalId"))

	o.mu.Lock()
	asked, ok := o.approvals[id]
	delete(o.approvals, id)
	o.mu.Unlock()

	if ok {
		o.emit(&wire.ApprovalSettled{Doing: asked.Doing, ApprovalID: id, Choice: choiceOf(payload["decision"])})
	}
}
