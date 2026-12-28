package chatbridge

import (
	"crypto/sha256"
	"sync"
	"time"

	"github.com/musher-dev/musher-cli/internal/chatbridge/wire"
)

const (
	// windowOf is how long a command's result is kept. The relay may send a command
	// again, and it must not run twice.
	windowOf = 10 * time.Minute
	// maxHeld is how many results are kept.
	maxHeld = 5000
)

// window has the commands of the last minutes and their results.
type window struct {
	mu    sync.Mutex
	held  map[string]*held
	order []*held
}

// held is one command. Its result can be read once done is closed.
type held struct {
	id     string
	at     time.Time
	digest [sha256.Size]byte
	done   chan struct{}
	result *wire.CommandResult
}

func newWindow() *window { return &window{held: map[string]*held{}} }

// digest tells two messages apart that came with one id. Commands of other types are
// all alike, because to run one of them again is harmless.
func digest(command *wire.Command) [sha256.Size]byte {
	if command.Type != wire.MessageSend {
		return [sha256.Size]byte{}
	}

	return sha256.Sum256([]byte(command.ThreadID + "\n" + command.Text))
}

// take notes a command. The caller runs it when it is the first with its id. It gets
// nil when the id was another message's.
func (w *window) take(command *wire.Command) (entry *held, first bool) {
	now := time.Now()

	w.mu.Lock()
	defer w.mu.Unlock()

	for len(w.order) > 0 && (now.Sub(w.order[0].at) >= windowOf || len(w.order) > maxHeld) {
		w.forget(w.order[0])
		w.order = w.order[1:]
	}

	sum := digest(command)

	if prior := w.held[command.ID]; prior != nil {
		if prior.digest != sum {
			return nil, false
		}

		return prior, false
	}

	entry = &held{id: command.ID, at: now, digest: sum, done: make(chan struct{})}
	w.held[command.ID] = entry
	w.order = append(w.order, entry)

	return entry, true
}

// finish gives a command its result, for whoever waits for it too. One that found no
// harness is not kept: nothing ran, so it may run when it comes again.
func (w *window) finish(entry *held, result *wire.CommandResult) {
	entry.result = result
	close(entry.done)

	if result.Error != nil && result.Error.Code == wire.HarnessUnavailable {
		w.mu.Lock()
		w.forget(entry)
		w.mu.Unlock()
	}
}

func (w *window) forget(entry *held) {
	if w.held[entry.id] == entry {
		delete(w.held, entry.id)
	}
}
