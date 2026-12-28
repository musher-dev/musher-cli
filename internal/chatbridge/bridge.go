// Package chatbridge lets members chat with an agent that is hosted on Musher. It runs
// beside the agent's harness, takes commands from Musher's relay, has a driver carry
// them out, and sends back what happens.
//
// It is an API client of its own, with a key of its own. It never reaches a person's
// credential or the public API, and it opens no port.
package chatbridge

import (
	"context"
	"sync"
	"time"

	"github.com/musher-dev/musher-cli/internal/chatbridge/relay"
	"github.com/musher-dev/musher-cli/internal/chatbridge/wire"
)

// A container that is stopped is killed after ten seconds, so the two together stay
// below that.
const (
	// finishing is how long commands that already run may take when the bridge stops.
	finishing = 3 * time.Second
	// draining is how long the last events may take.
	draining = 4 * time.Second
)

// Run passes commands and events on until ctx ends, or until the relay says that chat
// is off for this agent. Then it ends the turns that it follows, so that no member
// waits for them, and sends what is left.
func Run(ctx context.Context, link *relay.Relay, driver Driver) {
	// What runs may go on for a while after ctx has ended.
	lasting := context.WithoutCancel(ctx)

	working, stopWorking := context.WithCancel(lasting)
	defer stopWorking()

	sending, stopSending := context.WithCancel(lasting)
	defer stopSending()

	var driving, delivering, commands sync.WaitGroup

	driving.Go(func() { driver.Run(working) })
	delivering.Go(func() { link.Deliver(sending) })

	ids := newWindow()

	link.Commands(ctx, &relay.Handlers{
		Connected: func() { link.Emit(status(driver)) },
		Command: func(command *wire.Command) {
			// The order of the commands decides which is the first with its id.
			entry, first := ids.take(command)

			commands.Go(func() { link.Emit(answer(working, driver, ids, command, entry, first)) })
		},
	})

	within(lasting, finishing, &commands)
	stopWorking()
	commands.Wait()
	driving.Wait()

	stopSending()
	delivering.Wait()

	last, cancel := context.WithTimeout(lasting, draining)
	defer cancel()

	link.Drain(last)
}

func status(driver Driver) *wire.BridgeStatus {
	if driver.Ready() {
		return &wire.BridgeStatus{State: wire.Connected}
	}

	return &wire.BridgeStatus{State: wire.Unavailable}
}

// answer is the result of a command: its own when it is the first with its id, and
// else the first one's.
func answer(ctx context.Context, driver Driver, ids *window, command *wire.Command, entry *held, first bool) *wire.CommandResult {
	if entry == nil {
		return wire.Failed(command.ID, wire.CommandReused, "this commandId was used for another command")
	}

	if first {
		ids.finish(entry, dispatch(ctx, driver, command))
	}

	<-entry.done

	return entry.result
}

// within waits for a group, and for no longer than limit.
func within(ctx context.Context, limit time.Duration, group *sync.WaitGroup) {
	ctx, cancel := context.WithTimeout(ctx, limit)

	go func() {
		group.Wait()
		cancel()
	}()

	<-ctx.Done()
}
