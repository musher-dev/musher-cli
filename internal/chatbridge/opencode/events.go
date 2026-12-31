package opencode

import (
	"context"
	"net/http"
	"net/url"
	"time"

	"github.com/musher-dev/musher-cli/internal/chatbridge/loose"
	"github.com/musher-dev/musher-cli/internal/chatbridge/wire"
)

// deepest is how many agents may have started one another.
const deepest = 8

// The events of OpenCode that are named more than once here.
const (
	formCreated          = "form.created"
	toolFailed           = "session.tool.failed"
	executionStarted     = "session.execution.started"
	executionSucceeded   = "session.execution.succeeded"
	executionFailed      = "session.execution.failed"
	executionInterrupted = "session.execution.interrupted"
)

// ofPerson is OpenCode's word for what a person wrote or did.
const ofPerson = "user"

// heard is given each event of OpenCode, in order.
func (o *OpenCode) heard(ctx context.Context, event loose.Object) {
	kind, data := loose.Value(event.Text("type")), event.Object("data")

	switch kind {
	case "permission.asked", "permission.replied", formCreated, executionStarted:
	case "session.inbox.enqueued", "session.inbox.delivered", "session.inbox.cancelled",
		"session.text.started", "session.text.delta", "session.text.ended",
		"session.tool.input.started", "session.tool.called", "session.tool.success", toolFailed,
		"session.step.ended", "session.step.failed",
		executionSucceeded, executionFailed, executionInterrupted:
	default:
		return
	}

	if kind == formCreated {
		data = data.Object("form")
	}

	sessionID := loose.Value(data.Text("sessionID"))

	threadID := o.threadOf(ctx, sessionID)
	if threadID == "" {
		return
	}

	switch kind {
	case "permission.asked":
		o.heardRequest(data, threadID)
	case "permission.replied":
		o.heardReply(data)
	case formCreated:
		o.refuseForm(ctx, sessionID, loose.Value(data.Text("id")))
	default:
		if sessionID == threadID {
			o.heardTurn(ctx, kind, data, threadID, loose.Value(event.Whole("created")))
		} else {
			o.heardHelper(kind, sessionID, threadID)
		}
	}
}

// heardHelper notes whether an agent works that the thread's own one started. What it does
// is that one's to tell.
func (o *OpenCode) heardHelper(kind, sessionID, threadID string) {
	o.mu.Lock()
	defer o.mu.Unlock()

	chat := o.thread(threadID)
	if chat.current != nil {
		chat.current.heard = time.Now()
	}

	switch kind {
	case executionStarted:
		if chat.helpers == nil {
			chat.helpers = map[string]bool{}
		}

		chat.helpers[sessionID] = true
	case executionSucceeded, executionFailed, executionInterrupted:
		delete(chat.helpers, sessionID)
	}
}

// threadOf is the thread that a session belongs to, or empty.
func (o *OpenCode) threadOf(ctx context.Context, sessionID string) string {
	var asked []string

	found := ""

	for id := sessionID; id != "" && len(asked) < deepest; {
		o.mu.Lock()
		threadID, ok := o.known[id]
		o.mu.Unlock()

		if ok {
			found = threadID

			break
		}

		answer, err := o.api.get(ctx, sessionPath(id))
		if err != nil {
			return "" // it is asked again
		}

		asked = append(asked, id)

		// The session of an agent that another one started has the mark too, so its parent
		// is asked for first.
		row := answer.Object("data")

		parent := row.Text("parentID")
		if parent == nil && isMarked(row) {
			found = id
		}

		id = loose.Value(parent)
	}

	o.mu.Lock()
	defer o.mu.Unlock()

	for _, id := range asked {
		o.known[id] = found
	}

	return found
}

// heardTurn is given what happens in a thread itself.
func (o *OpenCode) heardTurn(ctx context.Context, kind string, data loose.Object, threadID string, created int64) {
	o.mu.Lock()

	chat := o.thread(threadID)
	if chat.current != nil {
		chat.current.heard = time.Now()
	}

	var after func()

	switch kind {
	case "session.inbox.enqueued":
		if sent := chat.find(loose.Value(data.Text("inboxID"))); sent != nil {
			o.tell(sent)
		}
	case "session.inbox.delivered":
		after = o.heardDelivered(ctx, chat, wire.Turn{ThreadID: threadID, TurnID: loose.Value(data.Text("inboxID"))}, created)
	case "session.inbox.cancelled":
		if gone := chat.find(loose.Value(data.Text("inboxID"))); gone != nil {
			o.end(chat, gone, &wire.TurnAborted{Turn: gone.Turn})
		}
	case executionSucceeded, executionFailed, executionInterrupted:
		after = o.heardEnd(ctx, chat, kind, data, threadID, created)
	default:
		if chat.current != nil {
			o.heardWork(chat.current, kind, data)
		}
	}

	o.mu.Unlock()

	if after != nil {
		after()
	}
}

// heardDelivered is OpenCode taking a message to work on. One that the bridge sent begins a
// turn, and ends the one before it, because OpenCode has one end for all that it does
// without a pause. Any other message begins a turn only when there is none: a result of an
// agent that works in the background can come in the middle of one.
//
// It is called with mu held, and what it answers without.
func (o *OpenCode) heardDelivered(ctx context.Context, chat *thread, taken wire.Turn, created int64) (after func()) {
	next := chat.find(taken.TurnID)

	switch {
	case next == nil && chat.current != nil, next != nil && next == chat.current:
		return nil
	case next == nil:
		next = &turn{Turn: taken}
	case chat.current != nil:
		o.end(chat, chat.current, chat.current.reply.completed(chat.current.Turn))
	}

	o.tell(next)
	chat.begin(next, created)
	next.heard = time.Now()

	if next.isStopping {
		return func() { o.interrupt(ctx, taken.ThreadID) }
	}

	return nil
}

// heardWork is given what happens in a turn. The caller holds mu.
func (o *OpenCode) heardWork(run *turn, kind string, data loose.Object) {
	doing := wire.Doing{ThreadID: run.ThreadID, TurnID: &run.TurnID}
	call := data.Text("id")

	switch kind {
	case "session.text.started":
		run.reply.isApart = run.reply.hasStreamed
	case "session.text.delta":
		text := data.Text("delta")
		if text == nil {
			return
		}

		if run.reply.isApart {
			text = new("\n\n" + *text)
		}

		run.reply.hasStreamed, run.reply.isApart = true, false

		o.emit(&wire.MessageDelta{Turn: run.Turn, Text: *text})
	case "session.text.ended":
		run.reply.says(loose.Value(data.Text("text")))
	case "session.tool.input.started":
		// Only this event has the name.
		if run.tools == nil {
			run.tools = map[string]string{}
		}

		run.tools[loose.Value(call)] = loose.Value(data.Text("name"))
	case "session.tool.called":
		run.reply.isOld = true

		o.emit(&wire.ToolStarted{Doing: doing, ToolCallID: call, Name: run.tool(call), Summary: summaryOf(data.Object("input"))})
	case "session.tool.success", toolFailed:
		status := wire.ToolOK
		if kind == toolFailed {
			status = wire.ToolError
		}

		o.emit(&wire.ToolCompleted{Doing: doing, ToolCallID: call, Name: run.tool(call), Status: status})
		delete(run.tools, loose.Value(call))
	case "session.step.ended", "session.step.failed":
		run.reply.used(data.Object("tokens"))
	}
}

func (t *turn) tool(call *string) *string {
	name := t.tools[loose.Value(call)]
	if name == "" {
		return nil
	}

	return &name
}

// heardEnd is OpenCode pausing in a thread, which ends the turn that it worked on. While
// agents work that it started, the turn goes on: what they find comes in the thread by
// itself, and a member sees only the turns of members.
//
// It is called with mu held, and what it answers without.
func (o *OpenCode) heardEnd(ctx context.Context, chat *thread, kind string, data loose.Object, threadID string, created int64) (after func()) {
	over := chat.current

	// An event from before the bridge caught up can end a turn that ended already.
	if over == nil || created < over.began {
		return nil
	}

	if over.hasGap {
		return func() { o.settle(ctx, threadID) }
	}

	if kind == executionFailed {
		o.end(chat, over, failed(over.Turn, detailOf(data.Object("error"), "the turn failed")))

		return nil
	}

	if kind == executionSucceeded {
		// A message that waits is next, and then the turn ends.
		if len(chat.helpers) > 0 {
			over.reply.isOld = true

			return nil
		}

		o.end(chat, over, over.reply.completed(over.Turn))

		return nil
	}

	o.end(chat, over, interruptedOf(over.Turn, loose.Value(data.Text("reason"))))

	return func() { o.wake(ctx, threadID) }
}

// interruptedOf is the end of a turn that OpenCode broke off, for a person or by itself.
func interruptedOf(over wire.Turn, reason string) wire.Event {
	if reason == ofPerson {
		return &wire.TurnAborted{Turn: over}
	}

	return failed(over, "OpenCode broke the turn off ("+reason+")")
}

// wake has OpenCode go on with the messages that wait. It leaves them after a turn was
// stopped, until another one comes.
func (o *OpenCode) wake(ctx context.Context, threadID string) {
	o.mu.Lock()

	next := ""
	if chat := o.thread(threadID); chat.current == nil && len(chat.waiting) > 0 {
		next = chat.waiting[0].TurnID
	}

	o.mu.Unlock()

	if next == "" {
		return
	}

	_, err := o.api.call(ctx, http.MethodPatch, inboxPath(threadID, next), map[string]any{"delivery": "steer"})
	if err != nil {
		// Then it is found to be quiet, and gets an end.
		o.say("Cannot have OpenCode go on with a message that waits: " + wire.Clip(err.Error(), 120))
	}
}

func (o *OpenCode) heardRequest(asked loose.Object, threadID string) {
	o.mu.Lock()
	defer o.mu.Unlock()

	if held, ok := o.hold(asked, threadID); ok {
		o.emit(requestedOf(asked, held.Doing))
	}
}

// hold remembers a request, unless it is held already. The caller holds mu.
func (o *OpenCode) hold(asked loose.Object, threadID string) (approval, bool) {
	id := loose.Value(asked.Text("id"))
	if _, isHeld := o.approvals[id]; id == "" || isHeld {
		return approval{}, false
	}

	held := approval{ThreadID: threadID, sessionID: loose.Value(asked.Text("sessionID"))}

	if current := o.thread(threadID).current; current != nil {
		held.TurnID = new(current.TurnID)
	}

	o.approvals[id] = held

	return held, true
}

func (o *OpenCode) heardReply(data loose.Object) {
	o.mu.Lock()
	defer o.mu.Unlock()

	o.settleApproval(loose.Value(data.Text("requestID")), choiceOf(data.Text("reply")))
}

// settleApproval says that a request has its answer, or that nobody can answer it any
// more. The caller holds mu.
func (o *OpenCode) settleApproval(id string, choice *wire.Choice) {
	if held, ok := o.approvals[id]; ok {
		delete(o.approvals, id)
		o.emit(&wire.ApprovalSettled{Doing: held.Doing, ApprovalID: id, Choice: choice})
	}
}

// refuseForm answers a question with several answers to choose from, which the chat has no
// way to show. The turn would wait for good. The bridge takes the tool for it away, but
// something that was added to OpenCode can ask too.
func (o *OpenCode) refuseForm(ctx context.Context, sessionID, id string) {
	why := url.Values{"message": {"This chat cannot show a form. Ask in a message instead."}}

	_, err := o.api.call(ctx, http.MethodDelete, sessionPath(sessionID)+"/form/"+url.PathEscape(id)+"?"+why.Encode(), nil)
	if err != nil && !isCode(err, wire.NotFound) {
		o.say("Cannot refuse a form that the chat cannot show: " + wire.Clip(err.Error(), 120))
	}
}
