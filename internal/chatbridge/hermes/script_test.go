package hermes_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/musher-dev/musher-cli/internal/chatbridge/wire"
	"github.com/musher-dev/musher-cli/internal/testutil/bridgetest"
)

// recorded is what the script that this bridge replaces did with a file of testdata: the
// requests it made of Hermes, the events it sent, and its answer to the command. The
// files run-text, run-tool, run-approval-* and messages were recorded from a real Hermes,
// and the others were written for what those lack.
type recorded struct {
	Calls  []map[string]any `json:"calls"`
	Events []map[string]any `json:"events"`
	Result map[string]any   `json:"result"`
}

func script(t *testing.T) map[string]recorded {
	t.Helper()

	text, err := os.ReadFile(filepath.Join("testdata", "script.json"))
	if err != nil {
		t.Fatal(err)
	}

	var all map[string]recorded
	if err := json.Unmarshal(text, &all); err != nil {
		t.Fatal(err)
	}

	return all
}

// lines are the documents in a file of testdata that have this member.
func lines(t *testing.T, name, member string) []string {
	t.Helper()

	text, err := os.ReadFile(filepath.Join("testdata", name+".jsonl"))
	if err != nil {
		t.Fatal(err)
	}

	var found []string

	for line := range strings.Lines(string(text)) {
		var document map[string]json.RawMessage
		if err := json.Unmarshal([]byte(line), &document); err != nil {
			t.Fatal(err)
		}

		if document[member] != nil {
			found = append(found, string(document[member]))
		}
	}

	return found
}

// compare holds what the driver did to what the script did, member by member.
func (f *fake) compare(name string, want *recorded, result *wire.CommandResult) {
	f.t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()

	var (
		calls  []map[string]any
		events []map[string]any
		schema = bridgetest.Schema(f.t, "event-batch")
	)

	for index, call := range f.calls {
		header := func(name string) any {
			if value := call.Header.Get(name); value != "" {
				return value
			}

			return nil
		}

		var body any
		if f.bodies[index] != "" {
			body = decoded(f.t, []byte(f.bodies[index]))
		}

		calls = append(calls, map[string]any{
			"method": call.Method, "url": call.URL.String(), "body": body, "authorization": header("Authorization"),
			"accept": header("Accept"), "idempotencyKey": header("Idempotency-Key"),
		})
	}

	for _, event := range append(slices.Clone(f.events), result) {
		fitting, ok := wire.Conform(event)
		if !ok {
			f.t.Fatalf("%s: %+v cannot be sent", name, event)
		}

		text, err := (&wire.Envelope{Seq: 1, At: time.Now(), Event: fitting}).Encode()
		if err != nil {
			f.t.Fatal(err)
		}

		bridgetest.Check(f.t, schema, fmt.Appendf(nil, `{"instance":%q,"harness":"hermes","bridgeVersion":"1","events":[%s]}`, commandID, text))

		sent := decoded(f.t, text)
		delete(sent, "seq")
		delete(sent, "at")

		events = append(events, sent)
	}

	for what, pair := range map[string][2][]map[string]any{
		"request": {calls, want.Calls}, "event": {events, append(slices.Clone(want.Events), want.Result)},
	} {
		got, want := pair[0], pair[1]
		for index := range max(len(got), len(want)) {
			if index >= len(got) || index >= len(want) {
				f.t.Errorf("%s: %d of the kind %s, want %d", name, len(got), what, len(want))

				break
			}

			if !reflect.DeepEqual(got[index], want[index]) {
				f.t.Errorf("%s: %s %d is\n%v, want\n%v", name, what, index+1, got[index], want[index])
			}
		}
	}
}

// asResult is the result of a command, as dispatching it makes it.
func asResult(outcome *wire.Outcome, err error) *wire.CommandResult {
	if err != nil {
		return wire.Failed(commandID, wire.NotFound, err.Error())
	}

	return &wire.CommandResult{CommandID: commandID, OK: true, Result: outcome}
}

// TestRunsAreAsTheScriptHadThem replays each run through the whole driver.
func TestRunsAreAsTheScriptHadThem(t *testing.T) {
	t.Parallel()

	seen := 0

	for name, want := range script(t) {
		if !strings.HasPrefix(name, "run-") {
			continue
		}

		seen++

		t.Run(name, func(t *testing.T) {
			t.Parallel()

			dir := home(t)

			synctest.Test(t, func(t *testing.T) { replay(t, dir, name, &want) })
		})
	}

	if seen != 11 {
		t.Errorf("replayed %d runs", seen)
	}
}

func replay(t *testing.T, dir, name string, want *recorded) {
	t.Helper()

	sessions := lines(t, name, "sessions")
	answered := make(chan struct{})
	isAsked := strings.HasPrefix(name, "run-approval")
	f := newFake(t, dir, nil)

	f.answer = func(request *http.Request) (int, string) {
		switch path := request.URL.Path; {
		case strings.HasPrefix(path, "/api/sessions/"):
			row := sessions[0]
			if len(sessions) > 1 {
				sessions = sessions[1:]
			}

			return http.StatusOK, row
		case path == "/v1/runs":
			return http.StatusOK, lines(t, name, "runs")[0]
		case request.Method == http.MethodGet:
			return http.StatusNotFound, "{}"
		default:
			close(answered)

			return http.StatusOK, "{}"
		}
	}
	f.stream = func(stream *io.PipeWriter) {
		for _, event := range lines(t, name, "sse") {
			_, _ = io.WriteString(stream, "data: "+event+"\n\n")

			if isAsked && strings.Contains(event, "approval.request") {
				<-answered
			}
		}

		_ = stream.Close()
	}

	choice := wire.Once
	if strings.HasSuffix(name, "deny") {
		choice = wire.Deny
	}

	f.saw = func(event wire.Event) {
		if asked, ok := event.(*wire.ApprovalRequested); ok && isAsked {
			go func() {
				if err := f.ResolveApproval(t.Context(), asked.ApprovalID, choice); err != nil {
					t.Error(err)
				}
			}()
		}
	}

	ctx := t.Context()

	stop := f.running()
	defer stop()

	turnID, err := f.Send(ctx, want.Events[0]["threadId"].(string), "hello", commandID)

	time.Sleep(time.Second)

	// The driver says that it is connected too, which the script was not asked to.
	f.mu.Lock()
	f.events = slices.DeleteFunc(f.events, func(event wire.Event) bool {
		_, isStatus := event.(*wire.BridgeStatus)

		return isStatus
	})
	f.mu.Unlock()

	// The script never asked what became of a run whose events ended too early.
	if name == "run-unfinished" {
		want.Calls = append(want.Calls, map[string]any{
			"method": http.MethodGet, "url": "http://127.0.0.1:8642/v1/runs/" + turnID, "body": nil,
			"authorization": "Bearer " + hermesKey, "accept": nil, "idempotencyKey": nil,
		})
	}

	f.compare(name, want, asResult(&wire.Outcome{TurnID: turnID}, err))
}

// TestReadsAreAsTheScriptHadThem does the same for the commands that start no run.
func TestReadsAreAsTheScriptHadThem(t *testing.T) {
	t.Parallel()

	all := script(t)
	ctx := t.Context()

	history := func(f *fake) *wire.CommandResult {
		messages, err := f.Messages(ctx, "api_1")

		return asResult(&wire.Outcome{Messages: messages}, err)
	}

	for name, test := range map[string]struct {
		session, answer string
		run             func(f *fake) *wire.CommandResult
	}{
		"messages":      {`"api_1","source":"api_server"`, lines(t, "messages", "messages")[0], history},
		"history-edges": {`"api_1","source":"api_server"`, lines(t, "history-edges", "messages")[0], history},
		"threads": {"", lines(t, "run-text", "sessions")[0], func(f *fake) *wire.CommandResult {
			threads, err := f.ListThreads(ctx)

			return asResult(&wire.Outcome{Threads: threads}, err)
		}},
		"create": {"", `{"session":{"id":"api_9"}}`, func(f *fake) *wire.CommandResult {
			id, err := f.CreateThread(ctx)

			return asResult(&wire.Outcome{Thread: &wire.ThreadRef{ID: id}}, err)
		}},
		"abort":   {`"api_1","source":"api_server"`, "{}", func(f *fake) *wire.CommandResult { return asResult(&wire.Outcome{}, f.Abort(ctx, "api_1", "r1")) }},
		"foreign": {`"tg_1","source":"telegram"`, "{}", func(f *fake) *wire.CommandResult { return asResult(&wire.Outcome{}, f.Abort(ctx, "tg_1", "r1")) }},
	} {
		f := newFake(t, home(t), func(request *http.Request) (int, string) {
			if rest, ok := strings.CutPrefix(request.URL.Path, "/api/sessions/"); ok && !strings.Contains(rest, "/") {
				return http.StatusOK, `{"session":{"id":` + test.session + `}}`
			}

			return http.StatusOK, test.answer
		})

		want := all[name]
		f.compare(name, &want, test.run(f))
	}
}
