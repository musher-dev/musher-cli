package hermes

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"sync"

	"github.com/musher-dev/musher-cli/internal/chatbridge/link"
	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/safeio"
)

// maxRuns is how many runs are remembered. The oldest go first: nobody came back to
// their threads.
const maxRuns = 200

// runs are the runs that this bridge started and did not see end, the oldest first. A
// file has them, so that a bridge that starts later knows them.
type runs struct {
	path    string
	trouble *link.Trouble

	mu sync.Mutex
	// open has a pair for each run: its id, and its thread's.
	open [][2]string
}

// openRuns reads the file. One that is missing or cut short has no runs.
func openRuns(path string, say func(line string)) *runs {
	known := &runs{path: path, trouble: link.NewTrouble(say, "")}

	if text, err := safeio.ReadFile(path); err == nil {
		if err := json.Unmarshal(text, &known.open); err != nil {
			known.open = nil
		}
	}

	return known
}

// of are the runs of a thread.
func (r *runs) of(threadID string) []string {
	r.mu.Lock()
	defer r.mu.Unlock()

	var turnIDs []string

	for _, run := range r.open {
		if run[1] == threadID {
			turnIDs = append(turnIDs, run[0])
		}
	}

	return turnIDs
}

func (r *runs) add(turnID, threadID string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.open = slices.DeleteFunc(r.open, func(run [2]string) bool { return run[0] == turnID })
	r.open = append(r.open, [2]string{turnID, threadID})
	r.open = r.open[max(0, len(r.open)-maxRuns):]
	r.save()
}

func (r *runs) forget(turnID string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	before := len(r.open)

	r.open = slices.DeleteFunc(r.open, func(run [2]string) bool { return run[0] == turnID })
	if len(r.open) != before {
		r.save()
	}
}

// save writes the file. A chat goes on without it: it only matters when Hermes and the
// bridge both start anew.
func (r *runs) save() {
	if err := r.write(); err != nil {
		r.trouble.Begins("file", "Cannot remember the runs that are open: "+err.Error())

		return
	}

	r.trouble.Over("The runs that are open are remembered again")
}

func (r *runs) write() error {
	text, err := json.Marshal(r.open)
	if err != nil {
		return repoerrors.Errorf("encode the runs: %w", err)
	}

	if err := safeio.MkdirAll(filepath.Dir(r.path), 0o700); err != nil {
		return repoerrors.Errorf("make a directory: %w", err)
	}

	if err := safeio.WriteFileAtomic(r.path, text, 0o600); err != nil {
		return repoerrors.Errorf("write a file: %w", err)
	}

	return nil
}
