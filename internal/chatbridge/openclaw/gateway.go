package openclaw

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"

	"github.com/musher-dev/musher-cli/internal/chatbridge/loose"
	"github.com/musher-dev/musher-cli/internal/chatbridge/wire"
	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
)

const (
	// address cannot be set: the bridge talks to a harness beside it, and to no other.
	address = "ws://127.0.0.1:18789"

	// protocol is the version of OpenClaw's protocol that this speaks.
	protocol = 4

	// methodEnter is the first request, which lets the bridge in.
	methodEnter = "connect"

	clientID   = "gateway-client"
	clientMode = "backend"
	role       = "operator"
	platform   = "linux"

	// challengeTimeout is how long a connection may wait for OpenClaw's first word.
	challengeTimeout = 30 * time.Second
	callTimeout      = time.Minute

	// checkEvery is how often a gateway is asked whether it still answers, and how long
	// it has for it.
	checkEvery = 10 * time.Second
	// missed is how many checks in a row may have no answer. One that is busy misses one.
	missed = 3

	// maxMessage is more than OpenClaw sends at once: its own client takes 25 MiB.
	maxMessage = 32 << 20

	maxDetail = 300
)

var (
	scopes = []string{"operator.read", "operator.write", "operator.approvals"}
	// OpenClaw chooses its tools by what a client says it can do, so these are fixed.
	capabilities = []string{"tool-events", "approvals", "chat-only-assistant-text"}
)

var (
	errClosed = errors.New("OpenClaw closed the connection")
	errSilent = errors.New("OpenClaw stopped answering")
	errLarge  = errors.New("OpenClaw sent a message over 32 MiB")
)

// refused is a request that OpenClaw answered with an error.
type refused struct {
	code, text string
	// isStarting means that OpenClaw is not ready for the method yet, and ran nothing.
	isStarting bool
}

// Error implements error.
func (r *refused) Error() string { return r.text }

func refusalOf(problem loose.Object) *refused {
	code := loose.Spelled(problem["code"], "")

	return &refused{
		code: code,
		text: wire.Clip(code+" "+loose.Spelled(problem["message"], ""), maxDetail),
		isStarting: code == "UNAVAILABLE" && problem["retryable"] == true &&
			strings.HasPrefix(loose.Value(problem.Object("details").Text("reason")), "startup-"),
	}
}

// credentials let the bridge in.
type credentials struct {
	password, version string
	device            *device
}

// gateway is one connection to OpenClaw that let the bridge in. It is not made again:
// what follows it is another one.
type gateway struct {
	conn *websocket.Conn

	mu sync.Mutex
	// waiting are the requests without an answer, by id. Nil is a connection that ended.
	waiting map[string]*waiting
}

// waiting is a request without an answer.
type waiting struct {
	// then is given a good answer before anything that came after it is read.
	then func(answer any)
	// done is closed when there is an answer or an error.
	done   chan struct{}
	answer any
	err    error
}

func newClient(carrier http.RoundTripper) *http.Client {
	if carrier == nil {
		// No proxy: the password goes to the loopback address and nowhere else.
		carrier = &http.Transport{DisableCompression: true}
	}

	return &http.Client{
		Transport: carrier,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return repoerrors.Errorf("OpenClaw may not send the bridge elsewhere")
		},
	}
}

// connect opens a connection and waits until OpenClaw lets the bridge in.
func connect(ctx context.Context, client *http.Client, who *credentials) (*gateway, error) {
	opening, cancel := context.WithTimeout(ctx, challengeTimeout)
	defer cancel()

	conn, _, err := websocket.Dial(opening, address, &websocket.DialOptions{HTTPClient: client}) //nolint:bodyclose // the library closes it
	if err != nil {
		return nil, unreachable(err)
	}

	conn.SetReadLimit(maxMessage)

	opened := &gateway{conn: conn, waiting: map[string]*waiting{}}
	if err := opened.enter(ctx, opening, who); err != nil {
		opened.close()

		return nil, err
	}

	return opened, nil
}

func unreachable(err error) error {
	var dialed *net.OpError
	if errors.As(err, &dialed) && dialed.Op == "dial" {
		return repoerrors.Errorf("nothing answers on its port")
	}

	if errors.Is(err, context.DeadlineExceeded) {
		return errSilent
	}

	return repoerrors.Errorf("open a connection: %w", err)
}

// enter answers OpenClaw's challenge, for which opening has the time.
func (g *gateway) enter(ctx, opening context.Context, who *credentials) error {
	challenge, err := g.until(opening, func(frame loose.Object) bool {
		return loose.Value(frame.Text("event")) == "connect.challenge"
	})
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	id := uuid.NewString()
	if writeErr := g.write(ctx, id, methodEnter, greeting(who, challenge.Object("payload"))); writeErr != nil {
		return writeErr
	}

	answer, err := g.until(ctx, func(frame loose.Object) bool {
		return loose.Value(frame.Text("type")) == "res" && loose.Value(frame.Text("id")) == id
	})
	if err != nil {
		return err
	}

	if !loose.IsTrue(answer["ok"]) {
		return refusalOf(answer.Object("error"))
	}

	return nil
}

func greeting(who *credentials, challenge loose.Object) map[string]any {
	nonce := loose.Spelled(challenge["nonce"], "")

	signedAt := time.Now().UnixMilli()
	if asked := challenge.Whole("ts"); asked != nil {
		signedAt = *asked
	}

	return map[string]any{
		"minProtocol": protocol, "maxProtocol": protocol,
		"client": map[string]any{"id": clientID, "version": who.version, "platform": platform, "mode": clientMode},
		"role":   role, "scopes": scopes, "caps": capabilities, "commands": []string{}, "permissions": map[string]any{},
		"auth":      map[string]any{"password": who.password},
		"userAgent": "musher-chat-bridge/" + who.version,
		"device": map[string]any{
			"id": who.device.id(), "publicKey": who.device.publicKey(), "signature": who.device.sign(nonce, signedAt),
			"signedAt": signedAt, "nonce": nonce,
		},
	}
}

// until reads up to the frame that is meant.
func (g *gateway) until(ctx context.Context, isMeant func(frame loose.Object) bool) (loose.Object, error) {
	for {
		frame, err := g.read(ctx)
		if err != nil {
			return nil, err
		}

		if isMeant(frame) {
			return frame, nil
		}
	}
}

// read is the next frame. One that is no object has no members. The connection does not
// outlast ctx.
func (g *gateway) read(ctx context.Context) (loose.Object, error) {
	_, text, err := g.conn.Read(ctx)
	if err == nil {
		frame, _ := loose.Parse(text)

		return frame, nil
	}

	switch status := websocket.CloseStatus(err); {
	case errors.Is(err, websocket.ErrMessageTooBig):
		return nil, errLarge
	case ctx.Err() != nil:
		return nil, errSilent
	case status > 0:
		// The words that may come with the number are OpenClaw's, and stay out of the log.
		return nil, repoerrors.Errorf("%w (%d)", errClosed, int(status))
	default:
		return nil, errClosed
	}
}

// write sends a request. It does not end with a command: a message that is cut short
// ends the connection for everyone.
func (g *gateway) write(ctx context.Context, id, method string, params map[string]any) error {
	text, err := json.Marshal(map[string]any{"type": "req", "id": id, "method": method, "params": params})
	if err != nil {
		return repoerrors.Errorf("write a request to OpenClaw: %w", err)
	}

	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), callTimeout)
	defer cancel()

	if err := g.conn.Write(ctx, websocket.MessageText, text); err != nil {
		return errGone
	}

	return nil
}

// errGone means that a request did not reach OpenClaw, so nothing ran.
var errGone = wire.Refuse(wire.HarnessUnavailable, "the OpenClaw gateway is not connected")

// ask makes a request and waits for its answer. then may be nil.
func (g *gateway) ask(ctx context.Context, method string, params map[string]any, then func(answer any)) (any, error) {
	id, asked := uuid.NewString(), &waiting{then: then, done: make(chan struct{})}

	g.mu.Lock()
	if g.waiting == nil {
		g.mu.Unlock()

		return nil, errGone
	}

	g.waiting[id] = asked
	g.mu.Unlock()

	if err := g.write(ctx, id, method, params); err != nil {
		g.take(id)

		return nil, err
	}

	limited, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	select {
	case <-asked.done:
	case <-limited.Done():
		if g.take(id) != nil {
			if ctx.Err() != nil {
				return nil, repoerrors.Errorf("%s: %w", method, ctx.Err())
			}

			return nil, repoerrors.Errorf("%s timed out", method)
		}

		// Its answer came just now.
		<-asked.done
	}

	return asked.answer, asked.err
}

// take is a request that waits, for the last time. It is nil for one that does not.
func (g *gateway) take(id string) *waiting {
	g.mu.Lock()
	defer g.mu.Unlock()

	asked := g.waiting[id]
	delete(g.waiting, id)

	return asked
}

// serve passes on answers and events until the connection ends, and says why it did.
func (g *gateway) serve(ctx context.Context, heard func(event string, payload loose.Object)) error {
	ctx, stop := context.WithCancelCause(ctx)

	var checking sync.WaitGroup

	checking.Go(func() { g.check(ctx, stop) })

	err := g.receive(ctx, heard)
	if errors.Is(context.Cause(ctx), errSilent) {
		err = errSilent
	}

	stop(err)
	g.close()
	checking.Wait()

	g.mu.Lock()
	left := g.waiting
	g.waiting = nil
	g.mu.Unlock()

	for _, asked := range left {
		asked.err = err
		close(asked.done)
	}

	return err
}

func (g *gateway) receive(ctx context.Context, heard func(event string, payload loose.Object)) error {
	for {
		frame, err := g.read(ctx)
		if err != nil {
			return err
		}

		switch loose.Value(frame.Text("type")) {
		case "event":
			heard(loose.Value(frame.Text("event")), frame.Object("payload"))
		case "res":
			g.answered(frame)
		}
	}
}

func (g *gateway) answered(frame loose.Object) {
	asked := g.take(loose.Value(frame.Text("id")))
	if asked == nil {
		return
	}

	if loose.IsTrue(frame["ok"]) {
		asked.answer = frame["payload"]

		if asked.then != nil {
			asked.then(asked.answer)
		}
	} else {
		asked.err = refusalOf(frame.Object("error"))
	}

	close(asked.done)
}

// check ends a connection that is open and does not answer. A program that hangs keeps
// its connections, so nothing else would tell.
func (g *gateway) check(ctx context.Context, stop context.CancelCauseFunc) {
	failures := 0

	for failures < missed {
		if failures == 0 {
			rest(ctx, checkEvery)
		}

		asking, cancel := context.WithTimeout(ctx, checkEvery)
		err := g.conn.Ping(asking)
		isLate := errors.Is(asking.Err(), context.DeadlineExceeded)

		cancel()

		switch {
		case err == nil:
			failures = 0
		case isLate:
			failures++
		default:
			// The connection is over, and whoever reads it knows why.
			return
		}
	}

	stop(errSilent)
}

func rest(ctx context.Context, wait time.Duration) {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()

	<-ctx.Done()
}

// close ends the connection at once. A polite end would wait for OpenClaw.
func (g *gateway) close() {
	_ = g.conn.CloseNow() //nolint:errcheck // it is over either way
}
