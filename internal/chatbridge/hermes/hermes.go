// Package hermes drives a Hermes agent for the chat bridge, through the API server that
// Hermes has on the loopback address. A thread is a Hermes session, and a turn is a run.
package hermes

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"path/filepath"
	"sync"
	"time"

	"github.com/musher-dev/musher-cli/internal/backoff"
	"github.com/musher-dev/musher-cli/internal/chatbridge/link"
	"github.com/musher-dev/musher-cli/internal/chatbridge/loose"
	"github.com/musher-dev/musher-cli/internal/chatbridge/wire"
)

// Name is what the relay calls this harness.
const Name = "hermes"

const (
	// checkEvery is how often a harness that answers is asked whether it still does.
	checkEvery = 10 * time.Second
	// slowestStart is the longest wait between the tries to find a harness.
	slowestStart = 5 * time.Second
	// missed is how many checks in a row may have no good answer. A harness that is
	// busy misses one.
	missed = 3
	// startingFor is how long a command waits for a Hermes that is still starting. The
	// relay gives a command up after 30 seconds, and one that ran after that would
	// surprise the member who was told that it had failed.
	startingFor = 20 * time.Second
)

// Options say which Hermes, and what to do with what it says.
type Options struct {
	// Home is HERMES_HOME.
	Home string
	// Briefing is the file that has the agent's briefing, when it was given one. "" is none.
	Briefing string

	Emit func(event wire.Event)
	// Say tells the person who reads the log about trouble. It never gets a text of a
	// conversation.
	Say func(line string)
	// Transport is for tests. Nil is a connection of the driver's own.
	Transport http.RoundTripper
}

// Hermes is a driver of the chat bridge.
type Hermes struct {
	api  *api
	emit func(event wire.Event)
	say  func(line string)
	runs *runs
	told *told
	// turns are given to Run, which follows them.
	turns chan turn
	// doubt asks for a check at once.
	doubt chan struct{}

	mu        sync.Mutex
	ready     bool
	approvals map[string]approval
}

// turn is a run that this bridge started.
type turn struct {
	wire.Turn

	// before is the session as it was. A turn's own usage is what it added.
	before loose.Object
}

// approval is a run that waits for a person.
type approval struct {
	turnID string
	// generation is Hermes's own, and goes back as it came.
	generation any
}

// New makes a driver, and asks Hermes nothing yet.
func New(options *Options) *Hermes {
	return &Hermes{
		api:       newAPI(filepath.Join(options.Home, ".env"), options.Transport),
		emit:      options.Emit,
		say:       options.Say,
		runs:      openRuns(filepath.Join(options.Home, "musher-chat-bridge", "hermes-runs.json"), options.Say),
		told:      &told{path: options.Briefing},
		turns:     make(chan turn),
		doubt:     make(chan struct{}, 1),
		approvals: map[string]approval{},
	}
}

// Ready reports whether Hermes answers.
func (h *Hermes) Ready() bool {
	h.mu.Lock()
	defer h.mu.Unlock()

	return h.ready
}

// Run watches whether Hermes answers, and follows the turns that Send starts. It returns
// after ctx has ended, when each turn has an end.
func (h *Hermes) Run(ctx context.Context) {
	var working sync.WaitGroup
	defer working.Wait()

	working.Go(func() { h.watch(ctx) })

	for {
		select {
		case <-ctx.Done():
			return
		case started := <-h.turns:
			working.Go(func() { h.follow(ctx, started) })
		}
	}
}

// watch keeps ready as Hermes is.
func (h *Hermes) watch(ctx context.Context) {
	// Hermes starts beside the bridge, and takes longer.
	trouble := link.NewTrouble(h.say, "not asked yet")
	failures := 0

	for {
		err := h.api.check(ctx)
		if ctx.Err() != nil {
			return
		}

		wait := checkEvery

		switch {
		case err == nil:
			failures = 0

			trouble.Over("Connected to Hermes")
			h.become(true)
		case h.Ready() && !isUnreachable(err) && failures+1 < missed:
			failures++
		default:
			if h.become(false) {
				failures = 0
			}

			failures++
			wait = min(backoff.BridgeStream.Delay(failures, 0), slowestStart)

			trouble.Begins("down", "Hermes does not answer: "+wire.Clip(err.Error(), 120)+". Trying again")
		}

		h.rest(ctx, wait)
	}
}

// rest waits until the next check, or until something raises a doubt.
func (h *Hermes) rest(ctx context.Context, wait time.Duration) {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()

	select {
	case <-ctx.Done():
	case <-h.doubt:
	}
}

// doubted has the next check made at once, because a request found no harness.
func (h *Hermes) doubted() {
	if !h.Ready() {
		return
	}

	select {
	case h.doubt <- struct{}{}:
	default:
	}
}

// become notes whether Hermes answers, and tells the relay when that changed.
func (h *Hermes) become(ready bool) (changed bool) {
	h.mu.Lock()
	changed = h.ready != ready
	h.ready = ready
	h.mu.Unlock()

	switch {
	case changed && ready:
		h.emit(&wire.BridgeStatus{State: wire.Connected})
	case changed:
		h.emit(&wire.BridgeStatus{State: wire.Unavailable})
	}

	return changed
}

// call makes a request of a command.
//
// Hermes listens a little before it takes messages, and until then it refuses them
// without keeping any. That is waited for here, so that a member who writes just after a
// restart gets a late answer and no error.
func (h *Hermes) call(ctx context.Context, request *request) (loose.Object, error) {
	until := time.Now().Add(startingFor)

	for {
		answer, err := h.api.call(ctx, request)
		if isUnreachable(err) {
			h.doubted()
		}

		var refused *notYetError
		if !errors.As(err, &refused) {
			return answer, err
		}

		if !time.Now().Before(until) {
			return nil, wire.Refuse(wire.HarnessUnavailable, refused.Error())
		}

		if err := backoff.Sleep(ctx, backoff.BridgeStarting.Delay(1, 0)); err != nil {
			return nil, err //nolint:wrapcheck // the command is over
		}
	}
}

// CreateThread opens a session.
func (h *Hermes) CreateThread(ctx context.Context) (threadID string, err error) {
	answer, err := h.call(ctx, &request{method: http.MethodPost, path: "/api/sessions", body: map[string]any{}})
	if err != nil {
		return "", err
	}

	for _, row := range []loose.Object{answer.Object("session"), answer} {
		if id := row.Text("id"); id != nil {
			return *id, nil
		}
	}

	return "", wire.Refuse(wire.HarnessError, "POST /api/sessions returned no id")
}

// ListThreads has the sessions of the API server, in the order of Hermes.
func (h *Hermes) ListThreads(ctx context.Context) ([]wire.ThreadSummary, error) {
	answer, err := h.call(ctx, &request{method: http.MethodGet, path: "/api/sessions", query: "source=api_server&limit=200"})
	if err != nil {
		return nil, err
	}

	rows := answer.Rows("data", "sessions")
	threads := make([]wire.ThreadSummary, 0, len(rows))

	for _, row := range rows {
		threads = append(threads, threadOf(row))
	}

	return threads, nil
}

// Messages is the history of a thread.
func (h *Hermes) Messages(ctx context.Context, threadID string) ([]wire.ThreadMessage, error) {
	if _, err := h.own(ctx, threadID); err != nil {
		return nil, err
	}

	answer, err := h.call(ctx, &request{
		method: http.MethodGet, path: sessionPath(threadID) + "/messages", query: "limit=200&order=oldest",
	})
	if err != nil {
		return nil, err
	}

	return messagesOf(answer), nil
}

// Abort stops a run.
func (h *Hermes) Abort(ctx context.Context, threadID, turnID string) error {
	if _, err := h.own(ctx, threadID); err != nil {
		return err
	}

	return h.stop(ctx, turnID)
}

func (h *Hermes) stop(ctx context.Context, turnID string) error {
	_, err := h.call(ctx, &request{method: http.MethodPost, path: runPath(turnID) + "/stop", body: map[string]any{}})

	return err
}

// ResolveApproval answers a run that waits for a person.
func (h *Hermes) ResolveApproval(ctx context.Context, approvalID string, choice wire.Choice) error {
	h.mu.Lock()
	held, ok := h.approvals[approvalID]
	h.mu.Unlock()

	if !ok {
		return wire.Refuse(wire.NotFound, "no such approval")
	}

	_, err := h.call(ctx, &request{method: http.MethodPost, path: runPath(held.turnID) + "/approval", body: map[string]any{
		"request_id": approvalID, "execution_generation": held.generation, "choice": choice,
	}})
	if err != nil {
		return err
	}

	h.mu.Lock()
	delete(h.approvals, approvalID)
	h.mu.Unlock()

	return nil
}

// Send starts a run. Hermes starts only one for a commandID.
func (h *Hermes) Send(ctx context.Context, threadID, text, commandID string) (turnID string, err error) {
	before, err := h.own(ctx, threadID)
	if err != nil {
		return "", err
	}

	if discardErr := h.discardLost(ctx, threadID); discardErr != nil {
		return "", discardErr
	}

	body := map[string]any{"input": text, "session_id": threadID}

	briefing, err := h.told.text()
	if err != nil {
		return "", err
	}

	if briefing != "" {
		body["instructions"] = briefing
	}

	answer, err := h.call(ctx, &request{
		method: http.MethodPost, path: "/v1/runs", body: body, idempotencyKey: commandID,
	})
	if err != nil {
		return "", err
	}

	id := answer.Text("run_id")
	if id == nil {
		return "", wire.Refuse(wire.HarnessError, "POST /v1/runs returned no run id")
	}

	started := turn{wire.Turn{ThreadID: threadID, TurnID: *id}, before}

	h.runs.add(*id, threadID)
	h.emit(&wire.TurnStarted{Turn: started.Turn, CommandID: commandID})

	select {
	case h.turns <- started:
	case <-ctx.Done():
		h.fail(started, errStopped)
	}

	return *id, nil
}

// own is the row of a session that the API server made. The sessions of a messaging
// platform are none of the chat's threads.
func (h *Hermes) own(ctx context.Context, threadID string) (loose.Object, error) {
	row, err := h.session(ctx, threadID)

	var known *wire.CommandError
	if err != nil && (!errors.As(err, &known) || known.Code != wire.NotFound) {
		return nil, err
	}

	source := row.Text("source")
	if row == nil || (source != nil && *source != "api_server") {
		return nil, wire.Refuse(wire.NotFound, "no such thread")
	}

	return row, nil
}

func (h *Hermes) session(ctx context.Context, threadID string) (loose.Object, error) {
	answer, err := h.call(ctx, &request{method: http.MethodGet, path: sessionPath(threadID)})
	if err != nil {
		return nil, err
	}

	return sessionOf(answer, threadID), nil
}

// discardLost clears a thread that Hermes blocks.
//
// Hermes marks a run that it lost in a restart as unknown, and blocks the thread until a
// client discards it. A message that was sent meanwhile is queued, and would run once
// the thread is clear, long after the member was told that it failed. So the queued runs
// are stopped first, and only then are the lost ones discarded. Nothing old runs: the
// member decides whether to ask again.
func (h *Hermes) discardLost(ctx context.Context, threadID string) error {
	var (
		queued []string
		lost   = map[string]loose.Object{}
	)

	for _, turnID := range h.runs.of(threadID) {
		run, err := h.call(ctx, &request{method: http.MethodGet, path: runPath(turnID)})

		var known *wire.CommandError
		if errors.As(err, &known) && known.Code == wire.NotFound {
			h.runs.forget(turnID)

			continue
		}

		if err != nil {
			return err
		}

		status := run.Text("status")
		if status == nil {
			continue
		}

		switch {
		case *status == "unknown":
			lost[turnID] = run
		case *status == "queued":
			queued = append(queued, turnID)
		case hasEnded(*status):
			h.runs.forget(turnID)
		}
	}

	// A run that is queued behind a live one only waits for its turn.
	if len(lost) == 0 {
		return nil
	}

	for _, turnID := range queued {
		if err := h.stop(ctx, turnID); err != nil {
			return err
		}

		h.runs.forget(turnID)
	}

	for turnID, run := range lost {
		_, err := h.call(ctx, &request{method: http.MethodPost, path: runPath(turnID) + "/resolve-unknown", body: map[string]any{
			"admission_id": run["admission_id"], "execution_generation": run["execution_generation"],
		}})
		if err != nil {
			return err
		}

		h.runs.forget(turnID)
	}

	h.say("Discarded runs that Hermes lost in a restart, and stopped those queued behind them")

	return nil
}

func sessionPath(threadID string) string { return "/api/sessions/" + url.PathEscape(threadID) }

func runPath(turnID string) string { return "/v1/runs/" + url.PathEscape(turnID) }
