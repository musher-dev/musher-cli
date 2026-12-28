package openclaw

import (
	"encoding/json"
	"sync"

	"github.com/musher-dev/musher-cli/internal/chatbridge/link"
	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/safeio"
)

// threads are the sessions of OpenClaw that members chat in. OpenClaw tells of every
// session, also of those in its own pages, and only these are the bridge's. A file has
// them, so that a bridge that starts later knows them.
type threads struct {
	path    string
	trouble *link.Trouble

	mu    sync.Mutex
	known map[string]bool
	// order is the oldest first, as in the file.
	order []string
}

// openThreads reads the file. One that is missing or cut short has no threads: they are
// known again once a member lists them.
func openThreads(path string, say func(line string)) *threads {
	found := &threads{path: path, trouble: link.NewTrouble(say, ""), known: map[string]bool{}}

	text, err := safeio.ReadFile(path)
	if err != nil {
		return found
	}

	var ids []any
	if err := json.Unmarshal(text, &ids); err != nil {
		return found
	}

	for _, id := range ids {
		if id, ok := id.(string); ok {
			found.note(id)
		}
	}

	return found
}

func (t *threads) has(id string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()

	return t.known[id]
}

// add remembers threads.
func (t *threads) add(ids ...string) {
	t.mu.Lock()
	defer t.mu.Unlock()

	before := len(t.order)

	for _, id := range ids {
		t.note(id)
	}

	if len(t.order) == before {
		return
	}

	// A chat goes on without the file.
	if err := t.write(); err != nil {
		t.trouble.Begins("file", "Cannot remember the threads of the chat: "+err.Error())

		return
	}

	t.trouble.Over("The threads of the chat are remembered again")
}

func (t *threads) note(id string) {
	if !t.known[id] {
		t.known[id] = true
		t.order = append(t.order, id)
	}
}

func (t *threads) write() error {
	text, err := json.Marshal(t.order)
	if err != nil {
		return repoerrors.Errorf("encode the threads: %w", err)
	}

	return writePrivate(t.path, text)
}
