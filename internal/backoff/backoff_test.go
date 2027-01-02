package backoff_test

import (
	"context"
	"errors"
	"math"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/musher-dev/musher-cli/internal/backoff"
)

const (
	ms     = time.Millisecond
	second = time.Second
	minute = time.Minute
)

func always(number float64) func() float64 { return func() float64 { return number } }

// TestPolicies is the one place that says what every policy comes to. A change of
// these numbers is a change of behavior.
func TestPolicies(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		policy backoff.Policy
		tries  int
		// steps are the waits before chance changes them.
		steps []time.Duration
		// low and high are the parts of a step that chance can make of it.
		low, high float64
		// asked is the longest wait that the other side can ask for.
		asked time.Duration
	}{
		"Request": {backoff.Request, 4, []time.Duration{250 * ms, 500 * ms, second, 2 * second, 4 * second, 8 * second, 8 * second}, 0.7, 1.3, minute},
		"Stream": {
			backoff.Stream, 8,
			[]time.Duration{500 * ms, second, 2 * second, 4 * second, 8 * second, 16 * second, 30 * second, 30 * second},
			0, 1, 30 * second,
		},
		"RunnerCall": {backoff.RunnerCall, 6, []time.Duration{second, 2 * second, 4 * second, 8 * second, 16 * second, 16 * second}, 1, 1, 16 * second},
		"RunnerCopy": {backoff.RunnerCopy, 3, []time.Duration{2 * second, 4 * second, 8 * second, 8 * second}, 1, 1, 8 * second},
		"Unanswered": {backoff.Unanswered, 0, []time.Duration{30 * second, minute, 2 * minute, 4 * minute, 5 * minute, 5 * minute}, 0.7, 1.3, time.Hour},
		"Refused": {
			backoff.Refused, 0,
			[]time.Duration{minute, 2 * minute, 4 * minute, 8 * minute, 16 * minute, 32 * minute, time.Hour, time.Hour},
			0.7, 1.3, time.Hour,
		},
		"BridgeStream": {
			backoff.BridgeStream, 0,
			[]time.Duration{500 * ms, second, 2 * second, 4 * second, 8 * second, 16 * second, 30 * second, 30 * second},
			0.8, 1.2, 30 * second,
		},
		"BridgeRefused": {
			backoff.BridgeRefused, 0,
			[]time.Duration{
				500 * ms, second, 2 * second, 4 * second, 8 * second, 16 * second, 32 * second, 64 * second, 128 * second,
				256 * second, 5 * minute, 5 * minute,
			},
			0.8, 1.2, 5 * minute,
		},
		"BridgeStarting": {backoff.BridgeStarting, 0, []time.Duration{500 * ms, 500 * ms}, 1, 1, 500 * ms},
		"BridgeEvents": {
			backoff.BridgeEvents, 0,
			[]time.Duration{2 * second, 4 * second, 8 * second, 16 * second, 32 * second, minute, minute},
			0.8, 1.2, minute,
		},
		"FileInUse": {backoff.FileInUse, 14, []time.Duration{50 * ms, 100 * ms, 200 * ms, 400 * ms, 500 * ms, 500 * ms}, 1, 1, 500 * ms},
	} {
		if test.policy.Tries != test.tries {
			t.Errorf("%s: %d tries, want %d", name, test.policy.Tries, test.tries)
		}

		longest := test.steps[len(test.steps)-1]

		// Near is the one spread that may pass the longest step.
		most := longest
		if test.policy.Spread == backoff.Near {
			most = time.Duration(float64(longest) * test.high)
		}

		for index, step := range test.steps {
			for random, factor := range map[float64]float64{0: test.low, 0.5: (test.low + test.high) / 2, 1: test.high} {
				want := min(time.Duration(math.Round(float64(step)*factor)), most)
				if got := test.policy.DelayWith(always(random), index+1, 0); got != want {
					t.Errorf("%s: wait %d with chance %v = %s, want %s", name, index+1, random, got, want)
				}
			}
		}

		for _, failures := range []int{1000, math.MaxInt} {
			if got := test.policy.DelayWith(always(0.5), failures, 0); got > longest || got < longest/2 {
				t.Errorf("%s: wait %d = %s, want about %s", name, failures, got, longest)
			}
		}

		// What the other side asks for is not spread to earlier.
		if got := test.policy.Delay(1, test.asked); got != test.asked || test.policy.TooLong(test.asked) {
			t.Errorf("%s: asked for %s, waits %s", name, test.asked, got)
		}

		if got := test.policy.Delay(1, 24*time.Hour); got != test.asked || !test.policy.TooLong(test.asked+1) {
			t.Errorf("%s: asked for a day, waits %s, want %s", name, got, test.asked)
		}
	}
}

func TestDelayAtTheEdges(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		policy   backoff.Policy
		failures int
		want     time.Duration
	}{
		"no failure waits as after one": {backoff.RunnerCall, 0, second},
		"a zero policy":                 {backoff.Policy{}, math.MaxInt, 0},
		"a base above the longest":      {backoff.Policy{Base: minute, Max: second}, 1, second},
		"no overflow":                   {backoff.Policy{Base: 1, Max: math.MaxInt64}, 1000, math.MaxInt64},
	} {
		if got := test.policy.Delay(test.failures, 0); got != test.want {
			t.Errorf("%s: %s, want %s", name, got, test.want)
		}
	}
}

func TestDelayVaries(t *testing.T) {
	t.Parallel()

	waits := make([]time.Duration, 50)
	for index := range waits {
		waits[index] = backoff.Request.Delay(1, 0)
	}

	if slices.Min(waits) == slices.Max(waits) {
		t.Errorf("50 waits are all %s", waits[0])
	}

	if slices.Min(waits) < 175*ms || slices.Max(waits) > 325*ms {
		t.Errorf("waits from %s to %s, want 30%% around 250ms", slices.Min(waits), slices.Max(waits))
	}
}

func TestSleep(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		started := time.Now()

		if err := backoff.Sleep(t.Context(), minute); err != nil || time.Since(started) != minute {
			t.Errorf("slept %s, %v", time.Since(started), err)
		}

		ending, cancel := context.WithTimeout(t.Context(), second)
		defer cancel()

		if err := backoff.Sleep(ending, time.Hour); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("error = %v, want the deadline", err)
		}

		if err := backoff.Sleep(ending, 0); err != nil {
			t.Errorf("no wait: %v", err)
		}
	})
}
