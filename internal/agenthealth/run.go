package agenthealth

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/service"
)

const (
	// The platform says when it wants the next report, and is held to these.
	shortestInterval = 15 * time.Second
	longestInterval  = time.Hour
	usualInterval    = time.Minute
)

// How the attempts are spread while there is trouble. A refusal can be a moment's,
// from a platform that is being deployed, and an agent that is well must not go
// silent for that. One that lasts waits for a person, so asking often is no use.
var (
	unanswered = client.BackoffPolicy{Base: 30 * time.Second, Max: 5 * time.Minute, Jitter: 0.3}
	refused    = client.BackoffPolicy{Base: time.Minute, Max: time.Hour, Jitter: 0.3}
)

// Send delivers one report. It is the only call this package can make.
type Send func(ctx context.Context, report *client.AgentHealthReport) (*client.AgentHealthReceipt, error)

// Run reports until ctx ends, which is no error. No failure ends it but one: when a
// reporter that started later has taken over, Run returns the error of send. Any
// other trouble is said once through say, when it begins, and tried again.
func Run(ctx context.Context, monitor *Monitor, send Send, say func(line string)) error {
	var (
		// trouble is what was last said to be wrong, and empty while all is well.
		trouble  string
		failures = service.Retry{Floor: shortestInterval}
		isFirst  = true
	)

	for {
		report := monitor.Read(ctx)
		if ctx.Err() != nil {
			return nil //nolint:nilerr // being told to stop is how it ends
		}

		receipt, err := send(ctx, report)
		if ctx.Err() != nil {
			return nil //nolint:nilerr // being told to stop is how it ends
		}

		before, code, schedule := trouble, codeOf(err), &unanswered
		wait := interval(receipt)

		switch {
		case err == nil:
			trouble = ""

			failures.Reset()

			if isFirst || before != trouble {
				say("Musher took the report. The next one is in " + wait.String())
			}

			isFirst = false
		case code == clierrors.ExitSuperseded:
			return err
		default:
			trouble = "not answered"
			if slices.Contains(refusals, code) {
				trouble, schedule = "refused with "+strconv.Itoa(code), &refused
			}

			wait = failures.Next(schedule, retryAfter(err))
			if before != trouble {
				say(describe(err) + ". Trying again, at most " + schedule.Max.String() + " apart")
			}
		}

		if !service.Sleep(ctx, wait) {
			return nil
		}
	}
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
	var cliErr *clierrors.CLIError
	if clierrors.As(err, &cliErr) && cliErr.Hint != "" {
		return strings.TrimRight(err.Error(), ".") + ". " + cliErr.Hint
	}

	return strings.TrimRight(err.Error(), ".")
}

// interval is when the platform wants the next report.
func interval(receipt *client.AgentHealthReceipt) time.Duration {
	if receipt == nil || receipt.NextReportAfterSeconds == 0 {
		return usualInterval
	}

	wanted := min(receipt.NextReportAfterSeconds, int(longestInterval/time.Second))

	return max(time.Duration(wanted)*time.Second, shortestInterval)
}

// retryAfter is how long the platform asked to be left alone, or 0.
func retryAfter(err error) time.Duration {
	var statusErr *client.HTTPStatusError
	if errors.As(err, &statusErr) {
		return statusErr.RetryAfter
	}

	return 0
}
