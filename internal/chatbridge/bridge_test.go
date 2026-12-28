package chatbridge_test

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"

	"github.com/musher-dev/musher-cli/internal/chatbridge"
	"github.com/musher-dev/musher-cli/internal/chatbridge/relay"
	"github.com/musher-dev/musher-cli/internal/chatbridge/wire"
	"github.com/musher-dev/musher-cli/internal/testutil/bridgetest"
)

// harness is a driver that keeps what it was asked.
type harness struct {
	mu    sync.Mutex
	calls []string
	down  bool
	// takes is how long a message takes to be sent.
	takes time.Duration
	// last is sent when the driver is told to end.
	last func()
}

func (h *harness) note(call string) {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.calls = append(h.calls, call)
}

func (h *harness) called() []string {
	h.mu.Lock()
	defer h.mu.Unlock()

	return slices.Clone(h.calls)
}

func (h *harness) Run(ctx context.Context) {
	<-ctx.Done()

	if h.last != nil {
		h.last()
	}
}

func (h *harness) Ready() bool {
	h.mu.Lock()
	defer h.mu.Unlock()

	return !h.down
}

func (h *harness) CreateThread(context.Context) (string, error) {
	h.note("create")

	return "t1", nil
}

func (h *harness) ListThreads(context.Context) ([]wire.ThreadSummary, error) {
	h.note("list")

	return []wire.ThreadSummary{{ID: "t1", CreatedAt: new("2026-12-06T00:00:00.000Z")}}, nil
}

func (h *harness) Messages(_ context.Context, threadID string) ([]wire.ThreadMessage, error) {
	h.note("messages " + threadID)

	switch threadID {
	case "t1":
		return []wire.ThreadMessage{{ID: new("1"), CreatedAt: new("2026-12-06T00:00:00.000Z"), Role: wire.User, Text: "hi", Origin: wire.Member}}, nil
	case "broken":
		return nil, errors.New(strings.Repeat("é", 400))
	default:
		return nil, wire.Refuse(wire.NotFound, "no such thread")
	}
}

func (h *harness) Send(ctx context.Context, threadID, text, commandID string) (string, error) {
	h.note("send " + threadID + " " + text + " " + commandID)

	if h.takes > 0 {
		slow, cancel := context.WithTimeout(ctx, h.takes)
		defer cancel()

		<-slow.Done()

		if ctx.Err() != nil {
			return "", ctx.Err() //nolint:wrapcheck // as a driver would
		}
	}

	return "r1", nil
}

func (h *harness) Abort(_ context.Context, threadID, turnID string) error {
	h.note("abort " + threadID + " " + turnID)

	return nil
}

func (h *harness) ResolveApproval(_ context.Context, approvalID string, choice wire.Choice) error {
	h.note("resolve " + approvalID + " " + string(choice))

	return nil
}

// bridge is a bridge that runs, and the end of its command stream that the relay has.
type bridge struct {
	t       *testing.T
	harness *harness
	server  *bridgetest.Relay
	stream  *io.PipeWriter
	events  *relay.Relay
	stop    context.CancelFunc
	ended   chan struct{}
}

func start(t *testing.T, driver *harness) *bridge {
	t.Helper()

	body, stream := io.Pipe()
	b := &bridge{t: t, harness: driver, stream: stream, ended: make(chan struct{})}

	b.server = bridgetest.NewRelay(t, func(request *http.Request) (*http.Response, error) {
		if request.Method == http.MethodPost {
			return bridgetest.Status(http.StatusNoContent)(request)
		}

		context.AfterFunc(request.Context(), func() { _ = stream.CloseWithError(request.Context().Err()) })

		return bridgetest.Stream(body)(request)
	})
	b.events = relay.New(&relay.Options{
		Base: bridgetest.Base, Key: bridgetest.Key, Harness: "hermes", Version: "1", Say: func(string) {}, Transport: b.server,
	})

	ctx, stop := context.WithCancel(t.Context())
	b.stop = stop

	go func() {
		defer close(b.ended)

		chatbridge.Run(ctx, b.events, driver)
	}()

	return b
}

// command sends a command, and answers its id.
func (b *bridge) command(id, rest string) string {
	b.t.Helper()

	id = cmp.Or(id, uuid.NewString())
	if _, err := fmt.Fprintf(b.stream, "data: {\"commandId\":%q,%s}\n\n", id, rest); err != nil {
		b.t.Fatal(err)
	}

	return id
}

// sent are the events so far, in the order of their numbers.
func (b *bridge) sent() []map[string]any {
	var events []map[string]any

	calls := b.server.Calls()
	for index := range calls {
		if calls[index].Request.Method == http.MethodPost {
			events = append(events, calls[index].Events(b.t)...)
		}
	}

	return events
}

// results are the answers to a command, once it can have one.
func (b *bridge) results(id string) []map[string]any {
	time.Sleep(time.Second)

	return slices.DeleteFunc(b.sent(), func(event map[string]any) bool { return event["commandId"] != id })
}

func (b *bridge) end() time.Duration {
	started := time.Now()

	b.stop()
	<-b.ended

	return time.Since(started)
}

const hello = `"type":"message.send","threadId":"t1","text":"hello"`

// recorded is a command, and what the script that this bridge replaces did with it: what
// it asked of its driver, and its answer.
type recorded struct {
	Command map[string]any `json:"command"`
	Down    bool           `json:"down"`
	Calls   []string       `json:"calls"`
	Result  map[string]any `json:"result"`
}

func TestCommandsAreAnsweredAsByTheScript(t *testing.T) {
	t.Parallel()

	text, err := os.ReadFile("testdata/script.jsonl")
	if err != nil {
		t.Fatal(err)
	}

	for line := range strings.Lines(string(text)) {
		var want recorded
		if err := json.Unmarshal([]byte(line), &want); err != nil {
			t.Fatal(err)
		}

		command, err := json.Marshal(want.Command)
		if err != nil {
			t.Fatal(err)
		}

		synctest.Test(t, func(t *testing.T) {
			b := start(t, &harness{down: want.Down})
			if _, err := b.stream.Write([]byte("data: " + string(command) + "\n\n")); err != nil {
				t.Fatal(err)
			}

			got := b.results(want.Command["commandId"].(string))
			if len(got) != 1 {
				t.Fatalf("%s: answered %v", command, got)
			}

			delete(got[0], "seq")
			delete(got[0], "at")

			if !reflect.DeepEqual(got[0], want.Result) {
				t.Errorf("%s: answered\n%v, want\n%v", command, got[0], want.Result)
			}

			if calls := b.harness.called(); !slices.Equal(calls, want.Calls) {
				t.Errorf("%s: asked %q, want %q", command, calls, want.Calls)
			}

			b.end()
		})
	}
}

func TestEachConnectionSaysHowTheHarnessIs(t *testing.T) {
	t.Parallel()

	for down, want := range map[bool]string{false: "connected", true: "harness-unavailable"} {
		synctest.Test(t, func(t *testing.T) {
			b := start(t, &harness{down: down})

			time.Sleep(time.Second)

			if got := b.sent(); len(got) != 1 || got[0]["type"] != "bridge.status" || got[0]["state"] != want {
				t.Errorf("sent %v", got)
			}

			b.end()
		})
	}
}

func TestACommandThatComesAgainRunsOnce(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		b := start(t, &harness{takes: 10 * time.Second})
		id := b.command("", hello)
		b.command(id, hello) // while the first still runs
		time.Sleep(20 * time.Second)
		b.command(id, hello)

		got := b.results(id)
		if len(got) != 3 || len(b.harness.called()) != 1 {
			t.Fatalf("%d results, called %q", len(got), b.harness.called())
		}

		for _, result := range got {
			if result["ok"] != true || fmt.Sprint(result["result"]) != "map[turnId:r1]" {
				t.Errorf("answered %v", result)
			}
		}

		b.end()
	})
}

func TestAnIDOfAnotherMessageIsRefused(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		b := start(t, &harness{})
		id := b.command("", hello)
		b.command(id, strings.Replace(hello, "hello", "something else", 1))

		got := b.results(id)
		if len(got) != 2 || len(b.harness.called()) != 1 {
			t.Fatalf("answered %v, called %q", got, b.harness.called())
		}

		refused := slices.IndexFunc(got, func(result map[string]any) bool { return result["ok"] == false })
		if refused < 0 || got[refused]["error"].(map[string]any)["code"] != "command-reused" {
			t.Errorf("answered %v", got)
		}

		b.end()
	})
}

func TestAnIDIsForgottenAfterTenMinutes(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		b := start(t, &harness{})
		alive := time.NewTicker(time.Minute)

		id := b.command("", hello)

		for range 9 {
			<-alive.C

			_, _ = b.stream.Write([]byte(": keepalive\n\n"))
		}

		b.command(id, hello)
		time.Sleep(59 * time.Second)

		if len(b.harness.called()) != 1 {
			t.Errorf("called %q within ten minutes", b.harness.called())
		}

		time.Sleep(2 * time.Second)
		b.command(id, hello)
		time.Sleep(time.Second)

		if len(b.harness.called()) != 2 {
			t.Errorf("called %q after ten minutes", b.harness.called())
		}

		b.end()
	})
}

func TestACommandThatFoundNoHarnessRunsWhenItComesAgain(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		b := start(t, &harness{down: true})
		id := b.command("", hello)

		time.Sleep(time.Second)

		b.harness.mu.Lock()
		b.harness.down = false
		b.harness.mu.Unlock()

		b.command(id, hello)

		if got := b.results(id); len(got) != 2 || got[0]["ok"] != false || got[1]["ok"] != true {
			t.Errorf("answered %v", got)
		}

		b.end()
	})
}

func TestStoppingFinishesWhatRuns(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		takes, ends time.Duration
		ok          bool
	}{
		"a command that is quick": {2 * time.Second, 2 * time.Second, true},
		"a command that hangs":    {time.Hour, 3 * time.Second, false},
	} {
		synctest.Test(t, func(t *testing.T) {
			var b *bridge

			b = start(t, &harness{takes: test.takes, last: func() {
				b.events.Emit(&wire.TurnFailed{ThreadID: "t", TurnID: "r", Problem: wire.Problem{Code: wire.HarnessError, Detail: "stopped"}})
			}})
			id := b.command("", hello)

			synctest.Wait()

			if took := b.end(); took != test.ends {
				t.Errorf("%s: ended after %s, want %s", name, took, test.ends)
			}

			if sent := b.sent(); !slices.ContainsFunc(sent, func(event map[string]any) bool { return event["type"] == "turn.failed" }) {
				t.Errorf("%s: sent %v", name, sent)
			}

			if got := b.results(id); len(got) != 1 || got[0]["ok"] != test.ok {
				t.Errorf("%s: answered %v", name, got)
			}
		})
	}
}
