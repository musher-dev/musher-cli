package relay_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"

	"github.com/musher-dev/musher-cli/internal/chatbridge/relay"
	"github.com/musher-dev/musher-cli/internal/chatbridge/wire"
	"github.com/musher-dev/musher-cli/internal/testutil/bridgetest"
)

func frame(id string, kind wire.CommandType) string {
	return fmt.Sprintf("data: {\"commandId\":%q,\"type\":%q}\n\n", id, kind)
}

// read reads commands until the relay ends it.
func (b *bench) read() (got []string, connected int) {
	b.Commands(b.t.Context(), &relay.Handlers{
		Connected: func() { connected++ },
		Command:   func(command *wire.Command) { got = append(got, command.ID+" "+string(command.Type)) },
	})

	return got, connected
}

func TestCommandsAreReadUntilChatIsOff(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		first, second := uuid.NewString(), uuid.NewString()
		b := newBench(t, bridgetest.Text(": keepalive\r\n\r\n"+frame(first, wire.ThreadList)+"data: not json\n\n"+
			"data: {\"commandId\":\"no uuid\",\"type\":\"thread.list\"}\n\n"+
			frame(first, wire.ThreadList)+"id: 2\n"+frame(second, wire.ThreadCreate)), bridgetest.Status(http.StatusGone))

		got, connected := b.read()

		// One that comes again is handed on: it gets its first result again.
		want := []string{first + " thread.list", first + " thread.list", second + " thread.create"}
		if !slices.Equal(got, want) || connected != 1 {
			t.Errorf("read %q, connected %d times", got, connected)
		}

		request := b.server.Calls()[0].Request
		if request.Method != http.MethodGet || request.URL.Path != "/bridge/v1/commands" ||
			uuid.Validate(request.URL.Query().Get("instance")) != nil || len(request.URL.Query()) != 1 {
			t.Errorf("request %s %s", request.Method, request.URL)
		}

		if request.Header.Get("Accept") != "text/event-stream" || request.Header.Get("Authorization") != "Bearer "+bridgetest.Key {
			t.Errorf("headers %v", request.Header)
		}

		b.saidNothingPrivate()
	})
}

func TestTheStreamIsOpenedAgainLaterEachTime(t *testing.T) {
	t.Parallel()

	const ms = time.Millisecond

	// A stream that lives for 30 seconds and sends nothing.
	quiet := func(*http.Request) (*http.Response, error) {
		body, writer := io.Pipe()

		time.AfterFunc(30*time.Second, func() { _ = writer.Close() })

		return bridgetest.Stream(body)(nil)
	}

	for name, test := range map[string]struct {
		fourth bridgetest.Answer
		want   time.Duration
	}{
		"one that ends in a frame":  {bridgetest.Text("data: {\"partial"), 4000 * ms},
		"one that sent a comment":   {bridgetest.Text(": keepalive\n\n"), 500 * ms},
		"one that lived 30 seconds": {quiet, 30*time.Second + 500*ms},
		"one that is refused":       {bridgetest.Status(http.StatusServiceUnavailable), 4000 * ms},
		"one that cannot be opened": {func(*http.Request) (*http.Response, error) { return nil, errors.New("no network") }, 4000 * ms},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				b := newBench(t, append(slices.Repeat([]bridgetest.Answer{bridgetest.Text("")}, 3), test.fourth, bridgetest.Status(http.StatusGone))...)
				b.read()

				wantNear(t, b.waits(), 500*ms, 1000*ms, 2000*ms, test.want)
			})
		})
	}
}

func TestARefusedKeyWaitsAMinuteAtLeast(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		answers := slices.Repeat(statuses(401), 12)
		b := newBench(t, append(answers, bridgetest.Status(http.StatusGone))...)
		b.read()

		waits := b.waits()
		if slices.Min(waits) != time.Minute || slices.Max(waits) > 6*time.Minute {
			t.Errorf("waits %v", waits)
		}

		wantNear(t, waits[10:], 5*time.Minute, 5*time.Minute)

		if strings.Count(b.log.String(), "key") != 1 {
			t.Errorf("logged %q", b.log)
		}

		b.saidNothingPrivate()
	})
}

func TestAStreamWithoutAnEndOfFrameIsDropped(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		good := uuid.NewString()
		b := newBench(t,
			bridgetest.Text("data: "+strings.Repeat("x", 1<<20)+"\n\n"+frame(uuid.NewString(), wire.ThreadList)),
			bridgetest.Text(frame(good, wire.ThreadList)), bridgetest.Status(http.StatusGone))

		if got, _ := b.read(); !slices.Equal(got, []string{good + " thread.list"}) {
			t.Errorf("read %q", got)
		}

		if !strings.Contains(b.log.String(), "over 1 MiB without ending a frame") {
			t.Errorf("logged %q", b.log)
		}
	})
}

func TestANewerStreamKeepsThisOneOff(t *testing.T) {
	t.Parallel()

	for asked, want := range map[string]time.Duration{
		`,"retryAfterSec":120`: 2 * time.Minute, "": 5 * time.Minute, `,"retryAfterSec":0`: 5 * time.Minute,
		`,"retryAfterSec":86400`: time.Hour,
	} {
		synctest.Test(t, func(t *testing.T) {
			first := uuid.NewString()
			b := newBench(t, bridgetest.Text(frame(first, wire.ThreadList)+
				"data: {\"type\":\"stream.superseded\""+asked+"}\n\n"+frame(uuid.NewString(), wire.ThreadList)),
				bridgetest.Status(http.StatusGone))

			if got, _ := b.read(); !slices.Equal(got, []string{first + " thread.list"}) {
				t.Errorf("%q: read %q", asked, got)
			}

			if waits := b.waits(); waits[0] != want {
				t.Errorf("%q: stayed off %s, want %s", asked, waits[0], want)
			}
		})
	}
}

// open is a stream that says nothing, until its request is given up.
func open(request *http.Request) (*http.Response, error) {
	body, writer := io.Pipe()

	context.AfterFunc(request.Context(), func() { _ = writer.CloseWithError(request.Context().Err()) })

	return bridgetest.Stream(body)(request)
}

func TestASilentStreamIsGivenUp(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		b := newBench(t, open, bridgetest.Status(http.StatusGone))
		b.read()

		// It lived for more than 30 seconds, so the waits begin anew.
		wantNear(t, []time.Duration{b.waits()[0] - 75*time.Second}, 500*time.Millisecond)
	})
}

func TestReadingEndsWhenToldTo(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		b := newBench(t, open)

		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()

		started := time.Now()

		b.Commands(ctx, &relay.Handlers{Connected: func() {}, Command: func(*wire.Command) {}})

		if time.Since(started) != time.Second || b.log.String() != "" {
			t.Errorf("ended after %s, logged %q", time.Since(started), b.log)
		}
	})
}
