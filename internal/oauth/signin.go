package oauth

import (
	"context"
	"errors"
	"html"
	"net"
	"net/http"
	"sync"
	"time"

	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
)

const (
	callbackPath = "/callback"

	// answerTimeout bounds how long the browser's last page is waited for.
	answerTimeout = 2 * time.Second
	// headerTimeout bounds how long a connection to the listener may say
	// nothing.
	headerTimeout = 10 * time.Second
)

// SignIn is how a person signs in with their browser.
type SignIn struct {
	HTTP   *http.Client
	APIURL string
	// Agent is the agent that signs in as itself. Nil signs in a person.
	Agent *Agent
	// Open shows a link in the browser, and says whether it could. Nil never
	// opens one.
	Open func(link string) bool
	// Invite tells the person which link to open by hand, and whether the
	// browser was opened for them. shows says that the link's page shows a code
	// to paste; otherwise it comes back to this machine, like the one opened.
	Invite func(link string, opened, shows bool)
	// Pasted delivers what the person typed. Nil when nobody can type.
	Pasted <-chan string
	// Again says that what the person typed was of no use, so that they try
	// again.
	Again func(reason error)
}

// arrival is what the browser brought to this machine.
type arrival struct {
	given *grant
	err   error
}

// Run signs the person in. It waits for as long as the context lasts.
func (s *SignIn) Run(ctx context.Context) (*Server, *Tokens, error) {
	found, err := discover(ctx, s.HTTP, s.APIURL)
	if s.Agent != nil && (errors.Is(err, ErrUnsupported) || (err == nil && !found.takesAgents)) {
		return nil, nil, ErrNoAgents
	}

	if err != nil {
		return nil, nil, err
	}

	current := newAttempt(found, s.Agent)

	arrivals, err := listen(ctx, current)
	if err != nil && !s.canPaste(found) {
		return nil, nil, repoerrors.Errorf("open an address on this machine for the browser to return to: %w", err)
	}

	if err != nil {
		arrivals = &listener{}
	}

	s.invite(current, arrivals.redirect)

	tokens, err := s.wait(ctx, current, arrivals)
	arrivals.finish(ctx, err)

	if err != nil {
		return nil, nil, err
	}

	return &found.Server, tokens, nil
}

// canPaste says whether a code that a page shows could reach this program.
func (s *SignIn) canPaste(found *discovered) bool {
	return s.Pasted != nil && found.codePage != ""
}

func (s *SignIn) invite(current *attempt, loopback string) {
	opened := loopback != "" && s.Open != nil && s.Open(current.link(loopback))

	redirect, shows := loopback, s.canPaste(current.at)
	if shows {
		redirect = current.at.codePage
	}

	s.Invite(current.link(redirect), opened, shows)
}

// wait takes the first code that is of use, from the browser or the keyboard.
func (s *SignIn) wait(ctx context.Context, current *attempt, arrivals *listener) (*Tokens, error) {
	pasted := s.Pasted

	for {
		select {
		case <-ctx.Done():
			return nil, repoerrors.Errorf("wait for the sign-in: %w", ctx.Err())
		case arrived := <-arrivals.found:
			if arrived.err != nil {
				return nil, arrived.err
			}

			return current.redeem(ctx, s.HTTP, arrived.given)
		case text, more := <-pasted:
			if !more {
				pasted = nil

				continue
			}

			tokens, err := s.typed(ctx, current, text, arrivals.redirect)
			if tokens != nil || err != nil {
				return tokens, err
			}
		}
	}
}

// typed redeems what the person pasted. It answers nothing when they can try
// again.
func (s *SignIn) typed(ctx context.Context, current *attempt, text, loopback string) (*Tokens, error) {
	if text == "" {
		return nil, nil //nolint:nilnil // an empty line is no answer
	}

	given, err := current.pasted(text, loopback)
	if err == nil {
		var tokens *Tokens

		tokens, err = current.redeem(ctx, s.HTTP, given)
		if err == nil {
			return tokens, nil
		}
	}

	if errors.Is(err, ErrNotOurs) || errors.Is(err, ErrRefused) {
		s.Again(err)

		return nil, nil //nolint:nilnil // the person tries again
	}

	return nil, err
}

// listener is the address on this machine that the browser returns to (RFC 8252
// §7.3). Its zero value has none, and nothing ever arrives.
type listener struct {
	redirect string
	found    chan arrival

	server  *http.Server
	once    sync.Once
	settled chan struct{}
	outcome error
}

func listen(ctx context.Context, current *attempt) (*listener, error) {
	var config net.ListenConfig

	socket, err := config.Listen(ctx, "tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, repoerrors.Errorf("listen: %w", err)
	}

	opened := &listener{
		redirect: "http://" + socket.Addr().String() + callbackPath,
		found:    make(chan arrival, 1),
		settled:  make(chan struct{}),
	}

	routes := http.NewServeMux()
	routes.HandleFunc("GET "+callbackPath, func(w http.ResponseWriter, r *http.Request) {
		given, err := current.answer(opened.redirect, r.URL.Query())
		if errors.Is(err, ErrNotOurs) {
			// Anything on this machine can call this address, so an answer that
			// is not ours neither ends the sign-in nor counts as its answer.
			respond(w, http.StatusBadRequest, "This is not the sign-in Musher is waiting for",
				"Go back to your terminal and open its link again.")

			return
		}

		opened.once.Do(func() { opened.found <- arrival{given: given, err: err} })

		select {
		case <-opened.settled:
			opened.tell(w)
		case <-r.Context().Done():
		}
	})

	opened.server = &http.Server{Handler: routes, ReadHeaderTimeout: headerTimeout}

	go func() { _ = opened.server.Serve(socket) }() //nolint:errcheck // it ends when the sign-in does

	return opened, nil
}

// finish tells the browser how the sign-in ended, and closes the address.
func (l *listener) finish(ctx context.Context, outcome error) {
	if l.server == nil {
		return
	}

	l.outcome = outcome
	close(l.settled)

	ending, cancel := context.WithTimeout(context.WithoutCancel(ctx), answerTimeout)
	defer cancel()

	if err := l.server.Shutdown(ending); err != nil {
		_ = l.server.Close() //nolint:errcheck // nothing is left to say
	}
}

func (l *listener) tell(w http.ResponseWriter) {
	switch {
	case l.outcome == nil:
		respond(w, http.StatusOK, "You are signed in to Musher", "Close this page and go back to your terminal.")
	case errors.Is(l.outcome, ErrDeclined):
		respond(w, http.StatusOK, "You did not sign in", "Nothing was given to the Musher CLI. You can close this page.")
	default:
		respond(w, http.StatusBadGateway, "The sign-in did not finish", "Your terminal says why.")
	}
}

// respond writes a page that loads nothing and that no cache keeps, since its
// address holds a code.
func respond(w http.ResponseWriter, status int, title, text string) {
	header := w.Header()
	header.Set("Content-Type", "text/html; charset=utf-8")
	header.Set("Cache-Control", "no-store")
	header.Set("Referrer-Policy", "no-referrer")
	header.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
	w.WriteHeader(status)

	page := `<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width">` +
		`<meta name="color-scheme" content="light dark"><title>` + html.EscapeString(title) + `</title>` +
		`<body style="font:1rem/1.5 system-ui,sans-serif;max-width:32rem;margin:20vh auto;padding:0 1rem">` +
		`<h1 style="font-size:1.5rem">` + html.EscapeString(title) + `</h1><p>` + html.EscapeString(text) + `</p></body></html>`

	_, _ = w.Write([]byte(page)) //nolint:errcheck // the browser has gone
}
