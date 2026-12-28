package relay_test

import (
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"

	"github.com/musher-dev/musher-cli/internal/chatbridge/wire"
	"github.com/musher-dev/musher-cli/internal/testutil/bridgetest"
)

func statuses(all ...int) []bridgetest.Answer {
	answers := make([]bridgetest.Answer, 0, len(all))
	for _, status := range all {
		answers = append(answers, bridgetest.Status(status))
	}

	return answers
}

// deliver sends for a while on a clock that only moves when all wait.
func (b *bench) deliver(during time.Duration) {
	go b.Deliver(b.t.Context())

	time.Sleep(during)
	synctest.Wait()
}

func TestRefusedEventsAreSentAgainWithTheirNumbers(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		b := newBench(t, statuses(500, 409, 204)...)
		b.emit(aborted())
		b.deliver(time.Minute)

		// 409: the relay has them already.
		if got := b.posted(); len(got) != 2 || !slices.Equal(got[0], []int{1}) || !slices.Equal(got[1], []int{1}) {
			t.Errorf("sent %v", got)
		}
	})
}

func TestABatchIsHalvedUntilItIsTaken(t *testing.T) {
	t.Parallel()

	b := newBench(t, statuses(413, 204, 413, 204)...)
	for range 100 {
		b.emit(aborted())
	}

	b.Drain(t.Context())

	var (
		sizes []int
		taken []int
	)

	for index, batch := range b.posted() {
		sizes = append(sizes, len(batch))
		if index != 0 && index != 2 {
			taken = append(taken, batch...)
		}
	}

	if want := []int{100, 50, 50, 25, 25}; !slices.Equal(sizes, want) {
		t.Errorf("batches of %v, want %v", sizes, want)
	}

	if len(taken) != 100 || !slices.IsSorted(taken) || taken[0] != 1 || taken[99] != 100 {
		t.Errorf("taken %v", taken)
	}

	for range 101 {
		b.emit(aborted())
	}

	b.Drain(t.Context())

	if got := b.posted(); len(got[5]) != 100 || len(got[6]) != 1 {
		t.Errorf("after the refused ones were through: %d and %d", len(got[5]), len(got[6]))
	}
}

// refusing refuses a batch that has the event with this number.
func refusing(seq string, status int) bridgetest.Answer {
	return func(request *http.Request) (*http.Response, error) {
		var body strings.Builder
		if copied, err := request.GetBody(); err == nil {
			_, _ = io.Copy(&body, copied)
		}

		if strings.Contains(body.String(), `"seq":`+seq+`,`) {
			return bridgetest.Status(status)(request)
		}

		return bridgetest.Status(http.StatusNoContent)(request)
	}
}

func TestOneBadEventLosesNoOther(t *testing.T) {
	t.Parallel()

	for _, status := range []int{400, 413, 422} {
		b := newBench(t, refusing("3", status))
		b.emit(aborted(), aborted(), delta(), aborted(), aborted(), aborted())
		b.Drain(t.Context())

		want := [][]int{{1, 2, 3, 4, 5, 6}, {1, 2, 3}, {1, 2}, {3, 4}, {3}, {4}, {5}, {6}}
		if got := b.posted(); !slices.EqualFunc(got, want, slices.Equal) {
			t.Errorf("%d: sent %v, want %v", status, got, want)
		}

		if said := b.log.String(); !strings.HasPrefix(said, "Event 3 (message.delta): the relay ") || strings.Contains(said, "\n") {
			t.Errorf("%d: logged %q", status, said)
		}

		b.saidNothingPrivate()
	}
}

func TestACommandIsAnsweredWhenItsResultIsRefused(t *testing.T) {
	t.Parallel()

	for status, detail := range map[int]string{
		413: "the agent's answer is too large to send", 422: "Musher cannot read the agent's answer",
	} {
		b := newBench(t, statuses(status, status, 204)...)
		result := answered(&wire.Outcome{Messages: []wire.ThreadMessage{{Role: wire.Assistant, Text: secretText}}})
		b.emit(result, aborted())
		b.Drain(t.Context())

		calls := b.server.Calls()
		if len(calls) != 4 {
			t.Fatalf("%d: sent %v", status, b.posted())
		}

		answer := calls[2].Events(t)[0]
		if answer["seq"] != 1.0 || answer["commandId"] != result.CommandID || answer["ok"] != false ||
			answer["error"].(map[string]any)["detail"] != detail {
			t.Errorf("%d: answered %v", status, answer)
		}

		b.saidNothingPrivate()
	}
}

func TestAFailureThatIsRefusedIsDropped(t *testing.T) {
	t.Parallel()

	b := newBench(t, statuses(422)...)
	b.emit(wire.Failed(uuid.NewString(), wire.NotFound, "x"))
	b.Drain(t.Context())

	if got := b.posted(); len(got) != 1 || !strings.Contains(b.log.String(), "Dropped it") {
		t.Errorf("sent %v, logged %q", got, b.log)
	}
}

func TestEventsWaitLongerAfterEachFailure(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		answers := statuses(500, 503)
		answers = append(answers, func(*http.Request) (*http.Response, error) { return nil, errors.New("no network") })
		answers = append(answers, statuses(502, 502, 502, 502, 502, 502, 204)...)
		// A key that is refused does not make the waits after it longer.
		answers = append(answers, statuses(500, 401, 403, 500, 204)...)

		b := newBench(t, answers...)
		b.emit(aborted())
		b.deliver(10 * time.Minute)

		const second = time.Second

		waits := b.waits()
		wantNear(t, waits, 2*second, 4*second, 8*second, 16*second, 32*second, time.Minute, time.Minute, time.Minute, time.Minute)

		b.emit(aborted())
		time.Sleep(10 * time.Minute)
		wantNear(t, b.waits()[10:], 2*second, time.Minute, time.Minute, 4*second)

		if exact := b.waits()[11:13]; exact[0] != time.Minute || exact[1] != time.Minute {
			t.Errorf("a refused key waits %v", exact)
		}

		b.saidNothingPrivate()

		if said := b.log.String(); strings.Count(said, "Events reach Musher again") != 2 || strings.Count(said, "502") != 1 {
			t.Errorf("logged %q", said)
		}
	})
}

func TestDrainGivesUpAtTheFirstTrouble(t *testing.T) {
	t.Parallel()

	for _, status := range []int{401, 500} {
		b := newBench(t, statuses(status)...)
		b.emit(aborted())
		b.Drain(t.Context())

		if got := b.posted(); len(got) != 1 {
			t.Errorf("%d: sent %v", status, got)
		}
	}
}
