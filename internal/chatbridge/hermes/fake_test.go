package hermes_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/musher-dev/musher-cli/internal/chatbridge/hermes"
	"github.com/musher-dev/musher-cli/internal/chatbridge/wire"
	"github.com/musher-dev/musher-cli/internal/testutil/bridgetest"
)

const (
	hermesKey = "test-key"
	commandID = "6b3f0f8e-5c1a-4d7e-9a5e-0d6c1c1f0a01"
)

// home is a HERMES_HOME that has a key.
func home(t *testing.T) string {
	t.Helper()

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("API_SERVER_KEY="+hermesKey+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	return dir
}

func runsFile(dir string) string { return filepath.Join(dir, "musher-chat-bridge", "hermes-runs.json") }

type answer func(request *http.Request) (status int, body string)

// fake is a Hermes, and the relay's end of the driver.
type fake struct {
	*hermes.Hermes

	t   *testing.T
	log bridgetest.Log
	// answer answers what is not a check, with a status and a body.
	answer answer
	// stream writes the events of a run. Without it they are answered as the rest is.
	stream func(stream *io.PipeWriter)

	mu     sync.Mutex
	down   error
	calls  []*http.Request
	bodies []string
	events []wire.Event
	// saw is told of each event.
	saw func(event wire.Event)
}

func newFake(t *testing.T, dir string, answers answer) *fake {
	t.Helper()

	f := &fake{t: t, answer: answers}
	f.Hermes = hermes.New(&hermes.Options{Home: dir, Emit: f.emit, Say: f.log.Say, Transport: f})

	return f
}

func (f *fake) emit(event wire.Event) {
	f.mu.Lock()
	f.events = append(f.events, event)
	saw := f.saw
	f.mu.Unlock()

	if saw != nil {
		saw(event)
	}
}

// RoundTrip implements http.RoundTripper.
func (f *fake) RoundTrip(request *http.Request) (*http.Response, error) {
	body, err := io.ReadAll(request.Body)
	if err != nil {
		return nil, err //nolint:wrapcheck // as it is
	}

	f.mu.Lock()
	down := f.down

	if request.URL.Path != "/v1/capabilities" {
		f.calls = append(f.calls, request)
		f.bodies = append(f.bodies, string(body))
	}
	f.mu.Unlock()

	switch {
	case down != nil:
		return nil, down
	case request.URL.Path == "/v1/capabilities":
		return bridgetest.Text("{}")(request)
	case f.stream != nil && strings.HasSuffix(request.URL.Path, "/events"):
		events, stream := io.Pipe()

		context.AfterFunc(request.Context(), func() { _ = stream.CloseWithError(request.Context().Err()) })

		go f.stream(stream)

		return bridgetest.Stream(events)(request)
	default:
		status, text := f.answer(request)
		response, err := bridgetest.Text(text)(request)
		response.StatusCode = status

		if status == http.StatusServiceUnavailable {
			response.Header = http.Header{"Retry-After": {"1"}}
		}

		return response, err
	}
}

// goDown has each request fail from now on, or work again with nil.
func (f *fake) goDown(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.down = err
}

var errRefused = &net.OpError{Op: "dial", Err: errors.New("connection refused")}

// changes are the calls that change something in Hermes.
func (f *fake) changes() []string {
	f.mu.Lock()
	defer f.mu.Unlock()

	var changes []string

	for index, call := range f.calls {
		if call.Method == http.MethodPost {
			changes = append(changes, strings.TrimPrefix(call.URL.Path, "/v1/runs")+" "+f.bodies[index])
		}
	}

	return changes
}

// kinds are the types of the events so far, and what those say that ended something.
func (f *fake) kinds() []string {
	f.mu.Lock()
	defer f.mu.Unlock()

	var kinds []string

	for _, event := range f.events {
		switch event := event.(type) {
		case *wire.TurnFailed:
			kinds = append(kinds, event.TurnID+": "+event.Problem.Detail)
		case *wire.BridgeStatus:
			kinds = append(kinds, event.State)
		default:
			kinds = append(kinds, strings.TrimPrefix(fmt.Sprintf("%T", event), "*wire."))
		}
	}

	return kinds
}

// running runs the driver until the test ends it.
func (f *fake) running() (stop func()) {
	ctx, cancel := context.WithCancel(f.t.Context())
	ended := make(chan struct{})

	go func() {
		defer close(ended)

		f.Run(ctx)
	}()

	return func() {
		cancel()
		<-ended
	}
}

func decoded(t *testing.T, text []byte) map[string]any {
	t.Helper()

	var value map[string]any
	if err := json.Unmarshal(text, &value); err != nil {
		t.Fatalf("%v: %.200s", err, text)
	}

	return value
}
