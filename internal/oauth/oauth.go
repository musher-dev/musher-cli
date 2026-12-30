// Package oauth signs a person in to the API with their browser: the
// authorization code grant of a native app (RFC 8252) with PKCE (RFC 7636).
//
// The browser brings the code back to an address on this machine. Where it
// cannot, as over SSH or from a container, the person opens another link, whose
// page shows the code, and pastes it.
package oauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/transport"
)

// ClientID is what the authorization server knows this program as. It proves
// nothing: PKCE and the addresses a code may go to are what protect the person.
const ClientID = "musher-cli"

const (
	resourceMetadataPath = "/.well-known/oauth-protected-resource"
	serverMetadataPath   = "/.well-known/oauth-authorization-server"

	// maxBody bounds every answer that is read. Each is a small JSON object.
	maxBody = 1 << 20

	// parameterClientID and the others are named in more than one request.
	parameterClientID = "client_id"
	parameterResource = "resource"
	parameterRedirect = "redirect_uri"
	parameterState    = "state"
	parameterError    = "error"
	parameterAgent    = "agent_name"
	parameterTitle    = "agent_title"
	parameterSlug     = "agent_slug"
)

var (
	// ErrUnsupported means that the API names no authorization server.
	ErrUnsupported = errors.New("this API has no browser sign-in")
	// ErrNoAgents means that an agent cannot sign in to the API as itself. An older
	// one ignores the agent's name, and would sign it in as the person.
	ErrNoAgents = errors.New("this API cannot sign an agent in as itself")
	// ErrDeclined means that the person said no.
	ErrDeclined = errors.New("the sign-in was declined")
	// ErrRefused means that the server will not accept a code or a refresh
	// token, now or later: it is spent, too old, or its connection was ended.
	ErrRefused = errors.New("the authorization server refused it")
	// ErrNotOurs means that an answer does not belong to this sign-in.
	ErrNotOurs = errors.New("this answer belongs to another sign-in")
)

// Server is where a session is renewed and ended. It is kept with the session.
type Server struct {
	// Issuer is the authorization server's name, which is a URL.
	Issuer string `json:"issuer"`
	// Resource is the API, as the authorization server knows it.
	Resource           string `json:"resource"`
	TokenEndpoint      string `json:"tokenEndpoint"`
	RevocationEndpoint string `json:"revocationEndpoint"`
}

// Tokens are what a sign-in or a renewal answers with.
type Tokens struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int    `json:"expires_in"`
}

// Lifetime is how long the access token lasts from now.
func (t *Tokens) Lifetime() time.Duration { return time.Duration(t.ExpiresIn) * time.Second }

// Agent is what an agent that signs in as itself says of itself. It is a claim: the
// person who approves the sign-in may change it, or have it act as them.
type Agent struct {
	Name string
	// Title is what the agent does, or "".
	Title string
	// Slug is the metadata.slug of the agent's spec, by which it is known again whatever
	// it is called, or "". A server that does not know the parameter goes by the name.
	Slug string
}

// discovered is what the API and its authorization server say about signing in.
type discovered struct {
	Server

	authorizationEndpoint string
	// codePage is the redirect whose page shows the code, or "".
	codePage string
	// takesAgents says that the server reads the name of an agent.
	takesAgents bool
}

// discover asks an API where to sign in (RFC 9728), and that server how
// (RFC 8414).
func discover(ctx context.Context, httpClient *http.Client, apiURL string) (*discovered, error) {
	apiURL = strings.TrimRight(strings.TrimSpace(apiURL), "/")

	var resource struct {
		Resource string   `json:"resource"`
		Servers  []string `json:"authorization_servers"`
		CodePage string   `json:"code_page_uri"`
	}

	if err := getJSON(ctx, httpClient, apiURL+resourceMetadataPath, &resource); err != nil {
		return nil, err
	}

	// RFC 9728 §3.3: a document that names another resource is not this API's.
	if strings.TrimRight(resource.Resource, "/") != apiURL {
		return nil, repoerrors.Errorf("%s describes itself as %q; sign in with the API URL it gives", apiURL, resource.Resource)
	}

	if len(resource.Servers) == 0 {
		return nil, ErrUnsupported
	}

	issuer := resource.Servers[0]
	if err := checkSecure("the authorization server", issuer); err != nil {
		return nil, err
	}

	var server struct {
		Issuer        string   `json:"issuer"`
		Authorization string   `json:"authorization_endpoint"`
		Token         string   `json:"token_endpoint"`
		Revocation    string   `json:"revocation_endpoint"`
		Challenges    []string `json:"code_challenge_methods_supported"`
		TakesAgents   bool     `json:"musher_agent_name_parameter_supported"`
	}

	if err := getJSON(ctx, httpClient, strings.TrimRight(issuer, "/")+serverMetadataPath, &server); err != nil {
		return nil, err
	}

	if server.Issuer != issuer {
		return nil, repoerrors.Errorf("the authorization server %s describes itself as %q", issuer, server.Issuer)
	}

	if !slices.Contains(server.Challenges, "S256") {
		return nil, repoerrors.Errorf("the authorization server %s does not support PKCE", issuer)
	}

	for name, endpoint := range map[string]string{
		"the authorization endpoint": server.Authorization,
		"the token endpoint":         server.Token,
		"the revocation endpoint":    server.Revocation,
	} {
		if err := checkSecure(name, endpoint); err != nil {
			return nil, err
		}
	}

	if resource.CodePage != "" {
		if err := checkSecure("the page that shows the code", resource.CodePage); err != nil {
			return nil, err
		}
	}

	return &discovered{
		Issuer: issuer, Resource: resource.Resource,
		TokenEndpoint: server.Token, RevocationEndpoint: server.Revocation,
		authorizationEndpoint: server.Authorization,
		codePage:              resource.CodePage,
		takesAgents:           server.TakesAgents,
	}, nil
}

// checkSecure refuses an address that others on the network could read or
// answer for. Plain http is for a server on this machine.
func checkSecure(what, address string) error {
	parsed, err := url.Parse(address)
	if err != nil || parsed.Host == "" {
		return repoerrors.Errorf("%s has no usable address: %q", what, address)
	}

	if parsed.Scheme == "https" || (parsed.Scheme == "http" && isLoopback(parsed.Hostname())) {
		return nil
	}

	return repoerrors.Errorf("%s is not on https: %s", what, address)
}

func isLoopback(host string) bool {
	address := net.ParseIP(host)

	return host == "localhost" || (address != nil && address.IsLoopback())
}

// grant is one code, and the redirect it was issued for.
type grant struct {
	code, redirect string
}

// attempt is one sign-in: the secret that redeems its code, and the value that
// says an answer is to this one. Both links of a sign-in share them.
type attempt struct {
	at              *discovered
	agent           *Agent
	verifier, state string
}

func newAttempt(at *discovered, agent *Agent) *attempt {
	return &attempt{at: at, agent: agent, verifier: randomText(), state: randomText()}
}

// randomText is 256 bits, in letters a URL can hold.
func randomText() string {
	var secret [32]byte

	_, _ = rand.Read(secret[:]) // it never returns an error

	return base64.RawURLEncoding.EncodeToString(secret[:])
}

// link is what the browser opens to have the code sent to a redirect.
func (a *attempt) link(redirect string) string {
	challenge := sha256.Sum256([]byte(a.verifier))
	query := url.Values{
		"response_type":         {"code"},
		parameterClientID:       {ClientID},
		parameterRedirect:       {redirect},
		parameterResource:       {a.at.Resource},
		parameterState:          {a.state},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(challenge[:])},
		"code_challenge_method": {"S256"},
	}

	if a.agent != nil {
		query.Set(parameterAgent, a.agent.Name)

		if a.agent.Title != "" {
			query.Set(parameterTitle, a.agent.Title)
		}

		if a.agent.Slug != "" {
			query.Set(parameterSlug, a.agent.Slug)
		}
	}

	separator := "?"
	if strings.Contains(a.at.authorizationEndpoint, "?") {
		separator = "&"
	}

	return a.at.authorizationEndpoint + separator + query.Encode()
}

// answer reads what the server sent to a redirect. It is [ErrNotOurs] when it
// is not the answer to this sign-in, whoever sent it.
func (a *attempt) answer(redirect string, query url.Values) (*grant, error) {
	if subtle.ConstantTimeCompare([]byte(query.Get(parameterState)), []byte(a.state)) != 1 {
		return nil, ErrNotOurs
	}

	// RFC 9207: the server says who it is, so another one cannot stand in.
	if query.Get("iss") != a.at.Issuer {
		return nil, ErrNotOurs
	}

	switch refusal := query.Get(parameterError); {
	case refusal == "access_denied":
		return nil, ErrDeclined
	case refusal != "":
		return nil, repoerrors.Errorf("the authorization server answered %s: %s", refusal, query.Get("error_description"))
	case query.Get("code") == "":
		return nil, ErrNotOurs
	}

	return &grant{code: query.Get("code"), redirect: redirect}, nil
}

// pasted reads what a person copied: the code a page showed them, or the whole
// address of a page their browser could not open. loopback is the redirect of
// this machine, or "".
func (a *attempt) pasted(text, loopback string) (*grant, error) {
	text = strings.TrimSpace(text)

	if !strings.Contains(text, "://") {
		// A code by itself says nothing about where it is from. One that was
		// issued to another sign-in is refused when it is redeemed, by PKCE.
		return &grant{code: text, redirect: a.at.codePage}, nil
	}

	address, err := url.Parse(text)
	if err != nil {
		return nil, ErrNotOurs
	}

	query := address.Query()
	address.RawQuery, address.Fragment = "", ""

	for _, redirect := range []string{loopback, a.at.codePage} {
		if redirect != "" && address.String() == redirect {
			return a.answer(redirect, query)
		}
	}

	return nil, ErrNotOurs
}

// redeem exchanges a code for tokens.
func (a *attempt) redeem(ctx context.Context, httpClient *http.Client, given *grant) (*Tokens, error) {
	return a.at.exchange(ctx, httpClient, url.Values{
		"grant_type":      {"authorization_code"},
		"code":            {given.code},
		"code_verifier":   {a.verifier},
		parameterRedirect: {given.redirect},
	})
}

// Refresh exchanges a refresh token for new tokens. The one presented is spent:
// presenting it again ends the session, so keep the one that comes back.
func (s *Server) Refresh(ctx context.Context, httpClient *http.Client, refreshToken string) (*Tokens, error) {
	tokens, err := s.exchange(ctx, httpClient, url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {refreshToken},
	})
	if err != nil {
		return nil, err
	}

	// RFC 6749 §6: a server that sends no new one means the old one to be kept.
	if tokens.RefreshToken == "" {
		tokens.RefreshToken = refreshToken
	}

	return tokens, nil
}

func (s *Server) exchange(ctx context.Context, httpClient *http.Client, form url.Values) (*Tokens, error) {
	form.Set(parameterClientID, ClientID)
	form.Set(parameterResource, s.Resource)

	response, err := post(ctx, httpClient, s.TokenEndpoint, form)
	if err != nil {
		return nil, err
	}

	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		return nil, refusal(response)
	}

	var tokens Tokens
	if err := json.NewDecoder(io.LimitReader(response.Body, maxBody)).Decode(&tokens); err != nil {
		return nil, repoerrors.Errorf("read the answer of the authorization server: %w", err)
	}

	if tokens.AccessToken == "" {
		return nil, repoerrors.Errorf("the authorization server answered without an access token")
	}

	return &tokens, nil
}

// Revoke ends this machine's session. The person's other machines stay signed
// in.
func (s *Server) Revoke(ctx context.Context, httpClient *http.Client, refreshToken string) error {
	response, err := post(ctx, httpClient, s.RevocationEndpoint, url.Values{
		"token": {refreshToken}, "token_type_hint": {"refresh_token"}, parameterClientID: {ClientID},
	})
	if err != nil {
		return err
	}

	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		return refusal(response)
	}

	return nil
}

// refusal is the error of RFC 6749 §5.2.
func refusal(response *http.Response) error {
	var problem struct {
		Error       string `json:"error"`
		Description string `json:"error_description"`
	}

	if err := json.NewDecoder(io.LimitReader(response.Body, maxBody)).Decode(&problem); err != nil || problem.Error == "" {
		return repoerrors.Errorf("the authorization server answered with status %d", response.StatusCode)
	}

	if problem.Error == "invalid_grant" {
		return repoerrors.Errorf("%w: %s", ErrRefused, problem.Description)
	}

	return repoerrors.Errorf("the authorization server answered %s: %s", problem.Error, problem.Description)
}

func getJSON(ctx context.Context, httpClient *http.Client, address string, into any) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, http.NoBody)
	if err != nil {
		return repoerrors.Errorf("ask %s: %w", address, err)
	}

	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", transport.UserAgent(transport.Musher))

	response, err := httpClient.Do(request)
	if err != nil {
		return repoerrors.Errorf("ask where to sign in: %w", err)
	}

	defer response.Body.Close()

	switch response.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return ErrUnsupported
	default:
		return repoerrors.Errorf("%s answered with status %d", address, response.StatusCode)
	}

	if err := json.NewDecoder(io.LimitReader(response.Body, maxBody)).Decode(into); err != nil {
		return repoerrors.Errorf("%s did not answer with JSON: %w", address, err)
	}

	return nil
}

// post sends a form that holds a secret, so it follows no redirect with it.
func post(ctx context.Context, httpClient *http.Client, address string, form url.Values) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, address, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, repoerrors.Errorf("ask the authorization server: %w", err)
	}

	request.Header.Set("Accept", "application/json")
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("User-Agent", transport.UserAgent(transport.Musher))

	direct := *httpClient
	direct.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	response, err := direct.Do(request)
	if err != nil {
		return nil, repoerrors.Errorf("ask the authorization server: %w", err)
	}

	return response, nil
}
