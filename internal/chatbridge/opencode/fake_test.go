package opencode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/musher-dev/musher-cli/internal/chatbridge/wire"
	"github.com/musher-dev/musher-cli/internal/testutil/bridgetest"
)

const (
	password  = "secret-password"
	commandID = "6b3f0f8e-5c1a-4d7e-9a5e-0d6c1c1f0a01"
	secondID  = "0b3f0f8e-5c1a-4d7e-9a5e-0d6c1c1f0a02"
)

var errRefused = &net.OpError{Op: "dial", Err: errors.New("connection refused")}

// fake is an OpenCode, and the relay's end of the driver.
type fake struct {
	*OpenCode

	t   *testing.T
	log bridgetest.Log

	mu   sync.Mutex
	down error
	// answers are by method and path. What is not here answers with nothing.
	answers map[string]string
	// statuses are those that are not good.
	statuses map[string]int
	calls    []string
	stream   *io.PipeWriter
	events   []wire.Event
}

// withFake runs a test on a clock of its own, with a driver that found its OpenCode. The
// thread is "t", and "helper" the session of an agent that it started.
func withFake(t *testing.T, test func(f *fake)) {
	t.Helper()

	synctest.Test(t, func(t *testing.T) {
		f := &fake{t: t, statuses: map[string]int{}, answers: map[string]string{
			"GET /api/session/t":      `{"data":{"id":"t","metadata":{"musher":"chat"}}}`,
			"GET /api/session/helper": `{"data":{"id":"helper","parentID":"t","metadata":{"musher":"chat"}}}`,
			"GET /api/session/other":  `{"data":{"id":"other"}}`,
		}}
		f.OpenCode = New(&Options{Password: password, Emit: f.emit, Say: f.log.Say, Transport: f})

		ctx, stop := context.WithCancel(t.Context())
		ended := make(chan struct{})

		go func() {
			defer close(ended)

			f.Run(ctx)
		}()

		synctest.Wait()

		test(f)

		stop()
		<-ended

		if said := f.log.String(); strings.Contains(said, password) || strings.Contains(said, "private") {
			t.Errorf("logged %q", said)
		}
	})
}

func (f *fake) emit(event wire.Event) {
	if _, ok := wire.Conform(event); !ok {
		f.t.Errorf("the relay cannot take %T", event)
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	f.events = append(f.events, event)
}

// RoundTrip implements http.RoundTripper.
func (f *fake) RoundTrip(request *http.Request) (*http.Response, error) {
	body, err := io.ReadAll(request.Body)
	if err != nil {
		return nil, err //nolint:wrapcheck // as it is
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	if _, given, _ := request.BasicAuth(); given != password {
		f.t.Errorf("%s has another password", request.URL)
	}

	if f.down != nil {
		return nil, f.down
	}

	name := request.Method + " " + request.URL.Path

	if name == "GET /api/event" {
		events, stream := io.Pipe()
		f.stream = stream

		context.AfterFunc(request.Context(), func() { _ = stream.CloseWithError(request.Context().Err()) })

		return bridgetest.Stream(events)(request)
	}

	if request.Method != http.MethodGet {
		f.calls = append(f.calls, strings.TrimSpace(name+" "+string(body)))
	}

	response, err := bridgetest.Text(f.answers[name])(request)
	if status := f.statuses[name]; status != 0 {
		response.StatusCode = status
	}

	return response, err
}

func (f *fake) set(name, answer string) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.answers[name] = answer
}

// breaks ends the stream of events, and has OpenCode stay away while err is not nil.
func (f *fake) breaks(err error) {
	f.mu.Lock()
	f.down = err
	stream := f.stream
	f.mu.Unlock()

	_ = stream.CloseWithError(io.ErrUnexpectedEOF)

	synctest.Wait()
}

// says sends events of OpenCode. Each is a type, and the members of its data.
func (f *fake) says(events ...string) {
	f.t.Helper()

	for _, event := range events {
		kind, data, _ := strings.Cut(event, " ")
		if data == "" {
			data = `{"sessionID":"t"}`
		}

		f.streams(fmt.Sprintf(`{"type":%q,"created":%d,"data":%s}`, kind, time.Now().UnixMilli(), data))
	}
}

func (f *fake) streams(text string) {
	f.t.Helper()

	f.mu.Lock()
	stream := f.stream
	f.mu.Unlock()

	if _, err := io.WriteString(stream, "data: "+text+"\n\n"); err != nil {
		f.t.Fatal(err)
	}

	synctest.Wait()
}

// takes is OpenCode beginning with a message.
func takes(id string) string {
	return fmt.Sprintf(`session.inbox.delivered {"sessionID":"t","inboxID":%q}`, id)
}

func answers(text string) string {
	return fmt.Sprintf(`session.text.ended {"sessionID":"t","text":%q}`, text)
}

func (f *fake) send(commandID string) (turnID string) {
	f.t.Helper()

	turnID, err := f.Send(f.t.Context(), "t", "private", commandID)
	if err != nil {
		f.t.Fatal(err)
	}

	return turnID
}

// changed are the requests so far that change something in OpenCode.
func (f *fake) changed() []string {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.calls)
}

// sent are the events so far, in short, and none of them twice.
func (f *fake) sent() []string {
	f.mu.Lock()
	defer f.mu.Unlock()

	var short []string

	for _, event := range f.events {
		short = append(short, shortOf(f.t, event))
	}

	f.events = nil

	return short
}

func shortOf(t *testing.T, event wire.Event) string {
	t.Helper()

	text, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}

	var members map[string]any
	if err := json.Unmarshal(text, &members); err != nil {
		t.Fatal(err)
	}

	short := []string{strings.TrimPrefix(fmt.Sprintf("%T", event), "*wire.")}

	for _, name := range []string{"state", "text", "name", "summary", "status", "choices", "choice", "problem"} {
		value, ok := members[name]
		if !ok {
			continue
		}

		if problem, isProblem := value.(map[string]any); isProblem {
			value = problem["detail"]
		}

		short = append(short, fmt.Sprint(value))
	}

	return strings.Join(short, " ")
}

func (f *fake) wants(want ...string) {
	f.t.Helper()

	if got := f.sent(); !slices.Equal(got, want) {
		f.t.Errorf("sent\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

// recording is what the real OpenCode 2.7.0 said in a turn, a line for each event. The
// message has the id that the bridge gives it.
func recording(t *testing.T, name string) []string {
	t.Helper()

	text, err := os.ReadFile("testdata/" + name + ".jsonl")
	if err != nil {
		t.Fatal(err)
	}

	return strings.Split(strings.TrimSpace(string(text)), "\n")
}
