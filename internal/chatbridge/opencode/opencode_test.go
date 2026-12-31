package opencode

import (
	"encoding/json"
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

const (
	succeeded   = "session.execution.succeeded"
	interrupted = `session.execution.interrupted {"sessionID":"t","reason":"user"}`
	lost        = "TurnFailed OpenCode lost the turn when it started anew"
)

func rows(rows ...string) string {
	slices.Reverse(rows)

	return `{"data":[` + strings.Join(rows, ",") + `]}`
}

func ask(id, sessionID string) string {
	return `{"id":"` + id + `","sessionID":"` + sessionID + `","action":"shell","resources":["ls"],"save":["ls"]}`
}

func TestEachMessageHasATurnOfItsOwn(t *testing.T) {
	t.Parallel()

	withFake(t, func(f *fake) {
		first, second := f.send(commandID), f.send(secondID)

		// OpenCode has one end for both.
		f.says(takes(first), answers("one"), takes(second), answers("two"), succeeded)
		f.wants("BridgeStatus connected", "TurnStarted", "TurnStarted", "TurnCompleted one", "TurnCompleted two")

		want := `POST /api/session/t/prompt {"delivery":"queue","id":"msg_6b3f0f8e5c1a4d7e9a5e0d6c1c1f0a01","text":"private"}`
		if got := f.changed(); len(got) != 2 || got[0] != want {
			f.t.Errorf("asked %q", got)
		}
	})
}

func TestAStopLeavesWhatWaits(t *testing.T) {
	t.Parallel()

	withFake(t, func(f *fake) {
		first, second := f.send(commandID), f.send(secondID)
		f.says(takes(first))

		if err := f.Abort(f.t.Context(), "t", first); err != nil {
			f.t.Fatal(err)
		}

		f.says(interrupted)

		want := []string{"POST /api/session/t/interrupt", `PATCH /api/session/t/inbox/` + second + ` {"delivery":"steer"}`}
		if got := f.changed()[2:]; !slices.Equal(got, want) {
			f.t.Errorf("asked %q, want %q", got, want)
		}

		f.says(takes(second), answers("two"), succeeded)
		f.wants("BridgeStatus connected", "TurnStarted", "TurnStarted", "TurnAborted", "TurnCompleted two")

		var refused *wire.CommandError

		third := f.send(commandID)
		f.says(takes(third))

		if err := f.Abort(f.t.Context(), "t", second); !errors.As(err, &refused) || refused.Code != wire.NotFound {
			f.t.Errorf("a turn that is over: %v", err)
		}
	})
}

func TestAMessageThatWaitsIsTakenBack(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		then []string
		want string
	}{
		"in time":  {[]string{`session.inbox.cancelled {"sessionID":"t","inboxID":"` + idOf(secondID) + `"}`}, "DELETE /api/session/t/inbox/" + idOf(secondID)},
		"too late": {[]string{takes(idOf(secondID)), interrupted}, "POST /api/session/t/interrupt"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			withFake(t, func(f *fake) {
				first, second := f.send(commandID), f.send(secondID)
				f.says(takes(first))

				if err := f.Abort(f.t.Context(), "t", second); err != nil {
					f.t.Fatal(err)
				}

				f.says(test.then...)

				if got := f.changed(); got[len(got)-1] != test.want {
					f.t.Errorf("asked %q", got)
				}

				if got := f.sent(); got[len(got)-1] != "TurnAborted" {
					f.t.Errorf("sent %q", got)
				}
			})
		})
	}
}

func TestAStopReachesTheAgentsOfATurn(t *testing.T) {
	t.Parallel()

	withFake(t, func(f *fake) {
		first := f.send(commandID)
		f.says(takes(first), `session.execution.started {"sessionID":"helper"}`, succeeded)
		f.wants("BridgeStatus connected", "TurnStarted")

		if err := f.Abort(f.t.Context(), "t", first); err != nil {
			f.t.Fatal(err)
		}

		f.wants("TurnAborted")

		if got := f.changed()[1:]; !slices.Equal(got, []string{"POST /api/session/t/interrupt", "POST /api/session/helper/interrupt"}) {
			f.t.Errorf("asked %q", got)
		}
	})
}

func TestApprovals(t *testing.T) {
	t.Parallel()

	withFake(t, func(f *fake) {
		f.says(takes(f.send(commandID)), "permission.asked "+ask("p1", "helper"), "permission.asked "+ask("p2", "other"))
		f.wants("BridgeStatus connected", "TurnStarted", "ApprovalRequested ls [once always deny]")

		if err := f.ResolveApproval(f.t.Context(), "p2", wire.Once); err == nil {
			f.t.Error("a session of no thread has an answer")
		}

		if err := f.ResolveApproval(f.t.Context(), "p1", wire.Deny); err != nil {
			f.t.Fatal(err)
		}

		// With a reason, OpenCode goes on.
		want := `POST /api/session/helper/permission/p1/reply {"decision":"reject","message":"` + refused + `"}`
		if got := f.changed(); got[len(got)-1] != want {
			f.t.Errorf("asked %q", got)
		}

		f.says(`permission.replied {"sessionID":"helper","requestID":"p1","reply":"reject"}`)
		f.wants("ApprovalSettled deny")

		// One that nobody answered when its turn ends.
		f.says("permission.asked "+ask("p3", "t"), interrupted)
		f.wants("ApprovalRequested ls [once always deny]", "ApprovalSettled <nil>", "TurnAborted")
	})
}

func TestAFormIsRefused(t *testing.T) {
	t.Parallel()

	withFake(t, func(f *fake) {
		f.says(`form.created {"form":{"id":"f1","sessionID":"t"}}`, `form.created {"form":{"id":"f2","sessionID":"other"}}`)

		if got := f.changed(); !slices.Equal(got, []string{"DELETE /api/session/t/form/f1"}) {
			f.t.Errorf("asked %q", got)
		}
	})
}

func TestWhatOthersDoIsNotTold(t *testing.T) {
	t.Parallel()

	withFake(t, func(f *fake) {
		f.says(`session.inbox.delivered {"sessionID":"other","inboxID":"m"}`, `session.text.delta {"sessionID":"other","delta":"x"}`)
		f.wants("BridgeStatus connected")

		if _, err := f.Send(f.t.Context(), "other", "private", commandID); err == nil || len(f.changed()) > 0 {
			f.t.Errorf("wrote into a session of no thread: %v", err)
		}
	})
}

func TestAfterACrashNothingOldRuns(t *testing.T) {
	t.Parallel()

	withFake(t, func(f *fake) {
		first, second := f.send(commandID), f.send(secondID)
		f.says(takes(first))
		f.sent()

		f.set("GET /api/session/t/message", rows(`{"id":"`+first+`","type":"user"}`))
		f.breaks(errRefused)
		f.wants("BridgeStatus harness-unavailable")
		f.breaks(nil)
		time.Sleep(10 * time.Second)
		f.wants(lost, lost, "BridgeStatus connected")

		if got := f.changed()[2:]; !slices.Equal(got, []string{"DELETE /api/session/t/inbox/" + second}) {
			f.t.Errorf("asked %q", got)
		}
	})
}

// TestABreakLosesNothing has the stream break while OpenCode goes on.
func TestABreakLosesNothing(t *testing.T) {
	t.Parallel()

	member := func(id string) string { return `{"id":"` + id + `","type":"user","time":{"created":1}}` }
	said := func(text string) string {
		return `{"id":"a","type":"assistant","content":[{"type":"text","text":"` + text + `"}],"tokens":{"input":1}}`
	}
	idle := func(outcome string) string { return `{"id":"i","type":"idle","outcome":"` + outcome + `"}` }
	first, second := idOf(commandID), idOf(secondID)

	for name, test := range map[string]struct {
		rows   []string
		active string
		want   []string
	}{
		"both ended": {[]string{member(first), said("one"), member(second), said("two"), idle("succeeded")}, `{}`, []string{"TurnCompleted one", "TurnCompleted two"}},
		"the first ended": {
			[]string{member(first), said("one"), member(second)},
			`{"t":{}}`,
			[]string{"TurnCompleted one"},
		},
		"it failed": {
			[]string{member(first), `{"id":"a","type":"assistant","error":{"message":"no"}}`, idle("failed"), member(second), idle("interrupted")},
			`{}`,
			[]string{"TurnFailed no", "TurnAborted"},
		},
		"it goes on after a report": {
			[]string{member(first), said("one"), idle("succeeded"), `{"id":"s","type":"synthetic"}`, said("more"), idle("succeeded"), member(second)},
			`{"t":{}}`,
			[]string{"TurnCompleted more"},
		},
		"both go on": {[]string{member(first)}, `{"t":{}}`, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			withFake(t, func(f *fake) {
				f.send(commandID)
				f.send(secondID)
				f.says(takes(first))
				f.sent()

				f.set("GET /api/session/t/message", rows(test.rows...))
				f.set("GET /api/session/active", `{"data":`+test.active+`}`)
				f.breaks(nil)
				time.Sleep(5 * time.Second)
				f.wants(append(append([]string{"BridgeStatus harness-unavailable"}, test.want...), "BridgeStatus connected")...)
			})
		})
	}
}

// TestATurnWithAGapEndsAsItsHistorySays has text of a turn missed.
func TestATurnWithAGapEndsAsItsHistorySays(t *testing.T) {
	t.Parallel()

	withFake(t, func(f *fake) {
		first := f.send(commandID)
		f.says(takes(first))

		message := `{"id":"` + first + `","type":"user"}`
		f.set("GET /api/session/t/message", rows(message))
		f.set("GET /api/session/active", `{"data":{"t":{}}}`)
		f.breaks(nil)
		time.Sleep(5 * time.Second)
		f.sent()

		f.set("GET /api/session/t/message", rows(message, `{"id":"a","type":"assistant","content":[{"type":"text","text":"all of it"}]}`, `{"id":"i","type":"idle","outcome":"succeeded"}`))
		f.set("GET /api/session/active", `{"data":{}}`)
		f.says(succeeded)
		f.wants("TurnCompleted all of it")
	})
}

func TestATurnThatNobodyWorksOnGetsAnEnd(t *testing.T) {
	t.Parallel()

	withFake(t, func(f *fake) {
		f.says(takes(f.send(commandID)))
		f.set("GET /api/session/active", `{"data":{"t":{}}}`)

		beat := func() {
			for range 10 {
				time.Sleep(15 * time.Second)

				_, _ = io.WriteString(f.stream, ": heartbeat\n\n")

				synctest.Wait()
			}
		}

		beat() // a tool that takes long
		f.wants("BridgeStatus connected", "TurnStarted")

		f.set("GET /api/session/active", `{"data":{}}`)
		beat()
		f.wants(lost)
	})
}

func TestOpenCodeThatStaysAway(t *testing.T) {
	t.Parallel()

	withFake(t, func(f *fake) {
		f.says(takes(f.send(commandID)))
		f.sent()
		f.breaks(errRefused)
		time.Sleep(50 * time.Second)
		f.wants("BridgeStatus harness-unavailable")

		if f.Ready() {
			f.t.Error("it is ready")
		}

		time.Sleep(20 * time.Second)
		f.wants("TurnFailed OpenCode stopped answering before the turn ended")

		if said := f.log.String(); strings.Count(said, "OpenCode is not ready") != 1 {
			f.t.Errorf("logged %q", said)
		}
	})
}

func TestASilentStreamIsOpenedAnew(t *testing.T) {
	t.Parallel()

	withFake(t, func(f *fake) {
		time.Sleep(70 * time.Second)
		f.wants("BridgeStatus connected", "BridgeStatus harness-unavailable", "BridgeStatus connected")
	})
}

func TestMessagesFromBeforeAStartAreTakenBack(t *testing.T) {
	t.Parallel()

	withFake(t, func(f *fake) {
		f.set("GET /api/session/t/inbox", `{"data":[{"id":"`+idOf(secondID)+`"},{"id":"msg_2c97ee746001ECBlqHqR1WIdd3"}]}`)
		f.send(commandID)

		// The other one is OpenCode's own.
		if got := f.changed(); len(got) != 2 || got[0] != "DELETE /api/session/t/inbox/"+idOf(secondID) {
			f.t.Errorf("asked %q", got)
		}
	})
}

func TestARefusedMessageStartsNothing(t *testing.T) {
	t.Parallel()

	withFake(t, func(f *fake) {
		f.sent()

		f.statuses["POST /api/session/t/prompt"] = http.StatusNotFound

		var refused *wire.CommandError
		if _, err := f.Send(f.t.Context(), "t", "private", commandID); !errors.As(err, &refused) || refused.Code != wire.NotFound {
			f.t.Errorf("sent: %v", err)
		}

		f.wants()
	})
}

func TestAWrongPasswordIsSaid(t *testing.T) {
	t.Parallel()

	withFake(t, func(f *fake) {
		f.mu.Lock()
		f.statuses["GET /api/permission/request"] = http.StatusUnauthorized
		f.mu.Unlock()
		f.breaks(nil)
		time.Sleep(5 * time.Second)

		if said := f.log.String(); !strings.Contains(said, "OpenCode does not take the password") {
			f.t.Errorf("logged %q", said)
		}
	})
}

func TestThreadsAndTheirHistory(t *testing.T) {
	t.Parallel()

	withFake(t, func(f *fake) {
		f.set("POST /api/session", `{"data":{"id":"new"}}`)
		f.set("GET /api/session", `{"data":[
			{"id":"old","metadata":{"musher":"chat"},"time":{"created":1000000000000,"updated":1000000000001}},{"id":"other","time":{"updated":9000000000000}},
			{"id":"late","title":"T","metadata":{"musher":"chat"},"time":{"created":1000000000000,"updated":1700000000000}}]}`)
		f.set("GET /api/session/t/message", rows(
			`{"id":"m1","type":"user","text":"hi","time":{"created":1700000000000}}`, `{"id":"m2","type":"model-switched"}`,
			`{"id":"m3","type":"assistant","content":[{"type":"text","text":"a"},{"type":"tool","id":"c","name":"read","state":{"content":[{"type":"text","text":"out"}]}}]}`,
			`{"id":"m4","type":"assistant","content":[{"type":"tool","id":"c","name":"shell","state":{"error":{"message":"no"}}}]}`,
			`{"id":"m5","type":"synthetic","text":"r","metadata":{"source":"subagent"}}`, `{"id":"m6","type":"idle"}`))

		id, err := f.CreateThread(f.t.Context())
		if err != nil || id != "new" || !strings.Contains(f.changed()[0], `"permissions":[{"action":"question","effect":"deny","resource":"*"}]`) {
			f.t.Errorf("made %q, %v, with %q", id, err, f.changed())
		}

		threads, err := f.ListThreads(f.t.Context())
		if err != nil || len(threads) != 2 || threads[0].ID != "late" || *threads[0].UpdatedAt != "2023-11-14T22:13:20.000Z" || threads[1].Title != nil {
			f.t.Errorf("has %+v, %v", threads, err)
		}

		messages, err := f.Messages(f.t.Context(), "t")
		if err != nil {
			f.t.Fatal(err)
		}

		text, err := json.Marshal(messages)

		want := `[{"createdAt":"2023-11-14T22:13:20.000Z","id":"m1","note":null,"origin":"member","role":"user","text":"hi"},` +
			`{"createdAt":null,"id":"m3","role":"assistant","text":"a"},{"createdAt":null,"id":"m3/c","role":"tool","text":"out","toolName":"read"},` +
			`{"createdAt":null,"id":"m4/c","role":"tool","text":"no","toolName":"shell"},` +
			`{"createdAt":null,"id":"m5","note":"subagent","origin":"harness","role":"user","text":"r"}]`
		if err != nil || string(text) != want {
			f.t.Errorf("read %s, %v", text, err)
		}
	})
}
