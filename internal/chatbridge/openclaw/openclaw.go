// Package openclaw drives an OpenClaw agent for the chat bridge, through the gateway that
// OpenClaw has on the loopback address. A thread is an OpenClaw session, and a turn is a
// run.
package openclaw

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"sync"
	"time"

	"github.com/musher-dev/musher-cli/internal/backoff"
	"github.com/musher-dev/musher-cli/internal/chatbridge/link"
	"github.com/musher-dev/musher-cli/internal/chatbridge/loose"
	"github.com/musher-dev/musher-cli/internal/chatbridge/wire"
)

// Name is what the relay calls this harness.
const Name = "openclaw"

const (
	// slowestStart is the longest wait between the tries to find a harness.
	slowestStart = 5 * time.Second
	// healthy is how long a connection lasts that is no part of a failure.
	healthy = 30 * time.Second
)

// errStopped is no failure of the turn.
var errStopped = errors.New("the chat bridge stopped before the turn ended")

// Options say which OpenClaw, and what to do with what it says.
type Options struct {
	// StateDir is OPENCLAW_STATE_DIR.
	StateDir string
	// Password is that of OpenClaw's gateway.
	Password string
	// Version is the bridge's own.
	Version string
	Emit    func(event wire.Event)
	// Say tells the person who reads the log about trouble. It never gets a text of a
	// conversation.
	Say func(line string)
	// Transport is for tests. Nil is a connection of the driver's own.
	Transport http.RoundTripper
}

// OpenClaw is a driver of the chat bridge.
type OpenClaw struct {
	client  *http.Client
	who     credentials
	dir     string
	emit    func(event wire.Event)
	say     func(line string)
	threads *threads

	// turns and completing are for the goroutine that reads the connection.
	turns      turns
	completing sync.WaitGroup

	mu sync.Mutex
	// gateway is nil while there is none.
	gateway   *gateway
	approvals map[string]approval
}

// New makes a driver, and asks OpenClaw nothing yet.
func New(options *Options) *OpenClaw {
	dir := filepath.Join(options.StateDir, "musher-chat-bridge")

	return &OpenClaw{
		client:    newClient(options.Transport),
		who:       credentials{password: options.Password, version: options.Version},
		dir:       dir,
		emit:      options.Emit,
		say:       options.Say,
		threads:   openThreads(filepath.Join(dir, "openclaw-threads.json"), options.Say),
		approvals: map[string]approval{},
	}
}

// Ready reports whether OpenClaw let the bridge in.
func (o *OpenClaw) Ready() bool { return o.current() != nil }

func (o *OpenClaw) current() *gateway {
	o.mu.Lock()
	defer o.mu.Unlock()

	return o.gateway
}

func (o *OpenClaw) become(now *gateway) {
	o.mu.Lock()
	defer o.mu.Unlock()

	o.gateway = now
}

// Run keeps a connection to OpenClaw. It returns after ctx has ended, when each turn has
// an end.
func (o *OpenClaw) Run(ctx context.Context) {
	defer o.completing.Wait()

	kept, err := openDevice(filepath.Join(o.dir, "openclaw-device.json"))
	if err != nil {
		o.say("Cannot keep the key that names this bridge to OpenClaw: " + err.Error())
	}

	o.who.device = kept

	// OpenClaw starts beside the bridge, and takes longer.
	trouble := link.NewTrouble(o.say, "not asked yet")
	failures := 0

	for ctx.Err() == nil {
		began := time.Now()

		opened, err := connect(ctx, o.client, &o.who)
		if err == nil {
			trouble.Over("Connected to OpenClaw")

			err = o.follow(ctx, opened)

			if time.Since(began) >= healthy {
				failures = 0
			}
		}

		if ctx.Err() != nil {
			return
		}

		failures++

		// One trouble can turn into another: a gateway that starts first answers nothing,
		// and then that it is not ready.
		kind := "down"

		var refusal *refused
		if errors.As(err, &refusal) {
			kind = "refused " + refusal.code
		}

		trouble.Begins(kind, "OpenClaw is not ready: "+wire.Clip(err.Error(), 120)+". Trying again")

		if backoff.Sleep(ctx, min(backoff.BridgeStream.Delay(failures, 0), slowestStart)) != nil {
			return
		}
	}
}

// follow passes on what happens until the connection ends, and says why it did.
func (o *OpenClaw) follow(ctx context.Context, opened *gateway) error {
	o.become(opened)
	o.emit(&wire.BridgeStatus{State: wire.Connected})

	err := opened.serve(ctx, func(event string, payload loose.Object) { o.heard(ctx, event, payload) })

	o.become(nil)

	why := err
	if ctx.Err() != nil {
		why = errStopped
	}

	// What happens to them now cannot be known.
	for len(o.turns.open) > 0 {
		turn := o.turns.open[0]
		o.turns.end(turn, true)
		o.emit(&wire.TurnFailed{Turn: turn, Problem: wire.Problem{Code: wire.HarnessError, Detail: wire.Clip(why.Error(), maxDetail)}})
	}

	if ctx.Err() == nil {
		o.emit(&wire.BridgeStatus{State: wire.Unavailable})
	}

	return err
}
