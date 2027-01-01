package hermes

import (
	"sync"

	"github.com/musher-dev/musher-cli/internal/chatbridge/wire"
	"github.com/musher-dev/musher-cli/internal/safeio"
)

// told is the briefing of the agent, in the file that `musher agent run` keeps while
// Hermes's gateway runs. Hermes tells the agent of its HTTP API only what a request says,
// so every message carries it (docs/decisions/0008).
type told struct {
	path string

	mu sync.Mutex
	// before says that there was one. It does not go away while the gateway runs.
	before bool
}

// text is the briefing, or "" for an agent that was given none. An agent that has one is
// never sent a message without it.
func (t *told) text() (string, error) {
	if t.path == "" {
		return "", nil
	}

	content, exists, err := safeio.ReadFileIfExists(t.path)
	if err != nil {
		return "", wire.Refuse(wire.HarnessError, "the agent's charter cannot be read, so it was not sent the message")
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	if !exists && t.before {
		return "", wire.Refuse(wire.HarnessError, "the agent's charter is gone, so it was not sent the message")
	}

	if exists && len(content) == 0 {
		return "", wire.Refuse(wire.HarnessError, "the agent's charter is empty, so it was not sent the message")
	}

	t.before = exists

	return string(content), nil
}
