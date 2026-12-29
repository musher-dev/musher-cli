package worksync

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/musher-dev/musher-cli/internal/backoff"
	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/service"
)

const (
	// lookInterval is how soon a change of the list is noticed. Looking reads a file
	// on this machine.
	lookInterval = 5 * time.Second
	// askInterval is how often Musher is asked while nothing changes here. The time
	// people see as "last synced" is then never much older.
	askInterval = time.Minute
	// shortestWait is between two tries, whatever went wrong.
	shortestWait = 5 * time.Second
)

// Run syncs until ctx ends, which is no error. It ends by itself only when trying
// again is no use: somebody else keeps the worklist, or a person has to decide. Any
// other trouble is said once, when it begins, and tried again.
func (s *Syncer) Run(ctx context.Context) error {
	var (
		// trouble is what was last said to be wrong, and empty while all is well.
		trouble  string
		failures = service.Retry{Floor: shortestWait}
		isFirst  = true
	)

	for {
		outcome, err := s.Once(ctx)

		switch {
		case ctx.Err() != nil:
			return nil //nolint:nilerr // being told to stop is how it ends
		case isFinal(err):
			return err
		case err == nil:
			if isFirst || trouble != "" || outcome.Lines > 0 || outcome.TakenIn > 0 {
				s.options.Say(outcome.String())
			}

			trouble, isFirst = "", false

			failures.Reset()

			if !s.untilChanged(ctx) {
				return nil
			}

			continue
		}

		now, schedule := "not answered", backoff.Unanswered
		if code := codeOf(err); slices.Contains(refusals, code) {
			now, schedule = "refused with "+strconv.Itoa(code), backoff.Refused
		}

		wait := failures.Next(schedule, retryAfter(err))
		if now != trouble {
			s.options.Say(describe(err) + ". Trying again, at most " + max(schedule.Max, wait).String() + " apart")
		}

		trouble = now

		if !service.Sleep(ctx, wait) {
			return nil
		}
	}
}

// untilChanged waits until the list has something to send, or it is time to ask
// Musher again. It reports whether ctx is still good.
func (s *Syncer) untilChanged(ctx context.Context) bool {
	for waited := time.Duration(0); waited < askInterval; waited += lookInterval {
		if !service.Sleep(ctx, lookInterval) {
			return false
		}

		// Trouble with the file is said by the next round, which meets it too.
		if state, err := s.list.CopyState(ctx, s.place.Handle); err != nil || state.Unsent > 0 {
			break
		}
	}

	return ctx.Err() == nil
}

// refusals are the exit codes of answers that say no, where a person usually has to
// change something first.
var refusals = []int{
	clierrors.ExitAuth, clierrors.ExitConfig, clierrors.ExitPermission, clierrors.ExitConflict,
	clierrors.ExitInvalidSpec, clierrors.ExitEntitlement, clierrors.ExitNotFound,
}

func codeOf(err error) int {
	var cliErr *clierrors.CLIError
	if clierrors.As(err, &cliErr) {
		return cliErr.Code
	}

	return clierrors.ExitGeneral
}

// describe is an error on one line, with what to do about it.
func describe(err error) string {
	text := strings.TrimRight(err.Error(), ".")

	var cliErr *clierrors.CLIError
	if clierrors.As(err, &cliErr) && cliErr.Hint != "" {
		text += ". " + strings.TrimRight(cliErr.Hint, ".")
	}

	return text
}

// retryAfter is how long Musher asked to be left alone, or 0.
func retryAfter(err error) time.Duration {
	var statusErr *client.HTTPStatusError
	if errors.As(err, &statusErr) {
		return statusErr.RetryAfter
	}

	return 0
}
