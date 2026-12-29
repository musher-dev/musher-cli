// Package desktest is the platform that a worklist is synced to under test. It has
// one desk, and claims, applies and refuses as the platform does. Every request and
// answer is held to the contract that internal/client is held to.
package desktest

import (
	"bytes"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/musher-dev/musher-cli/internal/client"
	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/testutil/bridgetest"
)

// The desk, and two agents who may staff it. Each signs in with its ID as the key.
const (
	URL          = "https://api.example.test"
	Organization = "0195f2a0-0000-7000-8000-0000000000f1"
	Desk         = "0195f2a0-0000-7000-8000-0000000000f2"
	Handle       = "support"
	Agent        = "0195f2a0-0000-7000-8000-0000000000a1"
	Other        = "0195f2a0-0000-7000-8000-0000000000a2"

	now       = "2026-12-29T12:00:00Z"
	mediaType = "Content-Type"
	mediaJSON = "application/json"
)

// The operations that a Fault can meet.
const (
	List  = "list"
	Get   = "get"
	Claim = "claim"
	Sync  = "sync"
)

// Object is a JSON object.
type Object = map[string]any

// Fault is what goes wrong with one request. The zero value is nothing.
type Fault struct {
	// Status refuses the request, and RetryAfter asks for a wait in seconds.
	Status, RetryAfter int
	// IsLost does what is asked, and then breaks the connection.
	IsLost bool
	// Before runs first, as what somebody else does would.
	Before func()
}

// Platform is the fake.
type Platform struct {
	testing.TB

	// Fault says what goes wrong with the nth request of an operation, counted from
	// 1. It is nil when nothing does.
	Fault func(operation string, count int) Fault
	// PageSize is how many of Musher's own changes one answer has, or 0 for all.
	PageSize int
	// IsDown refuses every request, those for the desk itself included.
	IsDown bool

	schemas map[string]*jsonschema.Schema

	mu     sync.Mutex
	counts map[string]int
	sends  []Object
	desk   desk
}

// New makes a platform with an empty desk.
func New(tb testing.TB) *Platform {
	tb.Helper()

	platform := &Platform{TB: tb, schemas: map[string]*jsonschema.Schema{}, counts: map[string]int{}}
	platform.desk.items, platform.desk.name = map[string]Object{}, "Support"

	compiler := jsonschema.NewCompiler()
	contract := filepath.Join(bridgetest.Root(tb), "internal", "client", "testdata", "desk-writer-contract.json")

	for _, name := range []string{
		"ClaimDeskWorklistRequest", "DeskWorklistClaimResponse", "SyncDeskWorklistRequest", "DeskWorklistSyncResponse",
		"WorkItemListResponse", "WorkItemResponse", "SentWorkItem",
	} {
		schema, err := compiler.Compile(contract + "#/components/schemas/" + name)
		if err != nil {
			tb.Fatal(err)
		}

		platform.schemas[name] = schema
	}

	return platform
}

// Client is a client that opens no connection, so that it also works in a test that
// has a time of its own.
func (p *Platform) Client(holder string) *client.Client {
	return client.NewWithHTTPClient(URL, holder, &http.Client{Transport: transport{p}})
}

type transport struct{ handler http.Handler }

func (t transport) RoundTrip(request *http.Request) (response *http.Response, err error) {
	defer func() {
		if recover() != nil {
			response, err = nil, repoerrors.Errorf("the connection broke")
		}
	}()

	if ctxErr := request.Context().Err(); ctxErr != nil {
		return nil, ctxErr //nolint:wrapcheck // as a transport does
	}

	recorder := httptest.NewRecorder()
	t.handler.ServeHTTP(recorder, request)

	return recorder.Result(), nil
}

// ServeHTTP answers a request, once what goes wrong with it has.
func (p *Platform) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if p.IsDown {
		p.write(w, http.StatusServiceUnavailable, "", problem("fault", nil))

		return
	}

	path := strings.TrimPrefix(r.URL.Path, "/v1/organizations")
	deskPath := "/" + Organization + "/desks"

	if r.Method != http.MethodGet && !strings.Contains(path, "/worklist:") {
		status, body := p.direct()
		p.write(w, status, "", body)

		return
	}

	switch path {
	case "":
		p.write(w, http.StatusOK, "", page(Object{"id": Organization, "name": "Acme", "handle": "acme"}))
	case deskPath:
		p.write(w, http.StatusOK, "", page(Object{"id": Desk, "name": p.deskName(), "handle": Handle}))
	case deskPath + "/" + Desk:
		p.write(w, http.StatusOK, "", Object{"id": Desk, "name": p.deskName(), "handle": Handle, "readiness": Object{}})
	case deskPath + "/" + Desk + "/worklist":
		p.meet(w, r, List, "WorkItemListResponse", func() (int, any) { return p.list(r) })
	case deskPath + "/" + Desk + "/worklist:claim":
		p.meet(w, r, Claim, "DeskWorklistClaimResponse", func() (int, any) { return p.claim(p.read(r, "ClaimDeskWorklistRequest"), caller(r)) })
	case deskPath + "/" + Desk + "/worklist:sync":
		p.meet(w, r, Sync, "DeskWorklistSyncResponse", func() (int, any) { return p.sync(p.read(r, "SyncDeskWorklistRequest"), caller(r)) })
	default:
		ref, isItem := strings.CutPrefix(path, deskPath+"/"+Desk+"/worklist/")
		if !isItem {
			p.write(w, http.StatusNotFound, "", problem("not-found", nil))

			return
		}

		p.meet(w, r, Get, "WorkItemResponse", func() (int, any) { return p.get(ref) })
	}
}

func (p *Platform) deskName() string {
	p.mu.Lock()
	defer p.mu.Unlock()

	return p.desk.name
}

// direct is what a direct change meets. This platform has none that works.
func (p *Platform) direct() (status int, body any) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if current := p.desk.current(); current != nil {
		return http.StatusConflict, problem(client.SlugDeskHasWriter, Object{"writer": current.response()})
	}

	return http.StatusNotFound, problem("not-found", nil)
}

func caller(r *http.Request) string {
	return strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
}

func (p *Platform) meet(w http.ResponseWriter, r *http.Request, operation, answer string, answered func() (int, any)) {
	p.mu.Lock()
	p.counts[operation]++
	count := p.counts[operation]
	p.mu.Unlock()

	var fault Fault
	if p.Fault != nil {
		fault = p.Fault(operation, count)
	}

	if fault.Before != nil {
		fault.Before()
	}

	if fault.Status != 0 {
		if fault.RetryAfter != 0 {
			w.Header().Set("Retry-After", strconv.Itoa(fault.RetryAfter))
		}

		p.write(w, fault.Status, "", problem("fault", nil))

		return
	}

	// Whoever hung up is not served any more, but one that hangs up later is.
	if r.Context().Err() != nil {
		panic(http.ErrAbortHandler)
	}

	p.mu.Lock()
	status, body := answered()
	raw, err := json.Marshal(body) // before anybody changes what it is made of
	p.mu.Unlock()

	if err != nil {
		p.Error(err)
	}

	if fault.IsLost {
		panic(http.ErrAbortHandler)
	}

	if status != http.StatusOK {
		answer = ""
	}

	p.write(w, status, answer, json.RawMessage(raw))
}

// read decodes a request, and holds it to its schema and the platform's limits.
func (p *Platform) read(r *http.Request, name string) Object {
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		p.Error(err)
	}

	if len(raw) > client.MaxSentBytes {
		p.Errorf("a request has %d bytes, and %d is the limit", len(raw), client.MaxSentBytes)
	}

	p.hold(raw, name)

	var body Object
	if err := json.Unmarshal(raw, &body); err != nil {
		p.Error(err)
	}

	return body
}

func (p *Platform) hold(raw []byte, name string) {
	document, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		p.Error(err)

		return
	}

	if err := p.schemas[name].Validate(document); err != nil {
		p.Errorf("%s breaks the contract: %v", name, err)
	}
}

func (p *Platform) write(w http.ResponseWriter, status int, schema string, body any) {
	raw, err := json.Marshal(body)
	if err != nil {
		p.Error(err)
	}

	if schema != "" {
		p.hold(raw, schema)
	}

	w.Header().Set(mediaType, mediaJSON)
	w.WriteHeader(status)

	if _, err := w.Write(raw); err != nil {
		p.Logf("the answer was not read: %v", err)
	}
}

func page(items ...any) Object {
	return Object{"data": items, "meta": Object{"hasMore": false, "nextCursor": nil}}
}

func problem(slug string, more Object) Object {
	body := Object{"type": "https://api.musher.dev/errors/" + slug, "title": slug, "detail": "said by the fake"}
	maps.Copy(body, more)

	return body
}
