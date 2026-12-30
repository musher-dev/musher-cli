package testutil

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
)

// authorizationServerPath is where the server says how to sign in.
const authorizationServerPath = "/.well-known/oauth-authorization-server"

// SignInPlatform is an API and its authorization server, on one address, whose
// person approves every sign-in at once.
type SignInPlatform struct {
	*httptest.Server

	// Answers are the JSON the API gives, by path. A path that is not here is a 404.
	Answers map[string]string
	// Statuses replace 200, by path.
	Statuses map[string]int
	// Serves answers a path in place of both, one request at a time.
	Serves map[string]http.HandlerFunc

	// Declines makes the person say no to a sign-in.
	Declines bool

	mu      sync.Mutex
	link    url.Values
	revoked string
	calls   []string
	browser sync.WaitGroup
}

// NewSignInPlatform starts one that takes the name of an agent.
func NewSignInPlatform(t *testing.T) *SignInPlatform {
	t.Helper()

	fake := &SignInPlatform{Statuses: map[string]int{}, Serves: map[string]http.HandlerFunc{}}
	fake.Server = httptest.NewServer(fake)
	t.Cleanup(fake.Close)

	fake.Answers = map[string]string{
		"/.well-known/oauth-protected-resource": object(map[string]any{
			"resource": fake.URL, "authorization_servers": []string{fake.URL},
		}),
		"/token": `{"access_token": "access", "refresh_token": "refresh", "expires_in": 600}`,
	}
	fake.TakesAgents(true)

	return fake
}

// TakesAgents says whether the server advertises that it reads an agent's name.
func (p *SignInPlatform) TakesAgents(takes bool) {
	document := map[string]any{
		"issuer": p.URL, "authorization_endpoint": p.URL + "/authorize", "token_endpoint": p.URL + "/token",
		"revocation_endpoint": p.URL + "/revoke", "code_challenge_methods_supported": []string{"S256"},
	}
	if takes {
		document["musher_agent_name_parameter_supported"] = true
	}

	p.Answers[authorizationServerPath] = object(document)
}

// HasNoSignIn takes the browser sign-in away.
func (p *SignInPlatform) HasNoSignIn() { delete(p.Answers, authorizationServerPath) }

func object(members map[string]any) string {
	encoded, err := json.Marshal(members)
	if err != nil {
		panic(err)
	}

	return string(encoded)
}

// ServeHTTP answers as the API and as its authorization server.
func (p *SignInPlatform) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.calls = append(p.calls, r.URL.Path)

	if r.URL.Path == "/revoke" {
		p.revoked = r.PostFormValue("token")

		return
	}

	w.Header().Set("Content-Type", "application/json")

	if serve := p.Serves[r.URL.Path]; serve != nil {
		serve(w, r)

		return
	}

	answer, known := p.Answers[r.URL.Path]
	status := p.Statuses[r.URL.Path]

	switch {
	case status != 0:
		w.WriteHeader(status)
	case !known:
		w.WriteHeader(http.StatusNotFound)
	}

	_, _ = io.WriteString(w, answer) //nolint:errcheck // the command has gone
}

// Link is the parameters of the sign-in that was opened, or nil.
func (p *SignInPlatform) Link() url.Values {
	p.mu.Lock()
	defer p.mu.Unlock()

	return p.link
}

// Revoked is the refresh token that was ended, or "".
func (p *SignInPlatform) Revoked() string {
	p.mu.Lock()
	defer p.mu.Unlock()

	return p.revoked
}

// Calls are the paths that were asked for.
func (p *SignInPlatform) Calls() string {
	p.mu.Lock()
	defer p.mu.Unlock()

	return strings.Join(p.calls, " ")
}

// Person reads what a command writes, and opens the link it is shown.
type Person struct {
	bytes.Buffer

	t    *testing.T
	fake *SignInPlatform
}

// Person is one who signs in here. Wait for their browser when the command ends.
func (p *SignInPlatform) Person(t *testing.T) *Person {
	t.Helper()

	return &Person{t: t, fake: p}
}

// Wait waits until the browser has gone back to the command.
func (p *Person) Wait() { p.fake.browser.Wait() }

var shownLink = regexp.MustCompile(`http\S+/authorize\?\S+`)

func (p *Person) Write(text []byte) (int, error) {
	if link := shownLink.Find(text); link != nil {
		p.open(string(link))
	}

	return p.Buffer.Write(text) //nolint:wrapcheck // a buffer never fails
}

func (p *Person) open(link string) {
	address, err := url.Parse(link)
	if err != nil {
		p.t.Errorf("the link %q: %v", link, err)

		return
	}

	query := address.Query()

	p.fake.mu.Lock()
	p.fake.link = query
	p.fake.mu.Unlock()

	answer := url.Values{"code": {"code"}, "state": {query.Get("state")}, "iss": {p.fake.URL}}
	if p.fake.Declines {
		answer.Del("code")
		answer.Set("error", "access_denied")
	}

	callback := query.Get("redirect_uri") + "?" + answer.Encode()

	p.fake.browser.Go(func() {
		request, err := http.NewRequestWithContext(p.t.Context(), http.MethodGet, callback, http.NoBody)
		if err != nil {
			p.t.Errorf("go back to the command: %v", err)

			return
		}

		response, err := http.DefaultClient.Do(request)
		if err != nil {
			p.t.Errorf("go back to the command: %v", err)

			return
		}

		_ = response.Body.Close()
	})
}
