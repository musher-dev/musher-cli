package hermes

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/musher-dev/musher-cli/internal/chatbridge/link"
	"github.com/musher-dev/musher-cli/internal/chatbridge/loose"
	"github.com/musher-dev/musher-cli/internal/chatbridge/wire"
	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
)

// silence is how long the events of a run may stop. Hermes sends a comment every ten
// seconds.
const silence = time.Minute

var (
	errSilent = errors.New("the run's event stream was silent for 60 s")
	errLong   = errors.New("the run's event stream sent over 1 MiB without ending a frame")
	errEarly  = errors.New("the run's event stream ended before the run did")
	// errStopped is no failure of the run.
	errStopped = errors.New("the chat bridge stopped before the run ended")
)

// follow sends what happens in a run, and always an end of it.
func (h *Hermes) follow(ctx context.Context, run turn) {
	defer h.release(run.TurnID)

	err := h.events(ctx, run)
	if err == nil {
		h.runs.forget(run.TurnID)

		return
	}

	// The run may go on in Hermes, so it stays in the file: the next message in its
	// thread asks what became of it.
	if ctx.Err() != nil {
		err = errStopped
	}

	h.fail(run, err)
	h.doubted()
}

func (h *Hermes) fail(run turn, err error) {
	h.emit(&wire.TurnFailed{Turn: run.Turn, Problem: wire.Problem{Code: wire.HarnessError, Detail: wire.Clip(err.Error(), maxDetail)}})
}

// release drops the approvals of a run that nobody can answer any more.
func (h *Hermes) release(turnID string) {
	h.mu.Lock()
	defer h.mu.Unlock()

	for id, held := range h.approvals {
		if held.turnID == turnID {
			delete(h.approvals, id)
		}
	}
}

// events passes on the events of a run until its last one.
func (h *Hermes) events(ctx context.Context, run turn) error {
	watched, idle := link.WithIdle(ctx, silence)
	defer idle.Stop()

	watched, cancel := context.WithCancel(watched)
	defer cancel()

	response, err := h.api.open(watched, &request{method: http.MethodGet, path: runPath(run.TurnID) + "/events", isStream: true})
	if err != nil {
		return explained(watched, err)
	}
	defer response.Body.Close()

	if status := response.StatusCode; status/100 != http.StatusOK/100 {
		return repoerrors.Errorf("the run's events answered %d", status)
	}

	frames := link.NewFrames(idle.Reader(response.Body))

	for {
		data, err := frames.Next()
		if err != nil {
			return explained(watched, err)
		}

		event, ok := loose.Parse([]byte(data))
		if !ok {
			continue
		}

		if h.pass(ctx, run, event, idle) {
			return nil
		}
	}
}

// pass sends what one event means, and reports whether it was the last.
func (h *Hermes) pass(ctx context.Context, run turn, event loose.Object, idle *link.Idle) (over bool) {
	meant := mapEvent(event, run.Turn)

	if meant.approval != nil {
		h.mu.Lock()
		h.approvals[meant.approvalID] = *meant.approval
		h.mu.Unlock()
	}

	for _, event := range meant.events {
		h.emit(event)
	}

	if meant.completed {
		// Nothing more comes on the stream.
		idle.Stop()

		after, err := h.session(ctx, run.ThreadID)
		if err != nil {
			after = nil // then the usage says less
		}

		h.emit(completedOf(event, run.Turn, run.before, after))
	}

	return meant.over
}

// explained is why a run could not be followed to its end, for a member.
func explained(ctx context.Context, err error) error {
	switch {
	case errors.Is(context.Cause(ctx), link.ErrSilent):
		return errSilent
	case errors.Is(err, link.ErrFrameTooLong):
		return errLong
	case isUnreachable(err):
		return err
	default:
		return errEarly
	}
}
