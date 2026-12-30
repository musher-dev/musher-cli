package worksync_test

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/deskwork"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/testutil/desktest"
)

// running is a machine whose sync runs, in a time of its own.
type running struct {
	*machine

	stop  context.CancelFunc
	ended chan error
}

func runs(t *testing.T, musher *desktest.Platform) *running {
	t.Helper()

	ctx, stop := context.WithCancel(t.Context())
	here := &running{machine: newMachine(t, musher), stop: stop, ended: make(chan error, 1)}
	here.start()

	go func() { here.ended <- here.sync.Run(ctx) }()

	// For the first round. It changes the file more than once, and leaves it to others for
	// a moment in between.
	here.wait(time.Second)

	return here
}

func (r *running) wait(howLong time.Duration) {
	time.Sleep(howLong)
	synctest.Wait()
}

func (r *running) ends(code int) {
	r.Helper()

	var failure *clierrors.CLIError

	switch err := <-r.ended; {
	case code == 0 && err != nil:
		r.Errorf("Run() = %v", err)
	case code != 0 && (!clierrors.As(err, &failure) || failure.Code != code):
		r.Errorf("Run() = %v, want exit code %d", err, code)
	}
}

func TestRunSendsAChangeSoon(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		musher := desktest.New(t)
		here := runs(t, musher)

		// Quiet: it asks once a minute.
		before := musher.Count(desktest.Sync)

		here.wait(10 * time.Minute)

		if asked := musher.Count(desktest.Sync) - before; asked != 10 {
			t.Errorf("it asked %d times in ten minutes", asked)
		}

		here.add("One")
		here.wait(5 * time.Second)
		here.wantOpen("One")

		if len(here.said) != 3 {
			t.Errorf("it said %q", here.said)
		}

		here.stop()
		here.ends(0)
	})
}

// TestRunThroughTwoDaysOfTrouble says it once, asks less and less often, and then
// has everything there.
func TestRunThroughTwoDaysOfTrouble(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		musher := desktest.New(t)
		here := runs(t, musher)
		said, asked := len(here.said), musher.Count(desktest.Sync)

		musher.SetFault(func(string, int) desktest.Fault { return desktest.Fault{Status: 503} })

		for range 48 {
			here.add("Offline")
			here.wait(time.Hour)
		}

		if len(here.said) != said+1 {
			t.Errorf("it said %q", here.said[said:])
		}

		if tries := musher.Count(desktest.Sync) - asked; tries < 48*10 || tries > 48*20 {
			t.Errorf("it tried %d times in two days", tries)
		}

		musher.SetFault(nil)

		here.wait(10 * time.Minute)

		if open := musher.Open(); len(open) != 48 || here.unsent() != 0 {
			t.Errorf("Musher has %d items, and %d lines are left", len(open), here.unsent())
		}

		here.stop()
		here.ends(0)
	})
}

func TestRunWaitsAsLongAsItIsAsked(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		musher := desktest.New(t)
		here := runs(t, musher)

		musher.SetFault(func(string, int) desktest.Fault { return desktest.Fault{Status: 429, RetryAfter: 1200} })

		here.wait(2 * time.Minute)

		asked := musher.Count(desktest.Sync)

		here.wait(15 * time.Minute)

		if again := musher.Count(desktest.Sync); again != asked {
			t.Errorf("it asked %d times before it was time", again-asked)
		}

		here.wait(10 * time.Minute)

		if musher.Count(desktest.Sync) == asked {
			t.Error("it never asked again")
		}

		here.stop()
		here.ends(0)
	})
}

// TestRunEndsWhenItsListIsReplaced does not go on asking, and sends nothing more.
func TestRunEndsWhenItsListIsReplaced(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		musher := desktest.New(t)
		here := runs(t, musher)
		musher.ClaimAs(desktest.Other)
		here.wait(time.Minute)
		here.ends(clierrors.ExitSuperseded)
	})
}

// TestRunDoesNotRepeatARefusedItem in a tight loop, or at all.
func TestRunDoesNotRepeatARefusedItem(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		musher := desktest.New(t)
		here := runs(t, musher)
		here.add(desktest.Invalid)
		here.wait(time.Hour)

		withItems := 0

		for _, send := range musher.Sends() {
			if send["workItems"] != nil {
				withItems++
			}
		}

		if withItems != 1 {
			t.Errorf("the item was sent %d times", withItems)
		}

		here.stop()
		here.ends(0)
	})
}

// TestRunStopsInASend leaves nothing half done: the next process finds out what became
// of the send.
func TestRunStopsInASend(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		musher := desktest.New(t)
		here := runs(t, musher)

		musher.SetFault(func(operation string, _ int) desktest.Fault {
			if operation != desktest.Sync {
				return desktest.Fault{}
			}

			return desktest.Fault{Before: here.stop, IsLost: true}
		})

		here.add("One")
		here.wait(5 * time.Second)
		here.ends(0)

		musher.SetFault(nil)

		here.start()
		here.once()
		here.wantOpen("One")

		if lines := musher.Lines(); len(lines) != 1 {
			t.Errorf("Musher has the lines %q", lines)
		}
	})
}

// TestRunStartsWithoutMusher claims once Musher can be reached, and asks once.
func TestRunStartsWithoutMusher(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		musher := desktest.New(t)
		musher.SetFault(func(operation string, count int) desktest.Fault {
			if operation == desktest.Claim && count < 4 || operation == desktest.List && count < 3 {
				return desktest.Fault{Status: 503}
			}

			return desktest.Fault{}
		})

		here := runs(t, musher)
		here.wait(time.Hour)

		if writer := musher.Count(desktest.Claim); writer != 4 || len(here.told) != 1 {
			t.Errorf("it claimed %d times and asked %d", writer, len(here.told))
		}

		here.do(&deskwork.Add{Title: "One"})
		here.wait(5 * time.Second)
		here.wantOpen("One")

		musher.End(client.WriterDeskClosed)
		here.wait(time.Minute)
		here.ends(clierrors.ExitSuperseded)
	})
}
