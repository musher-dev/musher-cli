package opencode

import (
	"cmp"
	"context"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/musher-dev/musher-cli/internal/chatbridge/loose"
	"github.com/musher-dev/musher-cli/internal/chatbridge/wire"
)

// The mark on a session that the bridge made. OpenCode lists them beside those of its own
// pages, which are none of the chat's.
const (
	markName  = "musher"
	markValue = "chat"
)

func isMarked(row loose.Object) bool {
	return loose.Value(row.Object("metadata").Text(markName)) == markValue
}

// CreateThread opens a session, in the folder that OpenCode was started in.
func (o *OpenCode) CreateThread(ctx context.Context) (threadID string, err error) {
	answer, err := o.api.call(ctx, http.MethodPost, "/api/session", map[string]any{
		"metadata": map[string]any{markName: markValue},
		// The chat has no way to show a question with answers to choose from. Without the
		// tool the agent asks in its reply.
		"permissions": []map[string]any{{"action": "question", "resource": "*", "effect": "deny"}},
	})
	if err != nil {
		return "", err
	}

	id := answer.Object("data").Text("id")
	if id == nil {
		return "", wire.Refuse(wire.HarnessError, "OpenCode opened a session without an id")
	}

	o.mu.Lock()
	defer o.mu.Unlock()

	o.known[*id] = *id

	return *id, nil
}

// ListThreads has the sessions of the chat, the latest activity first.
func (o *OpenCode) ListThreads(ctx context.Context) ([]wire.ThreadSummary, error) {
	answer, err := o.api.get(ctx, "/api/session?parentID=null&archived=false&order=desc&limit=200")
	if err != nil {
		return nil, err
	}

	rows := slices.DeleteFunc(answer.Rows("data"), func(row loose.Object) bool { return !isMarked(row) })

	slices.SortStableFunc(rows, func(a, b loose.Object) int {
		return cmp.Compare(loose.Value(b.Object("time").Whole("updated")), loose.Value(a.Object("time").Whole("updated")))
	})

	threads := make([]wire.ThreadSummary, 0, len(rows))

	for _, row := range rows {
		threads = append(threads, threadOf(row))
	}

	return threads, nil
}

// own refuses a session that is none of the chat's.
func (o *OpenCode) own(ctx context.Context, threadID string) error {
	if o.threadOf(ctx, threadID) != threadID {
		return wire.Refuse(wire.NotFound, "no such thread")
	}

	return nil
}

// Messages is the history of a thread.
func (o *OpenCode) Messages(ctx context.Context, threadID string) ([]wire.ThreadMessage, error) {
	if err := o.own(ctx, threadID); err != nil {
		return nil, err
	}

	rows, err := o.history(ctx, threadID)
	if err != nil {
		return nil, err
	}

	return messagesOf(rows), nil
}

// page is how many rows of a history OpenCode gives at most.
const page = 200

// history has the last rows of a session, the oldest of them first.
func (o *OpenCode) history(ctx context.Context, sessionID string) ([]loose.Object, error) {
	answer, err := o.api.get(ctx, sessionPath(sessionID)+"/message?order=desc&limit=200")
	if err != nil {
		return nil, err
	}

	rows := answer.Rows("data")
	slices.Reverse(rows)

	return rows, nil
}

// Send gives OpenCode a message, which waits there while another turn runs.
func (o *OpenCode) Send(ctx context.Context, threadID, text, commandID string) (turnID string, err error) {
	if ownErr := o.own(ctx, threadID); ownErr != nil {
		return "", ownErr
	}

	if discardErr := o.discardOld(ctx, threadID); discardErr != nil {
		return "", discardErr
	}

	sent := &turn{ThreadID: threadID, TurnID: idOf(commandID), commandID: commandID, heard: time.Now()}

	// What happens in the turn can be heard before the answer to this request.
	o.mu.Lock()
	chat := o.thread(threadID)
	chat.waiting = append(chat.waiting, sent)
	o.mu.Unlock()

	_, err = o.api.call(ctx, http.MethodPost, sessionPath(threadID)+"/prompt", map[string]any{
		"id": sent.TurnID, "text": text, "delivery": "queue",
	})

	o.mu.Lock()
	defer o.mu.Unlock()

	if err != nil && !sent.isTold {
		chat.drop(sent)

		return "", err
	}

	if chat.find(sent.TurnID) == sent {
		o.tell(sent)
	}

	return sent.TurnID, nil
}

// discardOld takes back the messages that wait from before OpenCode or the bridge started
// anew. The members were told that those failed, so they may not run now. The member
// decides whether to ask again.
func (o *OpenCode) discardOld(ctx context.Context, threadID string) error {
	o.mu.Lock()
	isBusy := len(o.thread(threadID).open()) > 0
	o.mu.Unlock()

	if isBusy {
		return nil
	}

	answer, err := o.api.get(ctx, sessionPath(threadID)+"/inbox")
	if err != nil {
		return err
	}

	for _, row := range answer.Rows("data") {
		if id := loose.Value(row.Text("id")); isOurs(id) {
			if err := o.takeBack(ctx, threadID, id); err != nil {
				return err
			}

			o.say("Took back a message that waited from before a restart")
		}
	}

	return nil
}

// takeBack cancels a message that OpenCode has not begun. One that it has is left alone.
func (o *OpenCode) takeBack(ctx context.Context, threadID, id string) error {
	_, err := o.api.call(ctx, http.MethodDelete, inboxPath(threadID, id), nil)

	return err
}

// Abort stops a turn, or takes its message back when it has not begun.
func (o *OpenCode) Abort(ctx context.Context, threadID, turnID string) error {
	if err := o.own(ctx, threadID); err != nil {
		return err
	}

	o.mu.Lock()

	chat := o.thread(threadID)
	found, current := chat.find(turnID), chat.current

	helpers := slices.Collect(maps.Keys(chat.helpers))

	isWaiting := found != nil && found != current
	if isWaiting {
		// It can begin meanwhile, and is stopped then.
		found.isStopping = true
	}

	o.mu.Unlock()

	switch {
	case isWaiting:
		return o.takeBack(ctx, threadID, turnID) // an event says that it is gone
	case found == nil && current != nil:
		return wire.Refuse(wire.NotFound, "the turn is over")
	}

	// A bridge that started anew does not know what runs.
	if err := o.stop(ctx, threadID); err != nil {
		return err
	}

	for _, id := range helpers {
		o.interrupt(ctx, id)
	}

	// While only the agents worked that it started, there is nothing to interrupt in the
	// thread, and no event says that the turn is over.
	o.mu.Lock()
	defer o.mu.Unlock()

	if len(helpers) > 0 && current != nil && chat.current == current {
		o.end(chat, current, &wire.TurnAborted{Turn: current.Turn})
	}

	return nil
}

func (o *OpenCode) stop(ctx context.Context, threadID string) error {
	_, err := o.api.call(ctx, http.MethodPost, sessionPath(threadID)+"/interrupt", nil)

	return err
}

func (o *OpenCode) interrupt(ctx context.Context, threadID string) {
	if err := o.stop(ctx, threadID); err != nil {
		o.say("Cannot stop a turn: " + wire.Clip(err.Error(), 120))
	}
}

// refused is what the agent reads when a member says no. With a reason it goes on and can
// say what it did not do. Without one OpenCode breaks the turn off.
const refused = "The person did not allow this. Do not try it another way. Say what you could not do."

// ResolveApproval answers OpenCode, when it waits for a person in a thread of the chat.
func (o *OpenCode) ResolveApproval(ctx context.Context, approvalID string, choice wire.Choice) error {
	o.mu.Lock()
	held, ok := o.approvals[approvalID]
	o.mu.Unlock()

	if !ok {
		return wire.Refuse(wire.NotFound, "no such approval")
	}

	answer := map[string]any{"decision": replies[choice]}
	if choice == wire.Deny {
		answer["message"] = refused
	}

	_, err := o.api.call(ctx, http.MethodPost, strings.Join([]string{sessionPath(held.sessionID), "permission", approvalID, "reply"}, "/"), answer)

	return err // an event says that it is settled
}
