package opencode

import (
	"slices"
	"strings"
	"time"

	"github.com/musher-dev/musher-cli/internal/chatbridge/loose"
	"github.com/musher-dev/musher-cli/internal/chatbridge/wire"
)

// turn is the work for one message. Its id is that of the message, which the bridge
// chose, or which OpenCode chose when it wrote the message itself.
type turn struct {
	wire.Turn

	// commandID is the member's command, and empty in a turn that OpenCode began.
	commandID string
	// isTold means that the relay heard of the start.
	isTold bool
	// isStopping means that it was stopped before it began.
	isStopping bool
	// hasGap means that events of it were missed. Its history then has its end.
	hasGap bool
	// began is when OpenCode took the message, in its own milliseconds.
	began int64
	// heard is when the last sign of it came.
	heard time.Time

	reply reply
	// tools are the names of the tools in use, by the id of the call.
	tools map[string]string
}

// reply is what the assistant said in a turn, and what its model calls used.
type reply struct {
	text string
	// isOld means that a tool was used after the text, so that a new text replaces it.
	isOld bool
	// hasStreamed means that text was passed on, and isApart that the next text is
	// another part.
	hasStreamed, isApart bool
	usage                wire.Usage
}

// says is the text of one part of an answer.
func (r *reply) says(text string) {
	switch {
	case text == "":
	case r.isOld || r.text == "":
		r.text, r.isOld = text, false
	default:
		r.text += "\n\n" + text
	}
}

// used adds the tokens of a call. OpenCode counts what the model thought apart.
func (r *reply) used(tokens loose.Object) {
	if tokens == nil {
		return
	}

	cache := tokens.Object("cache")

	for _, each := range []struct {
		total **int64
		added int64
	}{
		{&r.usage.InputTokens, loose.Value(tokens.Whole("input"))},
		{&r.usage.OutputTokens, loose.Value(tokens.Whole("output")) + loose.Value(tokens.Whole("reasoning"))},
		{&r.usage.CacheReadTokens, loose.Value(cache.Whole("read"))},
		{&r.usage.CacheWriteTokens, loose.Value(cache.Whole("write"))},
		{&r.usage.ModelCalls, 1},
	} {
		*each.total = new(loose.Value(*each.total) + each.added)
	}
}

// completed is the end of a turn that did what it was asked.
func (r *reply) completed(of wire.Turn) *wire.TurnCompleted {
	done := &wire.TurnCompleted{Turn: of, Text: &r.text}

	if r.usage.ModelCalls != nil {
		done.Usage = &r.usage
	}

	return done
}

// thread is a session of the chat with the turns that have no end yet.
type thread struct {
	// current is the turn that OpenCode works on, or nil.
	current *turn
	// waiting are the turns that it has not begun, the oldest first.
	waiting []*turn
	// helpers are the sessions of agents that the thread's own one started, and that work
	// now. OpenCode pauses in the thread meanwhile, and goes on when one reports.
	helpers map[string]bool
}

// open are the turns without an end, in their order.
func (t *thread) open() []*turn {
	if t.current == nil {
		return slices.Clone(t.waiting)
	}

	return append([]*turn{t.current}, t.waiting...)
}

func (t *thread) find(id string) *turn {
	for _, each := range t.open() {
		if each.TurnID == id {
			return each
		}
	}

	return nil
}

func (t *thread) drop(gone *turn) {
	if t.current == gone {
		t.current = nil
	}

	t.waiting = slices.DeleteFunc(t.waiting, func(each *turn) bool { return each == gone })
}

// begin makes a turn the current one.
func (t *thread) begin(next *turn, at int64) {
	t.drop(next)

	t.current, next.began = next, at
}

// idPrefix begins the id of each message in OpenCode.
const idPrefix = "msg_"

// idOf is the id of the message that a command sends. OpenCode takes a message only once
// for an id.
func idOf(commandID string) string { return idPrefix + strings.ReplaceAll(commandID, "-", "") }

// isOurs reports whether the bridge gave a message its id. OpenCode's own are shorter.
func isOurs(id string) bool {
	hex, ok := strings.CutPrefix(id, idPrefix)

	return ok && len(hex) == 32 && strings.Trim(hex, "0123456789abcdef") == ""
}
