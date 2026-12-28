// Package bridgetest is the relay of a chat bridge under test: it answers as it is
// told, keeps what it was sent, and holds each batch to the pinned contract.
package bridgetest

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"

	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
)

// The addresses and the key that the tests use.
const (
	Base = "https://relay.example.test/bridge/v1"
	Key  = "secret-key"
)

// Vendor is where the pinned contract is, from the root of the repository.
const Vendor = "contracts/vendor/platform-api"

// Root is the root of the repository.
func Root(tb testing.TB) string {
	tb.Helper()

	dir, err := os.Getwd()
	if err != nil {
		tb.Fatal(err)
	}

	for ; ; dir = filepath.Dir(dir) {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}

		if dir == filepath.Dir(dir) {
			tb.Fatal("no go.mod above the test")
		}
	}
}

// Schema is one schema of the contract: command or event-batch.
func Schema(tb testing.TB, name string) *jsonschema.Schema {
	tb.Helper()

	path := filepath.Join(Root(tb), Vendor, "contracts", "chat-bridge", name+".v1.schema.json")
	compiler := jsonschema.NewCompiler()
	compiler.AssertFormat()

	schema, err := compiler.Compile(path)
	if err != nil {
		tb.Fatal(err)
	}

	return schema
}

// Check holds a document to a schema of the contract.
func Check(tb testing.TB, schema *jsonschema.Schema, document []byte) {
	tb.Helper()

	value, err := jsonschema.UnmarshalJSON(bytes.NewReader(document))
	if err != nil {
		tb.Errorf("no JSON: %v", err)

		return
	}

	if err := schema.Validate(value); err != nil {
		tb.Errorf("not as the contract says: %v\n%.2000s", err, document)
	}
}

// Call is one request that the relay got.
type Call struct {
	At      time.Time
	Request *http.Request
	Body    []byte
}

// Events are the events of a call that posts a batch.
func (c *Call) Events(tb testing.TB) []map[string]any {
	tb.Helper()

	var batch struct {
		Events []map[string]any `json:"events"`
	}
	if err := json.Unmarshal(c.Body, &batch); err != nil {
		tb.Fatalf("no batch: %v", err)
	}

	return batch.Events
}

// Answer answers one request.
type Answer func(request *http.Request) (*http.Response, error)

// Status answers with a status and no body.
func Status(status int) Answer {
	return func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: status, Header: http.Header{}, Body: http.NoBody}, nil
	}
}

// Stream answers with a stream that sends body, and then ends.
func Stream(body io.Reader) Answer {
	return func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(body)}, nil
	}
}

// Text answers with a stream that sends text, and then ends.
func Text(text string) Answer { return Stream(strings.NewReader(text)) }

// Relay is an http.RoundTripper that gives its answers one after the other, and the
// last one for good.
type Relay struct {
	tb     testing.TB
	schema *jsonschema.Schema

	mu      sync.Mutex
	answers []Answer
	calls   []Call
}

// NewRelay makes a relay with these answers.
func NewRelay(tb testing.TB, answers ...Answer) *Relay {
	tb.Helper()

	return &Relay{tb: tb, schema: Schema(tb, "event-batch"), answers: answers}
}

// RoundTrip implements http.RoundTripper.
func (r *Relay) RoundTrip(request *http.Request) (*http.Response, error) {
	var body []byte

	if request.Body != nil {
		var err error
		if body, err = io.ReadAll(request.Body); err != nil {
			return nil, repoerrors.Errorf("read a request: %w", err)
		}

		_ = request.Body.Close()
	}

	if request.Method == http.MethodPost {
		Check(r.tb, r.schema, body)
	}

	r.mu.Lock()
	r.calls = append(r.calls, Call{At: time.Now(), Request: request, Body: body})

	answer := r.answers[0]
	if len(r.answers) > 1 {
		r.answers = r.answers[1:]
	}
	r.mu.Unlock()

	return answer(request)
}

// Calls are the requests so far.
func (r *Relay) Calls() []Call {
	r.mu.Lock()
	defer r.mu.Unlock()

	return append([]Call(nil), r.calls...)
}

// Log keeps what is said.
type Log struct {
	mu    sync.Mutex
	lines []string
}

// Say takes a line.
func (l *Log) Say(line string) {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.lines = append(l.lines, line)
}

// String is every line so far.
func (l *Log) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()

	return strings.Join(l.lines, "\n")
}
