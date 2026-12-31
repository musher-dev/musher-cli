// Package opencode drives an OpenCode agent for the chat bridge, through the server that
// OpenCode has on the loopback address. A thread is an OpenCode session, and a turn is the
// work for one message.
package opencode

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/musher-dev/musher-cli/internal/backoff"
	"github.com/musher-dev/musher-cli/internal/chatbridge/link"
	"github.com/musher-dev/musher-cli/internal/chatbridge/loose"
	"github.com/musher-dev/musher-cli/internal/chatbridge/wire"
)

// Name is what the relay calls this harness.
const Name = "opencode"

const (
	// silence is how long the events may stop. OpenCode sends a comment every 15 seconds.
	silence = time.Minute
	// slowestStart is the longest wait between the tries to find a harness.
	slowestStart = 5 * time.Second
	// healthy is how long a connection lasts that is no part of a failure.
	healthy = 30 * time.Second
	// patience is how long turns are kept while OpenCode is away. It starts in a second,
	// and then their history tells what became of them.
	patience = time.Minute
	// quiet is how long a turn may show no sign before the bridge asks about it.
	quiet = 30 * time.Second
)

var (
	errStopped = errors.New("the chat bridge stopped before the turn ended")
	errAway    = errors.New("OpenCode stopped answering before the turn ended")
	errLost    = errors.New("OpenCode lost the turn when it started anew")
)

// Options say which OpenCode, and what to do with what it says.
type Options struct {
	// Password is that of OpenCode's server.
	Password string
	Emit     func(event wire.Event)
	// Say tells the person who reads the log about trouble. It never gets a text of a
	// conversation.
	Say func(line string)
	// Transport is for tests. Nil is a connection of the driver's own.
	Transport http.RoundTripper
}

// OpenCode is a driver of the chat bridge.
type OpenCode struct {
	api  *api
	emit func(event wire.Event)
	say  func(line string)

	// mu is held while an event is sent, so that they leave in their order. It is never
	// held during a request.
	mu        sync.Mutex
	ready     bool
	threads   map[string]*thread
	approvals map[string]approval
	// known has the thread that each session belongs to: itself, that of the agent which
	// started it, or none when it is not of the chat.
	known map[string]string
}

// approval is a request that waits for a person. The session can be that of another agent
// that the thread's own one started.
type approval struct {
	wire.Doing

	sessionID string
}

// New makes a driver, and asks OpenCode nothing yet.
func New(options *Options) *OpenCode {
	return &OpenCode{
		api:       newAPI(options.Password, options.Transport),
		emit:      options.Emit,
		say:       options.Say,
		threads:   map[string]*thread{},
		approvals: map[string]approval{},
		known:     map[string]string{},
	}
}

// Ready reports whether OpenCode tells the bridge what happens.
func (o *OpenCode) Ready() bool {
	o.mu.Lock()
	defer o.mu.Unlock()

	return o.ready
}

func (o *OpenCode) become(ready bool) {
	o.mu.Lock()
	defer o.mu.Unlock()

	if o.ready == ready {
		return
	}

	o.ready = ready

	state := wire.Unavailable
	if ready {
		state = wire.Connected
	}

	o.emit(&wire.BridgeStatus{State: state})
}

// Run keeps the stream of events open. It returns after ctx has ended, when each turn has
// an end.
func (o *OpenCode) Run(ctx context.Context) {
	defer o.giveUp(errStopped)

	// OpenCode starts beside the bridge, and may take longer.
	trouble := link.NewTrouble(o.say, "not asked yet")
	failures := 0
	last := time.Now()

	for {
		began := time.Now()

		err := o.follow(ctx, func() { trouble.Over("Connected to OpenCode") })
		if ctx.Err() != nil {
			return
		}

		if o.Ready() {
			last = time.Now()

			o.become(false)

			if time.Since(began) >= healthy {
				failures = 0
			}
		}

		if time.Since(last) >= patience {
			o.giveUp(errAway)
		}

		failures++

		// Starting it again does not help then, so this is said also after another trouble.
		kind := "down"
		if errors.Is(err, errPassword) {
			kind = "refused"
		}

		trouble.Begins(kind, "OpenCode is not ready: "+wire.Clip(err.Error(), 120)+". Trying again")

		if backoff.Sleep(ctx, min(backoff.BridgeStream.Delay(failures, 0), slowestStart)) != nil {
			return
		}
	}
}

// follow passes on what happens until the stream ends, and says why it did.
func (o *OpenCode) follow(ctx context.Context, connected func()) error {
	watched, idle := link.WithIdle(ctx, silence)
	defer idle.Stop()

	watched, cancel := context.WithCancel(watched)
	defer cancel()

	response, err := o.api.open(watched, http.MethodGet, "/api/event", nil)
	if err != nil {
		return err
	}
	defer response.Body.Close()

	// OpenCode does not tell again what happened while nobody listened. So the stream is
	// open first, and then the bridge asks.
	if err := o.catchUp(ctx); err != nil {
		return err
	}

	connected()
	o.become(true)

	frames := link.NewFrames(idle.Reader(response.Body))

	for {
		data, err := frames.Next()

		switch {
		case errors.Is(context.Cause(watched), link.ErrSilent):
			return link.ErrSilent
		case err != nil:
			return err //nolint:wrapcheck // it says all there is to say
		}

		if event, ok := loose.Parse([]byte(data)); ok {
			o.heard(ctx, event)
		}

		// A comment comes when nothing happens, so this is asked often enough.
		o.askAboutQuiet(ctx)
	}
}

// giveUp ends every turn that is open.
func (o *OpenCode) giveUp(why error) {
	o.mu.Lock()
	defer o.mu.Unlock()

	for _, of := range o.threads {
		for _, each := range of.open() {
			o.end(of, each, failed(each.Turn, why.Error()))
		}
	}
}

func failed(of wire.Turn, detail string) *wire.TurnFailed {
	return &wire.TurnFailed{Turn: of, Problem: wire.Problem{Code: wire.HarnessError, Detail: wire.Clip(detail, maxDetail)}}
}

// tell sends the start of a turn that a member began, once. The caller holds mu.
func (o *OpenCode) tell(started *turn) {
	if !started.isTold && started.commandID != "" {
		started.isTold = true

		o.emit(&wire.TurnStarted{Turn: started.Turn, CommandID: started.commandID})
	}
}

// end sends the end of a turn, and forgets it. The caller holds mu.
func (o *OpenCode) end(of *thread, over *turn, how wire.Event) {
	o.tell(over)
	of.drop(over)

	// Nobody waits for these any more.
	for id, asked := range o.approvals {
		if asked.sessionID == over.ThreadID && loose.Value(asked.TurnID) == over.TurnID {
			o.settleApproval(id, nil)
		}
	}

	o.emit(how)
}

// thread is the one with this id. The caller holds mu.
func (o *OpenCode) thread(id string) *thread {
	if o.threads[id] == nil {
		o.threads[id] = &thread{}
	}

	return o.threads[id]
}
