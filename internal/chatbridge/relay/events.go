package relay

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/musher-dev/musher-cli/internal/backoff"
	"github.com/musher-dev/musher-cli/internal/chatbridge/wire"
	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/service"
	"github.com/musher-dev/musher-cli/internal/transport"
)

const (
	postTimeout = 30 * time.Second
	// gather is how long an event waits for others to go with it.
	gather = 50 * time.Millisecond
	// keyRefused is how long to leave a relay alone that refuses the key. A person has
	// to change something first.
	keyRefused = time.Minute
	// done is the wait of a line that is empty.
	done = -1
)

// Deliver sends events until ctx ends. Only one may run, and not beside Drain.
func (r *Relay) Deliver(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-r.wake:
		}

		for wait := gather; wait != done; wait = r.flush(ctx) {
			if !service.Sleep(ctx, wait) {
				return
			}
		}
	}
}

// Drain sends what still waits, and gives up at the first trouble: it is for a bridge
// that is stopping.
func (r *Relay) Drain(ctx context.Context) {
	for ctx.Err() == nil && r.flush(ctx) == 0 {
		continue
	}
}

// batch is the body of a request with these events.
func (r *Relay) batch(events []waiting) []byte {
	var body bytes.Buffer

	fmt.Fprintf(&body, `{"instance":%q,"harness":%q,"bridgeVersion":%q,"events":[`, r.instance, r.options.Harness, r.options.Version)

	for index := range events {
		if index > 0 {
			body.WriteByte(',')
		}

		body.Write(events[index].body)
	}

	body.WriteString("]}")

	return body.Bytes()
}

// flush posts the oldest events and answers how long to wait before the next ones, or
// done when none are left.
func (r *Relay) flush(ctx context.Context) time.Duration {
	events := r.oldest()
	if len(events) == 0 {
		return done
	}

	status, err := r.post(ctx, r.batch(events))
	if ctx.Err() != nil {
		return done
	}

	wait := time.Duration(0)

	switch {
	case err != nil:
		wait = r.later("unreachable", "Musher's relay cannot be reached to send events")
	case status/100 == http.StatusOK/100, status == http.StatusConflict:
		// 409: the relay holds these events already.
		r.failures = 0
		r.posting.Over("Events reach Musher again")
		r.settle(events)
	case status == http.StatusRequestEntityTooLarge, status == http.StatusBadRequest, status == http.StatusUnprocessableEntity:
		r.failures = 0
		r.refused(events, status)
	case status == http.StatusUnauthorized, status == http.StatusForbidden:
		wait = keyRefused

		r.posting.Begins("key", refusedWith("events", status)+", so the chat key is not accepted. Trying again every minute")
	default:
		wait = r.later(strconv.Itoa(status), refusedWith("events", status))
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if len(r.waiting) == 0 {
		return done
	}

	return wait
}

func refusedWith(what string, status int) string {
	return "Musher's relay refused " + what + " with " + strconv.Itoa(status)
}

func (r *Relay) later(kind, line string) time.Duration {
	r.failures++
	r.posting.Begins(kind, line+". Trying again, about "+backoff.BridgeEvents.Max.String()+" apart at most")

	return backoff.BridgeEvents.Delay(r.failures, 0)
}

func (r *Relay) oldest() []waiting {
	r.mu.Lock()
	defer r.mu.Unlock()

	most := wire.MaxBatchEvents
	if r.split != nil {
		most = r.split.size
	}

	return slices.Clone(r.waiting[:min(most, len(r.waiting))])
}

func (r *Relay) post(ctx context.Context, body []byte) (status int, err error) {
	ctx, cancel := context.WithTimeout(ctx, postTimeout)
	defer cancel()

	request, err := r.request(ctx, http.MethodPost, eventsPath, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}

	request.Header.Set("Content-Type", "application/json")

	response, err := r.client.Do(request)
	if err != nil {
		return 0, repoerrors.Errorf("post events: %w", err)
	}
	defer response.Body.Close()

	// The status is the whole answer. The body is read only for the connection's sake.
	_ = transport.Drain(response.Body) //nolint:errcheck // a connection that broke is made anew

	return response.StatusCode, nil
}

// settle takes events that need no other try out of the line.
func (r *Relay) settle(events []waiting) {
	last := events[len(events)-1].Seq

	r.mu.Lock()
	defer r.mu.Unlock()

	r.waiting = slices.DeleteFunc(r.waiting, func(w waiting) bool { return w.Seq <= last })
	if r.split != nil && last >= r.split.until {
		r.split = nil
	}
}

// refused deals with events that the relay will never take as they are: too large, or
// with something in them that it cannot read. It looks for the one at fault by halves,
// so that the others arrive. Of that one a command still gets its answer.
func (r *Relay) refused(events []waiting, status int) {
	first, last := &events[0], events[len(events)-1].Seq

	if len(events) > 1 {
		half := (len(events) + 1) / 2

		r.mu.Lock()

		if r.split != nil {
			last = max(last, r.split.until)
		}

		r.split = &split{size: half, until: last}
		r.mu.Unlock()

		return
	}

	why := "does not read it"
	if status == http.StatusRequestEntityTooLarge {
		why = "finds it too large"
	}

	result, isResult := first.Event.(*wire.CommandResult)
	if isResult && result.OK {
		answer := tooLarge(result)
		if status != http.StatusRequestEntityTooLarge {
			answer = wire.Failed(result.CommandID, wire.HarnessError, "Musher cannot read the agent's answer")
		}

		if r.replace(first, answer) {
			r.options.Say(fmt.Sprintf("Event %d (%s): the relay %s (%d). Answered that the command failed", first.Seq, first.Kind(), why, status))

			return
		}
	}

	r.options.Say(fmt.Sprintf("Event %d (%s): the relay %s (%d). Dropped it", first.Seq, first.Kind(), why, status))
	r.settle(events)
}

// replace puts another event in the place of one that waits.
func (r *Relay) replace(old *waiting, event wire.Event) bool {
	envelope := wire.Envelope{Seq: old.Seq, At: old.At, Event: event}

	body, err := envelope.Encode()
	if err != nil {
		return false
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	at := slices.IndexFunc(r.waiting, func(w waiting) bool { return w.Seq == old.Seq })
	if at < 0 {
		return false
	}

	r.waiting[at] = waiting{envelope, body}

	return true
}
