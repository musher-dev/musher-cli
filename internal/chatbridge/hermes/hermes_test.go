package hermes_test

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/musher-dev/musher-cli/internal/chatbridge/wire"
)

// server is a Hermes whose runs have these states. The events of a run cannot be read,
// so each stays open for the bridge.
func server(runs map[string]string) answer {
	started := 0

	return func(request *http.Request) (int, string) {
		switch path := request.URL.Path; {
		case strings.HasPrefix(path, "/api/sessions/"):
			return http.StatusOK, `{"session":{"id":"` + filepath.Base(path) + `","source":"api_server"}}`
		case path == "/v1/runs":
			started++

			return http.StatusOK, fmt.Sprintf(`{"run_id":"new-%d"}`, started)
		case strings.HasSuffix(path, "/events"):
			return http.StatusServiceUnavailable, ""
		case request.Method == http.MethodGet && runs[filepath.Base(path)] == "":
			return http.StatusNotFound, "{}"
		case request.Method == http.MethodGet:
			return http.StatusOK, runs[filepath.Base(path)]
		default:
			return http.StatusOK, "{}"
		}
	}
}

func (f *fake) send(thread, text string) {
	f.t.Helper()

	if _, err := f.Send(f.t.Context(), thread, text, commandID); err != nil {
		f.t.Fatal(err)
	}
}

func sent(text string) string { return ` {"input":"` + text + `","session_id":"t"}` }

func wantFile(t *testing.T, dir, want string) {
	t.Helper()

	text, err := os.ReadFile(runsFile(dir))
	if err != nil || string(text) != want {
		t.Errorf("remembered %s, %v, want %s", text, err, want)
	}
}

func TestAfterARestartNothingOldRuns(t *testing.T) {
	t.Parallel()

	dir := home(t)

	first := newFake(t, dir, server(map[string]string{"new-1": `{"status":"running"}`}))
	stop := first.running()
	first.send("t", "a")
	first.send("t", "b")
	stop()

	// Another bridge knows the runs only from the file.
	after := newFake(t, dir, server(map[string]string{
		"new-1": `{"status":"unknown","admission_id":"adm","execution_generation":12345678901234567890}`, "new-2": `{"status":"queued"}`,
	}))
	defer after.running()()

	after.send("t", "c")

	want := []string{
		"/new-2/stop {}", `/new-1/resolve-unknown {"admission_id":"adm","execution_generation":12345678901234567890}`, sent("c"),
	}
	if got := after.changes(); !slices.Equal(got, want) {
		t.Errorf("asked %q, want %q", got, want)
	}
}

func TestARunBehindALiveOneIsLeftAlone(t *testing.T) {
	t.Parallel()

	runs := map[string]string{}
	f := newFake(t, home(t), server(runs))
	f.stream = func(*io.PipeWriter) {} // nobody asks for a run whose events go on

	defer f.running()()

	f.send("t", "a")
	f.send("t", "b")
	f.send("other", "x")

	runs["new-1"], runs["new-2"] = `{"status":"running"}`, `{"status":"queued"}`
	runs["new-3"] = `{"status":"unknown","admission_id":"adm","execution_generation":1}`

	f.send("t", "c")

	if got := f.changes(); len(got) != 4 || got[3] != sent("c") {
		t.Errorf("asked %q", got)
	}
}

func TestRunsThatEndedAreForgotten(t *testing.T) {
	t.Parallel()

	dir := home(t)
	if err := os.Mkdir(filepath.Dir(runsFile(dir)), 0o700); err != nil {
		t.Fatal(err)
	}

	for text, states := range map[string]map[string]string{
		`[["gone","t"],["do`:          nil, // a file that was cut short
		`[["gone","t"],["done","t"]]`: {"done": `{"status":"completed"}`},
	} {
		if err := os.WriteFile(runsFile(dir), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}

		f := newFake(t, dir, server(states))
		stop := f.running()
		f.send("t", "a")
		stop()
		wantFile(t, dir, `[["new-1","t"]]`)
	}
}

func TestOnlyTheLastRunsAreRemembered(t *testing.T) {
	t.Parallel()

	dir := home(t)
	f := newFake(t, dir, server(nil))

	defer f.running()()

	for number := range 203 {
		f.send(fmt.Sprintf("t%d", number), "x")
	}

	text, err := os.ReadFile(runsFile(dir))
	if err != nil || strings.Count(string(text), "new-") != 200 || !strings.HasPrefix(string(text), `[["new-4",`) {
		t.Errorf("remembered %.60s, %v", text, err)
	}
}

func TestAChatGoesOnWithoutTheFile(t *testing.T) {
	t.Parallel()

	dir := home(t)
	if err := os.WriteFile(filepath.Dir(runsFile(dir)), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	f := newFake(t, dir, server(nil))

	defer f.running()()

	f.send("t", "a")
	f.send("t", "b")

	if got := f.log.String(); strings.Count(got, "Cannot remember the runs") != 1 {
		t.Errorf("logged %q", got)
	}
}

// following sends a message whose run has this stream.
func following(t *testing.T, dir string, write func(stream *io.PipeWriter)) *fake {
	t.Helper()

	f := newFake(t, dir, server(nil))
	f.stream = write

	return f
}

func TestARunThatCannotBeFollowedFails(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		write func(stream *io.PipeWriter)
		after time.Duration
		want  []string
	}{
		"silent": {
			func(stream *io.PipeWriter) {
				_, _ = io.WriteString(stream, ": keepalive\n\n")

				time.Sleep(50 * time.Second)

				_, _ = io.WriteString(stream, `data: {"event":"message.delta","delta":"hi"}`+"\n\n")
			},
			110 * time.Second,
			[]string{"TurnStarted", "MessageDelta", "new-1: the run's event stream was silent for 60 s"},
		},
		"without an end of frame": {
			func(stream *io.PipeWriter) { _, _ = io.WriteString(stream, "data: "+strings.Repeat("x", 2<<20)) },
			0,
			[]string{"TurnStarted", "new-1: the run's event stream sent over 1 MiB without ending a frame"},
		},
	} {
		dir := home(t)

		synctest.Test(t, func(t *testing.T) {
			f := following(t, dir, test.write)

			defer f.running()()

			time.Sleep(time.Second)
			f.send("t", "a")
			time.Sleep(test.after - time.Second)

			if got := f.kinds(); test.after > 0 && len(got) != 3 {
				t.Errorf("%s: too early, sent %q", name, got)
			}

			time.Sleep(2 * time.Second)

			if got := f.kinds(); !slices.Equal(got[1:], test.want) {
				t.Errorf("%s: sent %q, want %q", name, got[1:], test.want)
			}
		})
	}
}

func TestTheRelayHearsWhenHermesDiesAndComesBack(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		err  error
		most time.Duration
	}{
		"refused": {errRefused, 10 * time.Second},
		"hanging": {errors.New("a timeout"), 30 * time.Second},
	} {
		dir := home(t)

		synctest.Test(t, func(t *testing.T) {
			f := newFake(t, dir, server(nil))
			f.goDown(errRefused)

			defer f.running()()

			time.Sleep(time.Minute)

			if f.Ready() || len(f.kinds()) != 0 {
				t.Errorf("%s: ready before Hermes is", name)
			}

			f.goDown(nil)
			time.Sleep(7 * time.Second) // five, and a fifth more

			if got := f.kinds(); !f.Ready() || !slices.Equal(got, []string{"connected"}) {
				t.Errorf("%s: sent %q", name, got)
			}

			f.goDown(test.err)
			time.Sleep(test.most + time.Second)

			if got := f.kinds(); f.Ready() || !slices.Equal(got, []string{"connected", "harness-unavailable"}) {
				t.Errorf("%s: sent %q", name, got)
			}

			f.goDown(nil)
			time.Sleep(7 * time.Second)

			if got := f.kinds(); !f.Ready() || len(got) != 3 || got[2] != "connected" {
				t.Errorf("%s: sent %q", name, got)
			}

			if said := f.log.String(); strings.Count(said, "\n") != 3 || strings.Contains(said, hermesKey) {
				t.Errorf("%s: logged %q", name, said)
			}
		})
	}
}

func TestOneMissedCheckIsNoDeath(t *testing.T) {
	t.Parallel()

	dir := home(t)

	synctest.Test(t, func(t *testing.T) {
		f := newFake(t, dir, server(nil))

		defer f.running()()

		time.Sleep(time.Second)
		f.goDown(errors.New("a timeout"))
		time.Sleep(20 * time.Second)
		f.goDown(nil)
		time.Sleep(time.Minute)

		if got := f.kinds(); !slices.Equal(got, []string{"connected"}) {
			t.Errorf("sent %q", got)
		}
	})
}

func TestADeadHermesEndsItsTurnsAtOnce(t *testing.T) {
	t.Parallel()

	dir := home(t)

	synctest.Test(t, func(t *testing.T) {
		var f *fake

		f = following(t, dir, func(stream *io.PipeWriter) {
			time.Sleep(time.Second)
			f.goDown(errRefused)

			_ = stream.CloseWithError(errors.New("connection reset"))
		})

		defer f.running()()

		time.Sleep(time.Second)
		f.send("t", "a")
		time.Sleep(1500 * time.Millisecond)

		// The turn and the watch learn of it from one refused request, each in a goroutine of
		// its own, so either may tell the relay first.
		got := f.kinds()
		if len(got) == 4 && got[2] == "harness-unavailable" {
			got[2], got[3] = got[3], got[2]
		}

		want := []string{"connected", "TurnStarted", "new-1: the run's event stream ended before the run did", "harness-unavailable"}
		if !slices.Equal(got, want) {
			t.Errorf("sent %q, want %q", got, want)
		}

		// Nothing ran, so the command may come again.
		_, err := f.Send(t.Context(), "t", "b", commandID)

		var known *wire.CommandError
		if !errors.As(err, &known) || known.Code != wire.HarnessUnavailable {
			t.Errorf("a message to a dead Hermes: %v", err)
		}
	})
}

func TestStoppingEndsTheTurnsAndRemembersThem(t *testing.T) {
	t.Parallel()

	dir := home(t)

	synctest.Test(t, func(t *testing.T) {
		f := following(t, dir, func(*io.PipeWriter) {})
		stop := f.running()

		time.Sleep(time.Second)
		f.send("t", "a")
		stop()

		if got := f.kinds(); !slices.Equal(got[1:], []string{"TurnStarted", "new-1: the chat bridge stopped before the run ended"}) {
			t.Errorf("sent %q", got)
		}
	})

	wantFile(t, dir, `[["new-1","t"]]`)
}

func TestAnswersOfHermesHaveACode(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		status int
		body   string
		code   wire.Code
		detail string
	}{
		"no session": {404, "{}", wire.NotFound, "no such thread"},
		"a failure":  {500, "private", wire.HarnessError, "GET /api/sessions/t answered 500"},
		"a redirect": {302, "", wire.HarnessError, "GET /api/sessions/t answered 302"},
		"no JSON":    {200, "private", wire.HarnessError, "GET /api/sessions/t did not answer with JSON"},
		"another":    {200, `{"session":{"id":"x"}}`, wire.NotFound, "no such thread"},
	} {
		f := newFake(t, home(t), func(*http.Request) (int, string) { return test.status, test.body })
		_, err := f.Messages(t.Context(), "t")

		var known *wire.CommandError
		if !errors.As(err, &known) || known.Code != test.code || known.Detail != test.detail {
			t.Errorf("%s: %v", name, err)
		}
	}

	f := newFake(t, home(t), nil)

	var known *wire.CommandError
	if err := f.ResolveApproval(t.Context(), "a", wire.Once); !errors.As(err, &known) || known.Code != wire.NotFound {
		t.Errorf("an approval nobody asked for: %v", err)
	}
}

func TestTheKeyIsReadFromHermesEachTime(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	f := newFake(t, dir, func(*http.Request) (int, string) { return http.StatusOK, "{}" })

	for env, want := range map[string]string{
		"A=1\nAPI_SERVER_KEY=abc123\n":       "abc123",
		"export API_SERVER_KEY=\"q u\"\r\n":  "q u",
		" API_SERVER_KEY = 'x'\nother=1":     "x",
		"API_SERVER_KEY=1\nAPI_SERVER_KEY=2": "1",
		"API_SERVER_KEY=\nOTHER=1":           "",
		"OTHER=1\n":                          "",
		"MY_API_SERVER_KEY=1\n":              "",
	} {
		if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(env), 0o600); err != nil {
			t.Fatal(err)
		}

		before := len(f.calls)
		_, err := f.ListThreads(t.Context())

		if want == "" {
			var known *wire.CommandError
			if !errors.As(err, &known) || known.Code != wire.HarnessUnavailable || len(f.calls) != before {
				t.Errorf("%q: %v", env, err)
			}

			continue
		}

		if err != nil || f.calls[before].Header.Get("Authorization") != "Bearer "+want {
			t.Errorf("%q: %v, want %q", env, err, want)
		}
	}
}
