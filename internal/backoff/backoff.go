// Package backoff says how long to wait before something that failed is tried
// again. Every such policy of this program is in policies.go, so that two of them
// differ only where somebody meant it.
//
// It does not decide what is worth trying again, and it runs no loop. A wait for
// something that did not fail, such as a poll or a lock, is none of its business.
package backoff

import (
	"context"
	"math"
	"math/rand/v2"
	"time"
)

// Spread is how chance changes a wait, so that many clients that failed together
// do not all come back together.
type Spread int

const (
	// Exact leaves the wait as it is.
	Exact Spread = iota
	// Around moves the wait by up to 30% either way, and never above Max.
	Around
	// Below takes any part of the wait, from nothing to all of it. It is what is
	// often called full jitter.
	Below
	// Near moves the wait by up to 20% either way, also when it is Max already, so that
	// clients that have waited long stay spread.
	Near
)

// The most that Around and Near move a wait, as a part of it.
const (
	around = 0.3
	near   = 0.2
)

// Policy is how often to try, and how long to wait between. The zero value never
// waits.
type Policy struct {
	// Tries is how many there are, with the first. 0 is for a caller that goes on
	// until it is stopped.
	Tries int
	// Base is the wait after the first failure. Each one after it is twice as long.
	Base time.Duration
	// Max is the longest wait of the policy's own, before Near moves it.
	Max time.Duration
	// MaxAsked is the longest wait that the other side can ask for, as with
	// Retry-After, where that is more than Max.
	MaxAsked time.Duration
	// Spread is how chance changes the wait.
	Spread Spread
}

// Delay is how long to wait after a number of failures in a row, the first being
// 1. A positive asked is what the other side asked for, as with Retry-After. It
// is taken in place of the policy's own wait, and chance does not change it. What is
// TooLong is cut, for a caller that goes on all the same.
func (p Policy) Delay(failures int, asked time.Duration) time.Duration {
	return p.DelayWith(Random, failures, asked)
}

// DelayWith is Delay with a chance of the caller's own, a number in [0,1).
func (p Policy) DelayWith(random func() float64, failures int, asked time.Duration) time.Duration {
	if asked > 0 {
		return min(asked, p.longestAsked())
	}

	wait := min(p.Base, p.Max)

	for range failures - 1 {
		if wait <= 0 {
			return 0
		}

		if wait > p.Max/2 {
			wait = p.Max

			break
		}

		wait *= 2
	}

	switch p.Spread {
	case Around:
		return min(moved(wait, around, random()), p.Max)
	case Near:
		return moved(wait, near, random())
	case Below:
		return time.Duration(float64(wait) * random())
	default:
		return wait
	}
}

// moved is a wait that chance, a number in [0,1), moves by up to a part of it.
func moved(wait time.Duration, part, chance float64) time.Duration {
	return time.Duration(math.Round(float64(wait) * (1 + part*(2*chance-1))))
}

// TooLong reports whether the other side asked for more than the policy waits. Who
// must not come back earlier than asked does not try again then.
func (p Policy) TooLong(asked time.Duration) bool { return asked > p.longestAsked() }

func (p Policy) longestAsked() time.Duration { return max(p.Max, p.MaxAsked) }

// Random is a number in [0,1). It only spreads waits, and is no secret.
func Random() float64 {
	return rand.Float64() //nolint:gosec // G404: weak randomness is fine for spreading waits
}

// Sleep waits, and returns the error of ctx when that ends first. A caller keeps
// it in a field, where a test puts one that does not wait.
func Sleep(ctx context.Context, wait time.Duration) error {
	if wait <= 0 {
		return nil
	}

	timer := time.NewTimer(wait)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err() //nolint:wrapcheck // returned as it is, so that a caller can tell a deadline
	case <-timer.C:
		return nil
	}
}
