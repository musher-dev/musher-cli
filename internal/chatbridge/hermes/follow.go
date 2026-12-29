package hermes

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/musher-dev/musher-cli/internal/backoff"
	"github.com/musher-dev/musher-cli/internal/chatbridge/link"
	"github.com/musher-dev/musher-cli/internal/chatbridge/loose"
	"github.com/musher-dev/musher-cli/internal/chatbridge/wire"
	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
)

// silence is how long the events of a run may stop. Hermes sends a comment every ten
// seconds.
const silence = time.Minute

const (
	// patience is how long a run may show no sign of work. Hermes keeps other runs out of
	// a thread for five minutes after it died in one, and says nothing of that. An answer
	// that comes after those is still wanted.
	patience = 10 * time.Minute
	// lost is how many streams of a run in a row may end with nothing new in them.
	lost = 3
)

var (
	errIdle   = errors.New("the run did nothing for 10 minutes, so it was stopped")
	errSilent = errors.New("the run's event stream was silent for 60 s")
	errLong   = errors.New("the run's event stream sent over 1 MiB without ending a frame")
	errEarly  = errors.New("the run's event stream ended before the run did")
	errLost   = errors.New("Hermes lost the run when it started anew")
	// errAgain asks for the events once more.
	errAgain = errors.New("the run goes on")
	// errStopped is no failure of the run.
	errStopped = errors.New("the chat bridge stopped before the run ended")
)

// followed is a turn, and how far its events were heard.
type followed struct {
	turn

	// seq is the number that Hermes gave the last event, or nil.
	seq *int64
	// began means that there was a sign of work.
	began bool
	// quiet is how many streams in a row had nothing new.
	quiet int
}

// follow sends what happens in a run, and always an end of it.
func (h *Hermes) follow(ctx context.Context, started turn) {
	defer h.release(started.TurnID)

	run := &followed{turn: started}

	for {
		err := h.events(ctx, run)
		if err != nil && ctx.Err() == nil {
			err = h.settle(ctx, run, err)
		}

		switch {
		case err == nil:
			h.runs.forget(run.TurnID)

			return
		case errors.Is(err, errAgain):
			continue
		case ctx.Err() != nil:
			err = errStopped
		}

		// The run may go on in Hermes, so it stays in the file: the next message in its
		// thread asks what became of it.
		h.fail(run.turn, err)
		h.doubted()

		return
	}
}

// settle asks what became of a run whose events ended before it did. It sends the end of
// one that has ended. The answer is errAgain when the events are worth another try, and
// else why the turn fails. The message is never sent again: Hermes might act on it twice.
func (h *Hermes) settle(ctx context.Context, run *followed, why error) error {
	state, err := h.call(ctx, &request{method: http.MethodGet, path: runPath(run.TurnID)})
	if err != nil {
		return why // it says more than that Hermes does not answer now
	}

	switch status := loose.Value(state.Text("status")); {
	case status == "unknown":
		return errLost
	case hasEnded(status):
		// The state has what the last event would have had.
		state["event"] = "run." + status
		h.pass(ctx, run, state)

		return nil
	case errors.Is(why, errIdle):
		// One that waits for another run of its thread has not been given its turn.
		if status == "queued" {
			return errAgain
		}

		// The member is told that it failed, so it may not act later.
		if err := h.stop(ctx, run.TurnID); err != nil {
			h.say("Cannot stop a run that did nothing: " + wire.Clip(err.Error(), 120))
		}

		return why
	}

	run.quiet++

	// Without a number to go on from, Hermes would tell everything again.
	if run.quiet >= lost || (run.began && run.seq == nil) {
		return why
	}

	if err := backoff.Sleep(ctx, backoff.BridgeStream.Delay(run.quiet, 0)); err != nil {
		return why
	}

	return errAgain
}

// hasEnded reports whether nothing more happens in a run with this status.
func hasEnded(status string) bool {
	switch status {
	case "completed", "failed", "cancelled", "interrupted": //nolint:misspell // Hermes's word
		return true
	default:
		return false
	}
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
func (h *Hermes) events(ctx context.Context, run *followed) error {
	waited, idle := link.WithIdle(ctx, patience)
	defer idle.Stop()

	if run.began {
		idle.Stop()
	}

	err := h.read(waited, run, idle.Stop)
	if err != nil && waited.Err() != nil && ctx.Err() == nil {
		return errIdle
	}

	return err
}

// read is events, once. It calls began when there is a sign of work.
func (h *Hermes) read(ctx context.Context, run *followed, began func()) error {
	watched, idle := link.WithIdle(ctx, silence)
	defer idle.Stop()

	watched, cancel := context.WithCancel(watched)
	defer cancel()

	asked := &request{method: http.MethodGet, path: runPath(run.TurnID) + "/events", isStream: true}
	if run.seq != nil {
		asked.query = "last_seq=" + strconv.FormatInt(*run.seq, 10)
	}

	response, err := h.api.open(watched, asked)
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

		run.heard(event)

		if run.began {
			began()
		}

		if h.pass(ctx, run, event) {
			return nil
		}
	}
}

// heard notes how far a run is.
func (f *followed) heard(event loose.Object) {
	f.quiet = 0
	f.began = f.began || loose.Value(event.Text("event")) != "run.queued"

	if seq := event.Whole("seq"); seq != nil {
		f.seq = seq
	}
}

// pass sends what one event means, and reports whether it was the last.
func (h *Hermes) pass(ctx context.Context, run *followed, event loose.Object) (over bool) {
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
