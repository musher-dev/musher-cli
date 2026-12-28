// Package service is what the commands that run until they are stopped have in
// common: how they are told to stop, and how they go on through trouble.
//
// It prints nothing, reads no configuration and knows no exit code. A command
// decides what an end means and what to say about it. It installs nothing and starts
// nothing again either: that is for the supervisor of the machine a service runs on.
package service

import (
	"context"
	"os"
	"os/signal"
	"syscall"
	"time"
)

// Context ends when parent does, or when the process is told to stop: with Ctrl-C by
// a person, or with SIGTERM by a supervisor. The caller calls stop when it is done.
func Context(parent context.Context) (ctx context.Context, stop context.CancelFunc) {
	return signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM)
}

// Schedule says how long to wait after a number of failures in a row, the first
// being 1. A positive retryAfter is what the other side asked for.
type Schedule interface {
	Delay(failures int, retryAfter time.Duration) time.Duration
}

// Retry counts the failures in a row that one schedule spreads. Its zero value is
// ready to use.
type Retry struct {
	// Floor is the shortest wait, whatever the schedule says.
	Floor time.Duration

	schedule Schedule
	failures int
}

// Next adds a failure, and answers how long to wait after it. Another schedule than
// the last one means another kind of trouble, and starts the count again.
func (r *Retry) Next(schedule Schedule, retryAfter time.Duration) time.Duration {
	if r.schedule != schedule {
		r.schedule, r.failures = schedule, 0
	}

	r.failures++

	return max(schedule.Delay(r.failures, retryAfter), r.Floor)
}

// Reset forgets the failures, because something worked.
func (r *Retry) Reset() { r.schedule, r.failures = nil, 0 }

// Sleep waits, and reports whether ctx is still good after it.
func Sleep(ctx context.Context, wait time.Duration) bool {
	timer := time.NewTimer(wait)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
