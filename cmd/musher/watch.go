package main

import (
	"context"
	"os"
	"os/signal"
	"sync"
	"time"

	"github.com/musher-dev/musher-cli/internal/output"
)

// What deploy and the deployment commands share about following a deployment: how its
// failure is written, and what Ctrl-C does.

// deployErrorPayload is the machine-readable form of a deployment failure.
type deployErrorPayload struct {
	Code        string `json:"code"`
	Title       string `json:"title"`
	Detail      string `json:"detail"`
	Remediation string `json:"remediation"`
	Origin      string `json:"origin"`
	IsRetryable bool   `json:"isRetryable"`
	CanRetry    bool   `json:"canRetry"`
}

// doubleInterruptWindow is how quickly a second Ctrl-C means "stop pretending
// to be graceful".
const doubleInterruptWindow = 2 * time.Second

// deployInterrupt turns Ctrl-C into a detach instead of a cancellation.
//
// A deployment is server-side work: canceling the CLI does not and must not
// cancel it. The first interrupt therefore stops watching and says so; only a
// second, deliberate one within a couple of seconds gives up on the process
// itself.
type deployInterrupt struct {
	mu    sync.Mutex
	first time.Time
	hard  bool
	// building is set while the deploy builds its image. A build is local
	// work, so an interrupt then cancels it instead of detaching.
	building bool
}

// setBuilding records whether a local build is running.
func (d *deployInterrupt) setBuilding(building bool) {
	d.mu.Lock()
	defer d.mu.Unlock()

	d.building = building
}

// cancelBuild reports whether a build was running, and if so turns the
// interrupt into an abort.
func (d *deployInterrupt) cancelBuild() bool {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.building {
		d.hard = true
	}

	return d.building
}

// record notes an interrupt and reports whether it was the deliberate second.
func (d *deployInterrupt) record(now time.Time) bool {
	d.mu.Lock()
	defer d.mu.Unlock()

	if !d.first.IsZero() && now.Sub(d.first) <= doubleInterruptWindow {
		d.hard = true

		return true
	}

	d.first = now

	return false
}

// interrupted reports whether the watch was detached by a first interrupt.
func (d *deployInterrupt) interrupted() bool {
	d.mu.Lock()
	defer d.mu.Unlock()

	return !d.first.IsZero() && !d.hard
}

// aborted reports whether a second interrupt asked the process to give up.
func (d *deployInterrupt) aborted() bool {
	d.mu.Lock()
	defer d.mu.Unlock()

	return d.hard
}

// watchWithInterrupt derives a watch context that a SIGINT detaches from.
func watchWithInterrupt(
	ctx context.Context,
	out *output.Writer,
	name string,
) (context.Context, *deployInterrupt, func()) {
	guard := &deployInterrupt{}
	watchCtx, cancel := context.WithCancel(ctx)

	signals := make(chan os.Signal, 2)
	signal.Notify(signals, os.Interrupt)

	done := make(chan struct{})

	go func() {
		for {
			select {
			case <-done:
				return
			case <-signals:
				if guard.cancelBuild() {
					out.Errorln()
					out.Warning("Build canceled. Nothing was deployed.")
					signal.Stop(signals)
					cancel()

					return
				}

				if guard.record(time.Now()) {
					// Hand SIGINT back to the runtime so a third one always
					// terminates, even if the watch is wedged.
					signal.Stop(signals)
					cancel()

					return
				}

				renderDetachNotice(out, name)
				cancel()
			}
		}
	}()

	var once sync.Once

	return watchCtx, guard, func() {
		once.Do(func() {
			signal.Stop(signals)
			close(done)
			cancel()
		})
	}
}

// renderDetachNotice explains, on stderr, that the deployment outlives the CLI.
func renderDetachNotice(out *output.Writer, name string) {
	out.Errorln()
	out.Warning("Stopped watching. The deployment is still running.")
	out.Muted("  Follow it:  musher status %s --watch", name)
	out.Muted("  Read logs:  musher logs %s --follow", name)
}
