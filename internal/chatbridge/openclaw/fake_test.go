package openclaw

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/musher-dev/musher-cli/internal/testutil/bridgetest"
)

const password = "test-password"

var errRefused = &net.OpError{Op: "dial", Err: errors.New("connection refused")}

// call is one request that the fake got.
type call struct {
	Method string `json:"method"`
	Params any    `json:"params"`
}

// client is one connection to the fake.
type client struct {
	fake *fake
	conn *websocket.Conn
}

// fake is an OpenClaw. It serves real WebSockets, over pipes, so that a test in a bubble
// has the time to itself.
type fake struct {
	t   *testing.T
	log bridgetest.Log

	// answer makes the members of an answer: ok, payload and error. It runs on a
	// goroutine of its own. No answer is given for nil.
	answer func(from *client, asked call) map[string]any
	// admit answers the first request. Nil lets the bridge in.
	admit func() map[string]any
	// opens replaces what comes when a connection opens, which is the challenge.
	opens func(from *client)

	mu      sync.Mutex
	down    error
	hangs   bool
	calls   []call
	greeted []call
	clients []*client
	tries   int
}

func (f *fake) with(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()

	change()
}

// goDown refuses connections from now on, and ends those there are. With nil it takes
// them again.
func (f *fake) goDown(err error) {
	f.mu.Lock()
	clients := f.clients
	f.down, f.clients = err, nil
	f.mu.Unlock()

	if err != nil {
		for _, one := range clients {
			_ = one.conn.CloseNow()
		}
	}
}

// carrier carries requests to the fake, and closes it after the test.
func (f *fake) carrier() http.RoundTripper {
	listener := &pipes{conns: make(chan net.Conn), closed: make(chan struct{})}
	server := &http.Server{Handler: http.HandlerFunc(f.accept), ReadHeaderTimeout: time.Minute}

	go func() { _ = server.Serve(listener) }()

	carrier := &http.Transport{DialContext: func(ctx context.Context, _, address string) (net.Conn, error) {
		var down error

		f.with(func() { f.tries++; down = f.down })

		if address != "127.0.0.1:18789" {
			f.t.Errorf("dialed %s", address)
		}

		if down != nil {
			return nil, down
		}

		near, far := net.Pipe()

		select {
		case listener.conns <- far:
			return near, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}}

	f.t.Cleanup(func() {
		carrier.CloseIdleConnections()
		f.goDown(errRefused)

		_ = server.Close()
	})

	return carrier
}

type pipes struct {
	conns  chan net.Conn
	closed chan struct{}
	once   sync.Once
}

func (p *pipes) Accept() (net.Conn, error) {
	select {
	case conn := <-p.conns:
		return conn, nil
	case <-p.closed:
		return nil, net.ErrClosed
	}
}

func (p *pipes) Close() error {
	p.once.Do(func() { close(p.closed) })

	return nil
}

func (*pipes) Addr() net.Addr { return &net.TCPAddr{} }

func (f *fake) accept(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{OnPingReceived: func(context.Context, []byte) bool {
		var hangs bool

		f.with(func() { hangs = f.hangs })

		return !hangs
	}})
	if err != nil {
		f.t.Error(err)

		return
	}

	conn.SetReadLimit(-1)

	from := &client{fake: f, conn: conn}

	f.with(func() { f.clients = append(f.clients, from) })

	if f.opens != nil {
		f.opens(from)
	} else {
		from.event("connect.challenge", `{"nonce":"nonce-1","ts":1796600000000}`)
	}

	for {
		_, text, err := conn.Read(context.WithoutCancel(r.Context()))
		if err != nil {
			return
		}

		f.asked(from, text)
	}
}

func (f *fake) asked(from *client, text []byte) {
	var request struct {
		call

		ID string `json:"id"`
	}
	if err := json.Unmarshal(text, &request); err != nil {
		f.t.Errorf("%v: %.200s", err, text)

		return
	}

	var answer map[string]any

	give := func() {
		if answer != nil {
			answer["type"], answer["id"] = "res", request.ID
			from.send(answer)
		}
	}

	if request.Method == methodEnter {
		answer = good(map[string]any{})

		f.with(func() { f.greeted = append(f.greeted, request.call) })

		if f.admit != nil {
			answer = f.admit()
		}

		give()

		return
	}

	f.with(func() { f.calls = append(f.calls, request.call) })

	go func() {
		if answer = good(map[string]any{}); f.answer != nil {
			answer = f.answer(from, request.call)
		}

		give()
	}()
}

func good(payload any) map[string]any { return map[string]any{"ok": true, "payload": payload} }

func bad(code, message string) map[string]any {
	return map[string]any{"ok": false, "error": map[string]any{"code": code, "message": message}}
}

// send sends one message. A connection that is over takes none.
func (c *client) send(message any) {
	text, err := json.Marshal(message)
	if err != nil {
		c.fake.t.Error(err)
	}

	c.write(text)
}

func (c *client) write(text []byte) {
	_ = c.conn.Write(c.fake.t.Context(), websocket.MessageText, text)
}

func (c *client) event(name, payload string) {
	c.write(fmt.Appendf(nil, `{"type":"event","event":%q,"payload":%s}`, name, payload))
}

// connected is the connection there is now.
func (f *fake) connected() *client {
	f.t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()

	if len(f.clients) == 0 {
		f.t.Fatal("nobody is connected")
	}

	return f.clients[len(f.clients)-1]
}

// tried is how often the bridge dialed.
func (f *fake) tried() (times int) {
	f.with(func() { times = f.tries })

	return times
}
