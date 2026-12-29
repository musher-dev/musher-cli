package hermes_test

import (
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/musher-dev/musher-cli/internal/chatbridge/wire"
)

const ended = `data: {"event":"run.completed","output":"the answer","seq":5}` + "\n\n"

// keepOpen is a stream that says only that it is there, for this long.
func keepOpen(stream *io.PipeWriter, wait time.Duration) {
	for until := time.Now().Add(wait); time.Now().Before(until); time.Sleep(10 * time.Second) {
		if _, err := io.WriteString(stream, ": keepalive\n\n"); err != nil {
			return
		}
	}
}

// texts are what the completed turns said.
func (f *fake) texts() []string {
	f.mu.Lock()
	defer f.mu.Unlock()

	var texts []string

	for _, event := range f.events {
		if done, ok := event.(*wire.TurnCompleted); ok && done.Text != nil {
			texts = append(texts, *done.Text)
		}
	}

	return texts
}

// opened are the queries with which the events of runs were asked for.
func (f *fake) opened() []string {
	f.mu.Lock()
	defer f.mu.Unlock()

	var queries []string

	for _, call := range f.calls {
		if strings.HasSuffix(call.URL.Path, "/events") {
			queries = append(queries, call.URL.RawQuery)
		}
	}

	return queries
}

// TestARunThatNeverBegins has the run that Hermes starts in a thread whose last run died
// with it: Hermes waits up to five minutes for the dead one, and says only that the stream
// is open.
func TestARunThatNeverBegins(t *testing.T) {
	t.Parallel()

	const failed = "new-1: the run did nothing for 10 minutes, so it was stopped"

	for name, test := range map[string]struct {
		status  string
		waits   time.Duration
		want    []string
		changes []string
	}{
		"begins late": {"running", 5 * time.Minute, []string{"TurnStarted", "TurnCompleted"}, []string{sent("a")}},
		"never":       {"running", time.Hour, []string{"TurnStarted", failed}, []string{sent("a"), "/new-1/stop {}"}},
		"queued":      {"queued", 35 * time.Minute, []string{"TurnStarted", "TurnCompleted"}, []string{sent("a")}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			dir := home(t)

			synctest.Test(t, func(t *testing.T) {
				f := newFake(t, dir, server(map[string]string{"new-1": `{"status":"` + test.status + `"}`}))
				begins := time.Now().Add(test.waits)
				f.stream = func(stream *io.PipeWriter) {
					keepOpen(stream, time.Until(begins))

					_, _ = io.WriteString(stream, ended)
				}

				stop := f.running()
				defer func() {
					stop()
					time.Sleep(time.Minute) // for the streams to see it
				}()

				time.Sleep(time.Second)
				f.send("t", "a")
				time.Sleep(9 * time.Minute)

				if got := f.kinds(); name == "never" && len(got) != 2 {
					t.Errorf("too early, sent %q", got)
				}

				time.Sleep(31 * time.Minute)

				if got := f.kinds(); !slices.Equal(got[1:], test.want) {
					t.Errorf("sent %q, want %q", got[1:], test.want)
				}

				if got := f.changes(); !slices.Equal(got, test.changes) {
					t.Errorf("asked %q, want %q", got, test.changes)
				}
			})
		})
	}
}

func TestALostStreamIsOpenedAgainWhereItBroke(t *testing.T) {
	t.Parallel()

	dir := home(t)

	synctest.Test(t, func(t *testing.T) {
		f := newFake(t, dir, server(map[string]string{"new-1": `{"status":"running"}`}))
		opened := 0
		f.stream = func(stream *io.PipeWriter) {
			opened++

			if opened > 1 {
				_, _ = io.WriteString(stream, ended)

				return
			}

			_, _ = io.WriteString(stream, `data: {"event":"message.delta","delta":"the ","seq":4}`+"\n\n")
			_ = stream.CloseWithError(errors.New("connection reset"))
		}

		defer f.running()()

		time.Sleep(time.Second)
		f.send("t", "a")
		time.Sleep(time.Minute)

		if got := f.kinds(); !slices.Equal(got[1:], []string{"TurnStarted", "MessageDelta", "TurnCompleted"}) {
			t.Errorf("sent %q", got)
		}

		if got := f.opened(); !slices.Equal(got, []string{"", "last_seq=4"}) {
			t.Errorf("opened %q", got)
		}

		if got := f.changes(); !slices.Equal(got, []string{sent("a")}) {
			t.Errorf("asked %q", got)
		}
	})
}

// TestARunWhoseStreamStaysLost has each end that a run can have while nobody hears it.
func TestARunWhoseStreamStaysLost(t *testing.T) {
	t.Parallel()

	const early = "new-1: the run's event stream ended before the run did"

	for name, test := range map[string]struct {
		run, want string
		texts     []string
	}{
		"completed":     {`{"status":"completed","output":"the answer"}`, "TurnCompleted", []string{"the answer"}},
		"failed":        {`{"status":"failed","error":"no model"}`, "new-1: no model", nil},
		"cancelled":     {`{"status":"cancelled"}`, "TurnAborted", nil}, //nolint:misspell // Hermes's word
		"lost":          {`{"status":"unknown"}`, "new-1: Hermes lost the run when it started anew", nil},
		"still running": {`{"status":"running"}`, early, nil},
		"unheard of":    {``, early, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			dir := home(t)

			synctest.Test(t, func(t *testing.T) {
				f := newFake(t, dir, server(map[string]string{"new-1": test.run}))
				f.stream = func(stream *io.PipeWriter) { _ = stream.Close() }

				defer f.running()()

				time.Sleep(time.Second)
				f.send("t", "a")
				time.Sleep(time.Minute)

				if got := f.kinds(); !slices.Equal(got[1:], []string{"TurnStarted", test.want}) {
					t.Errorf("sent %q, want %q", got[1:], test.want)
				}

				if got := f.texts(); !slices.Equal(got, test.texts) {
					t.Errorf("said %q, want %q", got, test.texts)
				}
			})
		})
	}
}

// TestAMessageWaitsForAHermesThatStarts has the moments in which Hermes listens already, and
// refuses each run without keeping it.
func TestAMessageWaitsForAHermesThatStarts(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		starts time.Duration
		posts  int
		code   wire.Code
	}{
		"soon":     {3 * time.Second, 7, ""},
		"too late": {time.Hour, 41, wire.HarnessUnavailable},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			dir := home(t)

			synctest.Test(t, func(t *testing.T) {
				answers, ready := server(nil), time.Now().Add(time.Second+test.starts)
				f := newFake(t, dir, func(request *http.Request) (int, string) {
					if request.URL.Path == "/v1/runs" && time.Now().Before(ready) {
						return http.StatusServiceUnavailable, `{"error":{"code":"runtime_draining"}}`
					}

					return answers(request)
				})

				defer f.running()()

				time.Sleep(time.Second)

				began := time.Now()
				_, err := f.Send(t.Context(), "t", "a", commandID)

				if took := time.Since(began); took > 21*time.Second {
					t.Errorf("it took %s", took)
				}

				var known *wire.CommandError
				if errors.As(err, &known) != (test.code != "") || (known != nil && known.Code != test.code) {
					t.Errorf("answered %v", err)
				}

				if got := f.changes(); len(got) != test.posts {
					t.Errorf("asked %d times, want %d", len(got), test.posts)
				}
			})
		})
	}
}
