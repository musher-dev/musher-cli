package agenthealth

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/musher-dev/musher-cli/internal/backoff"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/healthreport"
	"github.com/musher-dev/musher-cli/internal/service"
)

const (
	// The platform says when it wants the next report, and is held to these.
	shortestInterval = 15 * time.Second
	longestInterval  = time.Hour
	usualInterval    = time.Minute
)

// Send delivers one report. It is the only call this package can make.
type Send func(ctx context.Context, report *healthreport.AgentHealthReport) (*healthreport.AgentHealthReceipt, error)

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

		before, code, schedule := trouble, codeOf(err), backoff.Unanswered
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
				trouble, schedule = "refused with "+strconv.Itoa(code), backoff.Refused
			}

			wait = failures.Next(schedule, retryAfter(err))
			if before != trouble {
				say(Describe(err) + ". Trying again, at most " + max(schedule.Max, wait).String() + " apart")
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

// Describe is an error on one line, with what to do about it.
func Describe(err error) string {
	var cliErr *clierrors.CLIError
	if clierrors.As(err, &cliErr) && cliErr.Hint != "" {
		return strings.TrimRight(err.Error(), ".") + ". " + cliErr.Hint
	}

	return strings.TrimRight(err.Error(), ".")
}

// interval is when the platform wants the next report.
func interval(receipt *healthreport.AgentHealthReceipt) time.Duration {
	if receipt == nil || receipt.NextReportAfterSeconds == 0 {
		return usualInterval
	}

	wanted := min(receipt.NextReportAfterSeconds, int(longestInterval/time.Second))

	return max(time.Duration(wanted)*time.Second, shortestInterval)
}

// retryAfter is how long the platform asked to be left alone, or 0.
func retryAfter(err error) time.Duration {
	var asked interface{ AskedToWait() time.Duration }
	if errors.As(err, &asked) {
		return asked.AskedToWait()
	}

	return 0
}
