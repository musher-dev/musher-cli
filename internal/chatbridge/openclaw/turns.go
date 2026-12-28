package openclaw

import (
	"slices"

	"github.com/musher-dev/musher-cli/internal/chatbridge/wire"
)

// maxEnded is how many turns that ended are remembered.
const maxEnded = 500

// turns are those that a member sees running. Only the goroutine that reads the
// connection uses them.
type turns struct {
	open []wire.Turn
	// ended are the ids of the last ones that have an end, so that a late event opens
	// none again. A true one got its end from the bridge.
	ended map[string]bool
	order []string
}

// begin notes a turn, unless it has ended.
func (t *turns) begin(turn wire.Turn) {
	if _, over := t.ended[turn.TurnID]; !over && !slices.Contains(t.open, turn) {
		t.open = append(t.open, turn)
	}
}

func (t *turns) end(turn wire.Turn, byBridge bool) {
	t.open = slices.DeleteFunc(t.open, func(other wire.Turn) bool { return other == turn })

	if _, over := t.ended[turn.TurnID]; over {
		return
	}

	if t.ended == nil {
		t.ended = map[string]bool{}
	}

	t.ended[turn.TurnID] = byBridge

	if t.order = append(t.order, turn.TurnID); len(t.order) > maxEnded {
		delete(t.ended, t.order[0])
		t.order = t.order[1:]
	}
}

// isGivenUp reports whether the bridge told that a turn failed. A member who was told so
// is not told anything else.
func (t *turns) isGivenUp(turnID string) bool { return t.ended[turnID] }
