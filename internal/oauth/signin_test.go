package oauth_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/musher-dev/musher-cli/internal/oauth"
)

const (
	goodCode     = "good-code"
	metadataPath = "/.well-known/oauth-protected-resource"
	serverPath   = "/.well-known/oauth-authorization-server"
	codePagePath = "/connect-client/code"
)

// platform is an API and its authorization server, on one address.
type platform struct {
	*httptest.Server

	// resource and server are the two documents, for a test to change.
	resource, server map[string]any

	mu sync.Mutex
	// link is the last sign-in started, by its parameters.
	link url.Values
	// forms are what was posted, by path.
	forms map[string]url.Values
	// answer is what /token says to a request that is in order.
	answer map[string]any
	refuse bool
}

func newPlatform(t *testing.T) *platform {
	t.Helper()

	fake := &platform{
		forms:  map[string]url.Values{},
		answer: map[string]any{"access_token": "access", "refresh_token": "refresh", "expires_in": 600},
	}

	routes := http.NewServeMux()
	routes.HandleFunc("GET "+metadataPath, func(w http.ResponseWriter, _ *http.Request) { reply(w, http.StatusOK, fake.resource) })
	routes.HandleFunc("GET "+serverPath, func(w http.ResponseWriter, _ *http.Request) { reply(w, http.StatusOK, fake.server) })
	routes.HandleFunc("POST /token", fake.token)
	routes.HandleFunc("POST /revoke", func(_ http.ResponseWriter, r *http.Request) { fake.keep(r) })

	fake.Server = httptest.NewServer(routes)
	t.Cleanup(fake.Close)

	fake.resource = map[string]any{
		"resource": fake.URL, "authorization_servers": []string{fake.URL}, "code_page_uri": fake.URL + codePagePath,
	}
	fake.server = map[string]any{
		"issuer": fake.URL, "authorization_endpoint": fake.URL + "/authorize", "token_endpoint": fake.URL + "/token",
		"revocation_endpoint": fake.URL + "/revoke", "code_challenge_methods_supported": []string{"S256"},
	}

	return fake
}

func reply(w http.ResponseWriter, status int, document map[string]any) {
	if document == nil {
		status = http.StatusNotFound
	}

	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(document) //nolint:errchkjson // the documents are strings and numbers
}

func (p *platform) keep(r *http.Request) url.Values {
	_ = r.ParseForm()

	p.mu.Lock()
	defer p.mu.Unlock()

	p.forms[r.URL.Path] = r.PostForm

	return r.PostForm
}

// token redeems a code only for whoever started the sign-in, at the redirect it
// was issued for.
func (p *platform) token(w http.ResponseWriter, r *http.Request) {
	form := p.keep(r)

	p.mu.Lock()
	defer p.mu.Unlock()

	inOrder := !p.refuse

	if form.Get("grant_type") == "authorization_code" {
		challenge := sha256.Sum256([]byte(form.Get("code_verifier")))
		inOrder = inOrder && form.Get("code") == goodCode &&
			base64.RawURLEncoding.EncodeToString(challenge[:]) == p.link.Get("code_challenge")
	}

	if !inOrder {
		reply(w, http.StatusBadRequest, map[string]any{"error": "invalid_grant", "error_description": "spent"})

		return
	}

	reply(w, http.StatusOK, p.answer)
}

// follow remembers a link as the authorization server would.
func (p *platform) follow(t *testing.T, link string) url.Values {
	t.Helper()

	address, err := url.Parse(link)
	if err != nil {
		t.Errorf("the link %q: %v", link, err)
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	p.link = address.Query()

	return p.link
}

// callback is where the browser lands after a sign-in, for a code or an error.
func (p *platform) callback(link url.Values, key, value string) string {
	return link.Get("redirect_uri") + "?" + url.Values{
		key: {value}, "state": {link.Get("state")}, "iss": {p.URL},
	}.Encode()
}

func visit(t *testing.T, address string) (status int, page string) {
	t.Helper()

	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, address, http.NoBody)
	if err != nil {
		t.Errorf("visit %s: %v", address, err)

		return 0, ""
	}

	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Errorf("visit %s: %v", address, err)

		return 0, ""
	}

	defer response.Body.Close()

	body, _ := io.ReadAll(response.Body)

	return response.StatusCode, string(body)
}

func signIn(fake *platform) *oauth.SignIn {
	return &oauth.SignIn{
		HTTP: fake.Client(), APIURL: fake.URL,
		Invite: func(string, bool, bool) {},
		Again:  func(error) {},
	}
}

func run(t *testing.T, attempt *oauth.SignIn) (*oauth.Server, *oauth.Tokens, error) {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	return attempt.Run(ctx) //nolint:wrapcheck // the test reads it as it is
}

func TestTheBrowserBringsTheCodeBack(t *testing.T) {
	t.Parallel()

	fake := newPlatform(t)
	attempt := signIn(fake)

	var (
		browser sync.WaitGroup
		status  int
		page    string
	)

	attempt.Open = func(link string) bool {
		query := fake.follow(t, link)

		browser.Go(func() {
			if stranger, _ := visit(t, query.Get("redirect_uri")+"?code=stolen&state=guess&iss="+url.QueryEscape(fake.URL)); stranger != http.StatusBadRequest {
				t.Errorf("an answer to another sign-in = status %d, want 400", stranger)
			}

			status, page = visit(t, fake.callback(query, "code", goodCode))
		})

		return true
	}

	var opened bool

	attempt.Invite = func(_ string, wasOpened, _ bool) { opened = wasOpened }

	server, tokens, err := run(t, attempt)

	browser.Wait()

	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if tokens.AccessToken != "access" || tokens.RefreshToken != "refresh" || tokens.Lifetime() != 10*time.Minute {
		t.Errorf("tokens = %+v", tokens)
	}

	if server.Resource != fake.URL || server.TokenEndpoint != fake.URL+"/token" || server.RevocationEndpoint != fake.URL+"/revoke" {
		t.Errorf("server = %+v", server)
	}

	if !opened || status != http.StatusOK || !strings.Contains(page, "You are signed in") {
		t.Errorf("the browser's last page = %d %q (opened %v)", status, page, opened)
	}

	form := fake.forms["/token"]
	if form.Get("client_id") != oauth.ClientID || form.Get("resource") != fake.URL || form.Get("redirect_uri") != fake.link.Get("redirect_uri") {
		t.Errorf("the redeemed form = %v", form)
	}

	if !strings.HasPrefix(form.Get("redirect_uri"), "http://127.0.0.1:") || !strings.HasSuffix(form.Get("redirect_uri"), "/callback") {
		t.Errorf("redirect_uri = %q, want this machine's loopback address", form.Get("redirect_uri"))
	}
}

func TestAPastedCodeSignsIn(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		// paste is what the person types, given the two redirects' links.
		paste func(fake *platform, loopback, codePage url.Values) []string
		// redirect says which redirect the code must be redeemed for.
		loopback bool
		again    int
	}{
		{
			name:  "the code the page shows",
			paste: func(*platform, url.Values, url.Values) []string { return []string{" " + goodCode + " "} },
		},
		{
			name: "after a wrong one",
			paste: func(fake *platform, _, _ url.Values) []string {
				return []string{"nope", "https://elsewhere.example/?code=x", fake.URL + codePagePath + "?code=" + goodCode, goodCode}
			},
			again: 3,
		},
		{
			name: "the address of the code page",
			paste: func(fake *platform, _, codePage url.Values) []string {
				return []string{fake.callback(codePage, "code", goodCode)}
			},
		},
		{
			name: "the address the browser could not open",
			paste: func(fake *platform, loopback, _ url.Values) []string {
				return []string{fake.callback(loopback, "code", goodCode)}
			},
			loopback: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			fake := newPlatform(t)
			attempt := signIn(fake)
			pasted := make(chan string, 8)
			attempt.Pasted = pasted

			var (
				loopback url.Values
				again    int
			)

			attempt.Open = func(link string) bool {
				loopback = fake.follow(t, link)

				return false
			}
			attempt.Again = func(error) { again++ }
			attempt.Invite = func(link string, opened, shows bool) {
				if opened || !shows {
					t.Errorf("invite(opened %v, shows %v), want a link that shows a code", opened, shows)
				}

				for _, text := range test.paste(fake, loopback, fake.follow(t, link)) {
					pasted <- text
				}
			}

			if _, _, err := run(t, attempt); err != nil {
				t.Fatalf("Run: %v", err)
			}

			want := fake.URL + codePagePath
			if test.loopback {
				want = loopback.Get("redirect_uri")
			}

			if got := fake.forms["/token"].Get("redirect_uri"); got != want {
				t.Errorf("redeemed for %q, want %q", got, want)
			}

			if again != test.again {
				t.Errorf("asked again %d times, want %d", again, test.again)
			}
		})
	}
}

// TestAnAgentIsNamedOnlyToAServerThatTakesIt: another one would sign it in as the
// person who approves.
func TestAnAgentIsNamedOnlyToAServerThatTakesIt(t *testing.T) {
	t.Parallel()

	for _, takes := range []bool{true, false} {
		fake := newPlatform(t)
		fake.server["musher_agent_name_parameter_supported"] = takes

		attempt := signIn(fake)
		attempt.Agent = &oauth.Agent{Name: "Balto & co", Title: "Looks after the platform", Slug: "balto"}

		var browser sync.WaitGroup

		attempt.Invite = func(link string, _, _ bool) {
			query := fake.follow(t, link)

			browser.Go(func() { visit(t, fake.callback(query, "code", goodCode)) })
		}

		_, _, err := run(t, attempt)

		browser.Wait()

		if takes && (err != nil || fake.link.Get("agent_name") != "Balto & co" || fake.link.Get("agent_title") != "Looks after the platform" ||
			fake.link.Get("agent_slug") != "balto") {
			t.Errorf("Run = %v, with the link %v", err, fake.link)
		}

		if !takes && (!errors.Is(err, oauth.ErrNoAgents) || fake.link != nil) {
			t.Errorf("Run = %v, with the link %v, want ErrNoAgents and no link", err, fake.link)
		}
	}
}

func TestADeclinedSignInEnds(t *testing.T) {
	t.Parallel()

	fake := newPlatform(t)
	attempt := signIn(fake)

	var browser sync.WaitGroup

	attempt.Open = func(link string) bool {
		query := fake.follow(t, link)

		browser.Go(func() {
			if _, page := visit(t, fake.callback(query, "error", "access_denied")); !strings.Contains(page, "You did not sign in") {
				t.Errorf("the page after declining = %q", page)
			}
		})

		return true
	}

	_, _, err := run(t, attempt)

	browser.Wait()

	if !errors.Is(err, oauth.ErrDeclined) {
		t.Errorf("Run = %v, want ErrDeclined", err)
	}
}

func TestWithNobodyToPasteTheLinkComesBackHere(t *testing.T) {
	t.Parallel()

	fake := newPlatform(t)
	attempt := signIn(fake)

	var browser sync.WaitGroup

	attempt.Invite = func(link string, opened, shows bool) {
		query := fake.follow(t, link)

		if opened || shows {
			t.Errorf("invite(opened %v, shows %v), want a link that returns here", opened, shows)
		}

		browser.Go(func() { visit(t, fake.callback(query, "code", goodCode)) })
	}

	_, _, err := run(t, attempt)

	browser.Wait()

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
}

func TestASignInNobodyFinishesEnds(t *testing.T) {
	t.Parallel()

	fake := newPlatform(t)
	attempt := signIn(fake)
	pasted := make(chan string)
	attempt.Pasted = pasted
	close(pasted)

	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()

	if _, _, err := attempt.Run(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Run = %v, want the deadline", err)
	}
}

func TestAnAPIThatCannotBeTrustedIsRefused(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		change func(fake *platform)
		want   string
	}{
		{"it has no browser sign-in", func(fake *platform) { fake.resource = nil }, oauth.ErrUnsupported.Error()},
		{"it names no server", func(fake *platform) { fake.resource["authorization_servers"] = []string{} }, oauth.ErrUnsupported.Error()},
		{"it is another API", func(fake *platform) { fake.resource["resource"] = "https://other.example" }, "describes itself as"},
		{"its server is on http", func(fake *platform) { fake.resource["authorization_servers"] = []string{"http://auth.example"} }, "not on https"},
		{"its code page is on http", func(fake *platform) { fake.resource["code_page_uri"] = "http://console.example/code" }, "not on https"},
		{"its server is another", func(fake *platform) { fake.server["issuer"] = "https://other.example" }, "describes itself as"},
		{"its server takes tokens on http", func(fake *platform) { fake.server["token_endpoint"] = "http://auth.example/token" }, "not on https"},
		{"its server has no PKCE", func(fake *platform) { fake.server["code_challenge_methods_supported"] = []string{"plain"} }, "PKCE"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			fake := newPlatform(t)
			test.change(fake)

			attempt := signIn(fake)
			attempt.Invite = func(link string, _, _ bool) { t.Errorf("invited to %s", link) }

			if _, _, err := run(t, attempt); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("Run = %v, want an error about %q", err, test.want)
			}
		})
	}
}

func TestRefreshKeepsWhatTheServerDoesNotReplace(t *testing.T) {
	t.Parallel()

	fake := newPlatform(t)
	server := &oauth.Server{Issuer: fake.URL, Resource: fake.URL, TokenEndpoint: fake.URL + "/token", RevocationEndpoint: fake.URL + "/revoke"}

	tokens, err := server.Refresh(t.Context(), fake.Client(), "old")
	if err != nil || tokens.RefreshToken != "refresh" {
		t.Fatalf("Refresh = %+v, %v, want the new refresh token", tokens, err)
	}

	form := fake.forms["/token"]
	if form.Get("grant_type") != "refresh_token" || form.Get("refresh_token") != "old" || form.Get("resource") != fake.URL {
		t.Errorf("the refresh form = %v", form)
	}

	delete(fake.answer, "refresh_token")

	if tokens, err = server.Refresh(t.Context(), fake.Client(), "old"); err != nil || tokens.RefreshToken != "old" {
		t.Errorf("Refresh = %+v, %v, want the old refresh token kept", tokens, err)
	}

	fake.refuse = true

	if _, err = server.Refresh(t.Context(), fake.Client(), "old"); !errors.Is(err, oauth.ErrRefused) {
		t.Errorf("Refresh = %v, want ErrRefused", err)
	}

	if err := server.Revoke(t.Context(), fake.Client(), "old"); err != nil {
		t.Errorf("Revoke: %v", err)
	}

	if form := fake.forms["/revoke"]; form.Get("token") != "old" || form.Get("client_id") != oauth.ClientID {
		t.Errorf("the revocation form = %v", form)
	}
}

func TestASecretFollowsNoRedirect(t *testing.T) {
	t.Parallel()

	elsewhere := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("the refresh token was sent on")
	}))
	defer elsewhere.Close()

	moved := httptest.NewServer(http.RedirectHandler(elsewhere.URL, http.StatusTemporaryRedirect))
	defer moved.Close()

	server := &oauth.Server{TokenEndpoint: moved.URL}
	if _, err := server.Refresh(t.Context(), moved.Client(), "old"); err == nil {
		t.Error("Refresh of a server that moved = nil error")
	}
}
