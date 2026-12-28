// Package relay is the chat bridge's client of Musher's relay, which is an API of its
// own with a credential of its own. The bridge opens no port: commands come down a
// stream that it holds open, and events go up in batches.
package relay

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/musher-dev/musher-cli/internal/chatbridge/link"
	"github.com/musher-dev/musher-cli/internal/chatbridge/wire"
	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/transport"
)

const (
	commandsPath = "/commands"
	eventsPath   = "/events"

	// maxWaiting is how many events wait for a relay that cannot be reached before
	// some are given up.
	maxWaiting = 2000
	// maxVersion is the longest version that the contract takes.
	maxVersion = 32
)

// Options say which relay, and who calls it.
type Options struct {
	// Base is the address that the paths are added to, https and without a slash at
	// its end.
	Base string
	// Key is the credential. It goes to Base and nowhere else, and is never said.
	Key     string
	Harness string
	Version string
	// Say tells the person who reads the log about trouble. It never gets a text of a
	// conversation.
	Say func(line string)
	// Transport is for tests. Nil is a connection of the relay's own.
	Transport http.RoundTripper
}

// Relay is one run of the bridge, as the relay sees it.
type Relay struct {
	options  Options
	instance string
	client   *http.Client

	mu      sync.Mutex
	waiting []waiting
	seq     int64
	// split is set after a batch was refused, until what was in it has been sent.
	split *split
	wake  chan struct{}

	// failures and posting belong to whoever sends events, and stream to whoever reads
	// commands.
	failures int
	posting  *link.Trouble
	stream   *link.Trouble
}

type waiting struct {
	wire.Envelope

	body []byte
}

type split struct {
	size  int
	until int64
}

// New makes the client of a relay, and connects to nothing yet.
func New(options *Options) *Relay {
	carrier := options.Transport
	if carrier == nil {
		// No proxy: the relay is the one address that the key may go to.
		carrier = &http.Transport{TLSClientConfig: transport.TLS(), DisableCompression: true, TLSHandshakeTimeout: postTimeout}
	}

	version := options.Version
	if len(version) > maxVersion {
		version = version[:maxVersion]
	}

	relay := &Relay{
		options:  *options,
		instance: uuid.NewString(),
		client: &http.Client{Transport: carrier, CheckRedirect: func(*http.Request, []*http.Request) error {
			return repoerrors.Errorf("the relay may not send the bridge elsewhere")
		}},
		wake:    make(chan struct{}, 1),
		posting: link.NewTrouble(options.Say, ""),
		stream:  link.NewTrouble(options.Say, "not connected yet"),
	}
	relay.options.Version = version

	return relay
}

func (r *Relay) request(ctx context.Context, method, path string, body io.Reader) (*http.Request, error) {
	request, err := http.NewRequestWithContext(ctx, method, r.options.Base+path, body)
	if err != nil {
		return nil, repoerrors.Errorf("make a request to the relay: %w", err)
	}

	request.Header.Set("Authorization", "Bearer "+r.options.Key)
	request.Header.Set("User-Agent", "musher-chat-bridge/"+r.options.Version+" ("+r.options.Harness+")")

	return request, nil
}

// Emit puts an event in line for the relay, and does not wait for it.
func (r *Relay) Emit(event wire.Event) {
	envelope := wire.Envelope{At: time.Now(), Event: event}
	kind := envelope.Kind()

	fitting, ok := wire.Conform(event)
	if !ok {
		r.options.Say("Dropped an event (" + kind + ") that names nothing Musher can take")

		return
	}

	envelope.Event = fitting

	r.mu.Lock()
	r.seq++
	envelope.Seq = r.seq
	cut := r.add(&envelope)
	r.shed()
	r.mu.Unlock()

	if cut != "" {
		r.options.Say(fmt.Sprintf("Event %d (%s) is over the relay's 256 KiB: %s", envelope.Seq, kind, cut))
	}

	select {
	case r.wake <- struct{}{}:
	default:
	}
}

// add puts an envelope at the end of the line, cut when a batch of it alone would be
// too large, and answers what was done to it. The result of a command always comes out
// in a size that can be sent.
func (r *Relay) add(envelope *wire.Envelope) (done string) {
	room := wire.MaxBatchBytes - len(r.batch(nil))

	fitted, ok := envelope.Fit(room)
	result, isResult := envelope.Event.(*wire.CommandResult)

	switch {
	case !ok && isResult:
		done = "answered that the command failed"
		fitted.Event = tooLarge(result)
	case !ok:
		done = "it cannot be shortened"
	case fitted.Event != envelope.Event:
		done = "shortened it"
	}

	body, err := fitted.Encode()
	if err != nil {
		return "it cannot be written as JSON"
	}

	r.waiting = append(r.waiting, waiting{fitted, body})

	return done
}

// tooLarge answers a command whose own result cannot be sent. The member is told,
// instead of waiting for nothing.
func tooLarge(result *wire.CommandResult) *wire.CommandResult {
	return wire.Failed(result.CommandID, wire.HarnessError, "the agent's answer is too large to send")
}

// shed gives up one event when too many wait: the oldest streamed text, which the end
// of its turn repeats, or else the oldest that nobody waits for.
func (r *Relay) shed() {
	if len(r.waiting) <= maxWaiting {
		return
	}

	victim := slices.IndexFunc(r.waiting, func(w waiting) bool { return wire.IsStreamed(w.Event) })
	if victim < 0 {
		victim = slices.IndexFunc(r.waiting, func(w waiting) bool { return !wire.IsNeeded(w.Event) })
	}

	if victim >= 0 {
		r.waiting = slices.Delete(r.waiting, victim, victim+1)
	}
}
