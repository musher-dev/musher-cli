package relay_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/musher-dev/musher-cli/internal/chatbridge/relay"
	"github.com/musher-dev/musher-cli/internal/chatbridge/wire"
	"github.com/musher-dev/musher-cli/internal/testutil/bridgetest"
)

const secretText = "SECRET-TEXT"

var turn = wire.Turn{ThreadID: "t", TurnID: "r"}

func aborted() wire.Event { return &wire.TurnAborted{Turn: turn} }

func delta() wire.Event { return &wire.MessageDelta{Turn: turn, Text: secretText} }

func answered(result *wire.Outcome) *wire.CommandResult {
	return &wire.CommandResult{CommandID: uuid.NewString(), OK: true, Result: result}
}

type bench struct {
	*relay.Relay

	t      *testing.T
	server *bridgetest.Relay
	log    *bridgetest.Log
}

func newBench(t *testing.T, answers ...bridgetest.Answer) *bench {
	t.Helper()

	server, log := bridgetest.NewRelay(t, answers...), &bridgetest.Log{}

	return &bench{
		Relay: relay.New(&relay.Options{
			Base: bridgetest.Base, Key: bridgetest.Key, Harness: "hermes", Version: "1.2.3", Say: log.Say, Transport: server,
		}),
		t: t, server: server, log: log,
	}
}

func (b *bench) emit(events ...wire.Event) {
	for _, event := range events {
		b.Emit(event)
	}
}

// posted are the sequence numbers of each batch.
func (b *bench) posted() [][]int {
	b.t.Helper()

	var batches [][]int

	calls := b.server.Calls()
	for index := range calls {
		var seqs []int
		for _, event := range calls[index].Events(b.t) {
			seqs = append(seqs, int(event["seq"].(float64)))
		}

		batches = append(batches, seqs)
	}

	return batches
}

// waits are the times between the requests.
func (b *bench) waits() []time.Duration {
	var waits []time.Duration

	calls := b.server.Calls()
	for index := 1; index < len(calls); index++ {
		waits = append(waits, calls[index].At.Sub(calls[index-1].At))
	}

	return waits
}

func (b *bench) saidNothingPrivate() {
	b.t.Helper()

	for _, private := range []string{secretText, bridgetest.Key} {
		if strings.Contains(b.log.String(), private) {
			b.t.Errorf("%q was logged: %s", private, b.log)
		}
	}
}

// wantNear checks waits that chance moves by 20%.
func wantNear(t *testing.T, got []time.Duration, want ...time.Duration) {
	t.Helper()

	if len(got) < len(want) {
		t.Fatalf("%d waits, want %d: %v", len(got), len(want), got)
	}

	for index, near := range want {
		if off := got[index] - near; off < -near/5-time.Millisecond || off > near/5+time.Millisecond {
			t.Errorf("wait %d was %s, want about %s", index+1, got[index], near)
		}
	}
}

func TestABatchIsAsTheContractSays(t *testing.T) {
	t.Parallel()

	b := newBench(t, bridgetest.Status(http.StatusNoContent))
	b.emit(&wire.BridgeStatus{State: wire.Connected}, aborted())
	b.Drain(t.Context())

	calls := b.server.Calls()
	if len(calls) != 1 {
		t.Fatalf("%d requests", len(calls))
	}

	request := calls[0].Request
	if got := request.Method + " " + request.URL.String(); got != "POST "+bridgetest.Base+"/events" {
		t.Errorf("request %s", got)
	}

	for name, want := range map[string]string{
		"Authorization": "Bearer " + bridgetest.Key,
		"Content-Type":  "application/json",
		"User-Agent":    "musher-chat-bridge/1.2.3 (hermes)",
	} {
		if got := request.Header.Get(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}

	var body map[string]any
	if err := json.Unmarshal(calls[0].Body, &body); err != nil {
		t.Fatal(err)
	}

	if body["harness"] != "hermes" || body["bridgeVersion"] != "1.2.3" || uuid.Validate(body["instance"].(string)) != nil {
		t.Errorf("body = %.200s", calls[0].Body)
	}

	if b.log.String() != "" {
		t.Errorf("logged %q", b.log)
	}
}

func TestARedirectIsNotFollowed(t *testing.T) {
	t.Parallel()

	b := newBench(t, func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusTemporaryRedirect, Header: http.Header{"Location": {"https://elsewhere.example.test/"}}, Body: http.NoBody,
		}, nil
	})
	b.emit(aborted())
	b.Drain(t.Context())

	if calls := b.server.Calls(); len(calls) != 1 || calls[0].Request.URL.Host != "relay.example.test" {
		t.Errorf("%d requests", len(calls))
	}
}

func TestStreamedTextIsGivenUpFirst(t *testing.T) {
	t.Parallel()

	b := newBench(t, bridgetest.Status(http.StatusNoContent))
	b.emit(&wire.TurnStarted{Turn: turn, CommandID: uuid.NewString()})

	for range 2010 {
		b.emit(delta())
	}

	b.emit(&wire.TurnCompleted{Turn: turn})
	b.Drain(t.Context())

	var kinds []string

	calls := b.server.Calls()
	for index := range calls {
		for _, event := range calls[index].Events(t) {
			kinds = append(kinds, event["type"].(string))
		}
	}

	if len(kinds) != 2000 || kinds[0] != "turn.started" || kinds[1999] != "turn.completed" {
		t.Errorf("%d events, from %s to %s", len(kinds), kinds[0], kinds[len(kinds)-1])
	}
}

func TestWhatAMemberWaitsForIsNeverGivenUp(t *testing.T) {
	t.Parallel()

	b := newBench(t, bridgetest.Status(http.StatusNoContent))
	b.emit(answered(&wire.Outcome{}), &wire.TurnFailed{Turn: turn, Problem: wire.Problem{Code: wire.HarnessError}})

	for range 2000 {
		b.emit(&wire.ToolStarted{ThreadID: "t"})
	}

	b.Drain(t.Context())

	if got := b.posted(); len(got) != 20 || got[0][0] != 1 || got[0][1] != 2 || got[0][2] != 5 {
		t.Errorf("sent %v", got[0])
	}

	only := newBench(t, bridgetest.Status(http.StatusNoContent))
	for range 2005 {
		only.emit(aborted())
	}

	only.Drain(t.Context())

	if got := only.posted(); len(got) != 21 || len(got[20]) != 5 {
		t.Errorf("%d batches", len(got))
	}
}

func TestAnEventThatNamesNothingIsNotSent(t *testing.T) {
	t.Parallel()

	b := newBench(t, bridgetest.Status(http.StatusNoContent))
	b.emit(&wire.TurnAborted{ThreadID: "t", TurnID: strings.Repeat("x", 257)}, aborted())
	b.Drain(t.Context())

	if got := b.posted(); len(got) != 1 || len(got[0]) != 1 || got[0][0] != 1 {
		t.Errorf("sent %v", got)
	}

	if !strings.Contains(b.log.String(), "Dropped an event (turn.aborted)") {
		t.Errorf("logged %q", b.log)
	}
}
