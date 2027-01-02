package agenthealth

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/healthreport"
)

// reply is what the platform says to one report.
type reply struct {
	receipt *healthreport.AgentHealthReceipt
	err     error
}

func taken(next int) reply {
	return reply{receipt: &healthreport.AgentHealthReceipt{NextReportAfterSeconds: next}}
}

func failed(code int, message string) reply { return reply{err: clierrors.New(code, message)} }

func busy(after time.Duration) reply {
	return reply{err: clierrors.Wrap(clierrors.ExitRateLimited, "Too many", &client.HTTPStatusError{Status: 429, RetryAfter: after})}
}

// runWith answers one report after another and stops when there is no more to say.
// It returns how long Run waited after each, and what it said.
func runWith(t *testing.T, replies ...reply) (waits []time.Duration, lines []string, err error) {
	t.Helper()

	synctest.Test(t, func(t *testing.T) {
		ctx, stop := context.WithCancel(t.Context())
		defer stop()

		var last time.Time

		send := func(context.Context, *healthreport.AgentHealthReport) (*healthreport.AgentHealthReceipt, error) {
			if !last.IsZero() {
				waits = append(waits, time.Since(last))
			}

			last = time.Now()

			if len(replies) == 0 {
				stop()

				return nil, ctx.Err()
			}

			next := replies[0]
			replies = replies[1:]

			return next.receipt, next.err
		}

		err = Run(ctx, testMonitor(t, workingWell(), ""), send, func(line string) { lines = append(lines, line) })
	})

	return waits, lines, err
}

func TestRunKeepsTheIntervalItIsGiven(t *testing.T) {
	t.Parallel()

	waits, lines, err := runWith(t, taken(60), taken(1), taken(90), taken(86400), taken(-5), taken(0), reply{})

	want := []time.Duration{
		time.Minute, 15 * time.Second, 90 * time.Second, time.Hour, 15 * time.Second, time.Minute, time.Minute,
	}
	if !slices.Equal(waits, want) || err != nil {
		t.Errorf("waits = %v, %v, want %v", waits, err, want)
	}

	if len(lines) != 1 || !strings.Contains(lines[0], "The next one is in 1m0s") {
		t.Errorf("lines = %q", lines)
	}
}

func TestRunGoesOnWhileNobodyAnswers(t *testing.T) {
	t.Parallel()

	down := failed(clierrors.ExitNetwork, "Musher did not take the report")

	waits, lines, err := runWith(t, taken(60), down, down, down, down, down, down, busy(100*time.Second), busy(time.Hour), busy(time.Second), taken(60))
	if err != nil {
		t.Fatal(err)
	}

	checkWaits(t, waits[:7], 5*time.Minute,
		time.Minute, 30*time.Second, time.Minute, 2*time.Minute, 4*time.Minute, 5*time.Minute, 5*time.Minute)

	if want := []time.Duration{100 * time.Second, time.Hour, 15 * time.Second, time.Minute}; !slices.Equal(waits[7:], want) {
		t.Errorf("waits = %v, want %v", waits[7:], want)
	}

	// When it began, and when it was over.
	if len(lines) != 3 || !strings.Contains(lines[1], "at most 5m0s apart") || !strings.Contains(lines[2], "took the report") {
		t.Errorf("lines = %q", lines)
	}
}

// checkWaits holds each wait to a schedule, which jitter can shorten by 0.3 of it
// or lengthen by as much, up to most.
func checkWaits(t *testing.T, waits []time.Duration, most time.Duration, schedule ...time.Duration) {
	t.Helper()

	if len(waits) != len(schedule) {
		t.Fatalf("waits = %v, want %d of them", waits, len(schedule))
	}

	for index, around := range schedule {
		if got := waits[index]; got < around*7/10 || got > min(around*13/10, most) {
			t.Errorf("wait %d = %s, want about %s", index, got, around)
		}
	}
}

// TestRunWaitsAsLongAsItIsAsked: up to an hour, whatever the kind of trouble, and
// what it says of the time between tries is true.
func TestRunWaitsAsLongAsItIsAsked(t *testing.T) {
	t.Parallel()

	for name, code := range map[string]int{"unanswered": clierrors.ExitRateLimited, "refused": clierrors.ExitPermission} {
		for asked, want := range map[time.Duration]time.Duration{
			7 * time.Minute: 7 * time.Minute, time.Hour: time.Hour, 2 * time.Hour: time.Hour,
		} {
			failure := clierrors.Wrap(code, "No", &client.HTTPStatusError{Status: 429, RetryAfter: asked})

			waits, lines, err := runWith(t, reply{err: failure})
			if err != nil || !slices.Equal(waits, []time.Duration{want}) {
				t.Errorf("%s, asked for %s: waits = %v, %v", name, asked, waits, err)
			}

			// A refusal is up to an hour apart anyway.
			most := map[int]time.Duration{clierrors.ExitRateLimited: want, clierrors.ExitPermission: time.Hour}[code]
			if len(lines) != 1 || !strings.Contains(lines[0], "at most "+most.String()+" apart") {
				t.Errorf("%s, asked for %s: lines = %q", name, asked, lines)
			}
		}
	}
}

// TestRunTriesARefusalAgainSoon: a platform that is being deployed can refuse once,
// and Musher tells an agent's sponsor after ten minutes of silence.
func TestRunTriesARefusalAgainSoon(t *testing.T) {
	t.Parallel()

	refusal := reply{err: clierrors.New(clierrors.ExitPermission, "Musher did not take the report").WithHint("Use the agent's key")}

	waits, lines, err := runWith(t, append(slices.Repeat([]reply{refusal}, 9), taken(60), refusal, refusal)...)
	if err != nil {
		t.Fatal(err)
	}

	const minute = time.Minute

	checkWaits(t, waits, time.Hour,
		minute, 2*minute, 4*minute, 8*minute, 16*minute, 32*minute, 60*minute, 60*minute, 60*minute, // it grows to an hour and stays
		minute,           // it was taken, and the next is due as usual
		minute, 2*minute, // which began it anew
	)

	want := []string{
		"Musher did not take the report. Use the agent's key. Trying again, at most 1h0m0s apart",
		"Musher took the report. The next one is in 1m0s",
	}
	if want = append(want, want[0]); !slices.Equal(lines, want) {
		t.Errorf("lines = %q", lines)
	}
}

// TestRunTellsRefusalsAndSilenceApart: each has a schedule of its own, which the
// other starts anew, and one refusal after another goes on with the same.
func TestRunTellsRefusalsAndSilenceApart(t *testing.T) {
	t.Parallel()

	forbidden, notFound := failed(clierrors.ExitPermission, "No"), failed(clierrors.ExitNotFound, "Not offered")
	down := failed(clierrors.ExitNetwork, "Down")

	waits, lines, err := runWith(t, forbidden, notFound, notFound, down, down, forbidden)
	if err != nil {
		t.Fatal(err)
	}

	checkWaits(t, waits, time.Hour, time.Minute, 2*time.Minute, 4*time.Minute, 30*time.Second, time.Minute, time.Minute)

	if len(lines) != 4 || !strings.HasPrefix(lines[2], "Down. Trying again, at most 5m0s") {
		t.Errorf("lines = %q", lines)
	}
}

// TestRunTellsTheTwoConflictsApart: an agent that runs on Musher is a refusal like
// any other, and only a later reporter ends this one.
func TestRunTellsTheTwoConflictsApart(t *testing.T) {
	t.Parallel()

	conflict := failed(clierrors.ExitConflict, "Musher did not take the report: the agent runs on Musher")

	waits, lines, err := runWith(t, conflict, conflict, conflict)
	if err != nil || len(lines) != 1 {
		t.Errorf("a conflict: lines = %q, %v", lines, err)
	}

	checkWaits(t, waits, time.Hour, time.Minute, 2*time.Minute, 4*time.Minute)

	waits, lines, err = runWith(t, taken(60), failed(clierrors.ExitSuperseded, "Another reporter"), taken(60))
	if codeOf(err) != clierrors.ExitSuperseded || len(waits) != 1 || len(lines) != 1 {
		t.Errorf("superseded: waits = %v, lines = %q, %v", waits, lines, err)
	}
}

// TestRunKeepsOnThroughEveryError: only the one error that says so ends it.
func TestRunKeepsOnThroughEveryError(t *testing.T) {
	t.Parallel()

	for code := range 64 {
		_, _, err := runWith(t, failed(code, "x"))

		if ends := err != nil; ends != (code == clierrors.ExitSuperseded) {
			t.Errorf("exit code %d: %v", code, err)
		}
	}

	if _, _, err := runWith(t, reply{err: errors.New("anything else")}); err != nil {
		t.Errorf("error = %v", err)
	}
}

func TestRunStopsWhenToldTo(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		ctx, stop := context.WithTimeout(t.Context(), 90*time.Second)
		defer stop()

		sent := 0
		send := func(context.Context, *healthreport.AgentHealthReport) (*healthreport.AgentHealthReceipt, error) {
			sent++

			return taken(60).receipt, nil
		}

		if err := Run(ctx, testMonitor(t, workingWell(), ""), send, func(string) {}); err != nil || sent != 2 {
			t.Errorf("sent %d, %v", sent, err)
		}

		// What was read while it was being stopped is not sent.
		if err := Run(ctx, testMonitor(t, workingWell(), ""), send, func(string) {}); err != nil || sent != 2 {
			t.Errorf("sent %d, %v", sent, err)
		}
	})
}
