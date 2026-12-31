package opencode

import (
	"context"
	"slices"
	"time"

	"github.com/musher-dev/musher-cli/internal/chatbridge/loose"
	"github.com/musher-dev/musher-cli/internal/chatbridge/wire"
)

// catchUp asks what happened while nobody listened: which turns ended, and which requests
// wait for a person.
func (o *OpenCode) catchUp(ctx context.Context) error {
	waiting, err := o.api.get(ctx, "/api/permission/request")
	if err != nil {
		return err
	}

	for _, threadID := range o.unfinished(func(*turn) bool { return true }) {
		o.settle(ctx, threadID)
	}

	pending := map[string]bool{}

	for _, asked := range waiting.Rows("data") {
		pending[loose.Value(asked.Text("id"))] = true

		if threadID := o.threadOf(ctx, loose.Value(asked.Text("sessionID"))); threadID != "" {
			o.heardRequest(asked, threadID)
		}
	}

	o.mu.Lock()
	defer o.mu.Unlock()

	for id := range o.approvals {
		if !pending[id] {
			o.settleApproval(id, nil)
		}
	}

	return nil
}

// askAboutQuiet looks after turns that show no sign, so that no member waits for good. A
// tool can take long, and then OpenCode says that the session is active.
func (o *OpenCode) askAboutQuiet(ctx context.Context) {
	threads := o.unfinished(func(open *turn) bool { return time.Since(open.heard) >= quiet })
	if len(threads) == 0 {
		return
	}

	active, err := o.active(ctx)
	if err != nil {
		return // the stream breaks too, if this is more than a moment
	}

	for _, threadID := range threads {
		if !o.isAtWork(active, threadID) {
			o.settle(ctx, threadID)
		}

		o.touch(threadID)
	}
}

// unfinished are the threads with an open turn that is so.
func (o *OpenCode) unfinished(isSo func(open *turn) bool) []string {
	o.mu.Lock()
	defer o.mu.Unlock()

	var threads []string

	for id, of := range o.threads {
		if slices.ContainsFunc(of.open(), isSo) {
			threads = append(threads, id)
		}
	}

	return threads
}

// touch has the turns of a thread wait again before they are asked about.
func (o *OpenCode) touch(threadID string) {
	o.mu.Lock()
	defer o.mu.Unlock()

	for _, each := range o.thread(threadID).open() {
		each.heard = time.Now()
	}
}

// active are the sessions in which OpenCode works now.
func (o *OpenCode) active(ctx context.Context) (loose.Object, error) {
	answer, err := o.api.get(ctx, "/api/session/active")
	if err != nil {
		return nil, err
	}

	return answer.Object("data"), nil
}

// isAtWork reports whether OpenCode works in a thread, or an agent that it started there. It
// notes which of those do.
func (o *OpenCode) isAtWork(active loose.Object, threadID string) bool {
	o.mu.Lock()
	defer o.mu.Unlock()

	helpers := map[string]bool{}

	for id := range active {
		if id != threadID && o.known[id] == threadID {
			helpers[id] = true
		}
	}

	o.thread(threadID).helpers = helpers

	return active[threadID] != nil || len(helpers) > 0
}

// settle gives each open turn of a thread the end that its history has. A turn that has
// none, and that nobody works on, was lost: OpenCode does not go on with it after a crash.
// The message is never sent again, because the agent could then act twice.
func (o *OpenCode) settle(ctx context.Context, threadID string) {
	// This order matters: a turn that ends in between is in the history.
	active, err := o.active(ctx)
	if err != nil {
		return
	}

	rows, err := o.history(ctx, threadID)
	if err != nil {
		return
	}

	isActive := o.isAtWork(active, threadID)

	var unsent []string

	o.mu.Lock()

	chat := o.thread(threadID)
	isOpen := func(id string) bool { return chat.find(id) != nil }

	open := chat.open()
	pasts := make([]past, len(open)+1)

	for index, each := range open {
		pasts[index] = pastOf(rows, each, isOpen)
	}

	for index, each := range open {
		found := pasts[index]
		// OpenCode paused after the last turn that it began, and agents still work for it.
		isKept := len(chat.helpers) > 0 && !pasts[index+1].isBegun

		switch {
		case found.end != nil && !isKept:
			o.end(chat, each, found.end)
		case isActive:
			if found.isBegun && chat.current != each {
				o.tell(each)
				chat.begin(each, found.at)
			}

			each.hasGap = each.hasGap || found.isBegun
		default:
			if !found.isBegun {
				unsent = append(unsent, each.TurnID)
			}

			o.end(chat, each, failed(each.Turn, errLost.Error()))
		}
	}

	o.mu.Unlock()

	// Their members were told that they failed.
	for _, id := range unsent {
		if err := o.takeBack(ctx, threadID, id); err != nil {
			o.say("Cannot take back a message that OpenCode lost: " + wire.Clip(err.Error(), 120))
		}
	}
}

// past is what the history of a thread says of a turn.
type past struct {
	isBegun bool
	at      int64
	// end is nil when the history has none.
	end wire.Event
}

// pastOf reads the rows of a turn: those after its message, until the message of another
// turn. It has an end when OpenCode paused, or went on with that message.
func pastOf(rows []loose.Object, open *turn, isOpen func(id string) bool) past {
	var (
		found = past{isBegun: true}
		said  reply
		// problem is why the last call failed.
		problem loose.Object
	)

	index := slices.IndexFunc(rows, func(row loose.Object) bool { return loose.Value(row.Text("id")) == open.TurnID })

	switch {
	case index >= 0:
		found.at = loose.Value(rows[index].Object("time").Whole("created"))
		rows = rows[index+1:]
	case open.began != 0 && len(rows) >= page:
		// The message of a long turn is on an earlier page.
		found.at = open.began
	default:
		return past{}
	}

	for _, row := range rows {
		switch loose.Value(row.Text("type")) {
		case "synthetic":
			// What an agent reports that works in the background, so the turn goes on.
			found.end = nil
		case ofPerson:
			if found.end == nil && isOpen(loose.Value(row.Text("id"))) {
				found.end = said.completed(open.Turn)
			}

			return found
		case "assistant":
			said.read(row)
			problem = row.Object("error")
		case "idle":
			switch loose.Value(row.Text("outcome")) {
			case "failed":
				found.end = failed(open.Turn, detailOf(problem, "the turn failed"))
			case "interrupted":
				found.end = &wire.TurnAborted{Turn: open.Turn}
			default:
				found.end = said.completed(open.Turn)
			}
		}
	}

	return found
}

// read adds a row of the assistant, which is one call of the model.
func (r *reply) read(row loose.Object) {
	r.isOld = true

	r.says(textIn(row))
	r.used(row.Object("tokens"))
}
