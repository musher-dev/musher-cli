package platform_test

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/platform"
)

// canary is what somebody typed into a spec, and a server repeats in every place that it
// has for words.
const canary = "hunter2-canary"

// fakeSpecs keeps specs, or refuses them.
type fakeSpecs struct {
	platform.API

	// newest is the digest of what the agent has sent, or "".
	newest string
	// managedBy is where the spec is changed.
	managedBy string
	// unread refuses to read it, empty the empty document, and text all others.
	unread, empty, text error
	isOld               bool

	calls []string
}

func (*fakeSpecs) ListOrganizations(context.Context) ([]client.Organization, error) {
	return acme(), nil
}

func (f *fakeSpecs) GetAgentSpec(_ context.Context, orgID, agentID string) (*client.AgentSpec, error) {
	f.calls = append(f.calls, "read "+orgID+" "+agentID)

	if f.unread != nil {
		return nil, f.unread
	}

	found := &client.AgentSpec{ManagedBy: f.managedBy}
	if f.newest != "" {
		found.Spec = &client.AgentSpecDocument{Revision: 3, SHA256: f.newest}
	}

	return found, nil
}

func (f *fakeSpecs) SendAgentSpec(_ context.Context, orgID, text string) (*client.AgentSpecSent, error) {
	f.calls = append(f.calls, "send "+orgID+" "+text)

	refused := f.text
	if text == "" {
		refused = f.empty
	}

	if refused != nil {
		return nil, refused
	}

	return &client.AgentSpecSent{Revision: 4, IsNew: !f.isOld}, nil
}

// repeats is a refusal that repeats the document wherever it can.
func repeats(status int, slug, detail string) error {
	return &client.HTTPStatusError{
		Operation: "PUT spec", Status: status, RequestID: "req-1", Detail: detail + canary, RetryAfter: 90 * time.Second,
		Problem: &client.Problem{
			Type: "https://api.musher.dev/errors/" + slug, Status: status, Title: canary, Detail: detail + canary,
			Errors: []client.ProblemItem{
				{Code: canary, Pointer: "/" + canary, Message: canary},
				{Code: "ERR_UNKNOWN_FIELD", Pointer: "/spec/" + canary, Message: canary, Detail: canary, Field: canary},
			},
		},
	}
}

func sendSpec(t *testing.T, api *fakeSpecs, agentID string) (sent *client.AgentSpecSent, told bool, refused *clierrors.CLIError) {
	t.Helper()

	sent, err := platform.New(api, platform.Scope{}).SendAgentSpec(t.Context(), &platform.AgentSpec{
		Text: "the text", SHA256: "abc", AgentID: agentID, Place: func(string) string { return "agent.yaml:12:3" },
		Before: func() {
			told = true

			if slices.Contains(api.calls, "send org-1 the text") {
				t.Error("it was sent before anybody was told")
			}
		},
	})

	if err != nil && !clierrors.As(err, &refused) {
		t.Fatalf("error = %v, want a CLIError", err)
	}

	return sent, told, refused
}

func TestSendAgentSpec(t *testing.T) {
	t.Parallel()

	const (
		read  = "read org-1 agent-1"
		probe = "send org-1 "
		send  = "send org-1 the text"
	)

	anAgent := refusal(http.StatusUnprocessableEntity, "spec-document-invalid", nil)
	off := refusal(http.StatusNotFound, "not-found", nil)

	for name, test := range map[string]struct {
		api     *fakeSpecs
		agentID string
		calls   []string
		isSent  bool
	}{
		"the first one":                {&fakeSpecs{}, "agent-1", []string{read, send}, true},
		"another text":                 {&fakeSpecs{newest: "abd"}, "agent-1", []string{read, send}, true},
		"the same text":                {&fakeSpecs{newest: "abc"}, "agent-1", []string{read}, false},
		"not offered here":             {&fakeSpecs{unread: off}, "agent-1", []string{read}, false},
		"an agent that may not read":   {&fakeSpecs{unread: refusal(http.StatusForbidden, "forbidden", nil), empty: anAgent}, "agent-1", []string{read, probe, send}, true},
		"an agent's key":               {&fakeSpecs{empty: anAgent}, "", []string{probe, send}, true},
		"an agent's key, the same":     {&fakeSpecs{empty: anAgent, isOld: true}, "", []string{probe, send}, false},
		"an agent's key, not offered":  {&fakeSpecs{empty: off}, "", []string{probe}, false},
		"turned off after the look up": {&fakeSpecs{text: off}, "agent-1", []string{read, send}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			sent, told, err := sendSpec(t, test.api, test.agentID)
			if err != nil || sent.IsNew != test.isSent || (sent.IsNew && sent.Revision != 4) {
				t.Errorf("got %+v, %v", sent, err)
			}

			if !slices.Equal(test.api.calls, test.calls) {
				t.Errorf("called %q, want %q", test.api.calls, test.calls)
			}

			if told != slices.Contains(test.calls, send) {
				t.Errorf("told %v", told)
			}
		})
	}
}

// TestAPersonsKeySendsNoSpec: the text does not even leave the machine.
func TestAPersonsKeySendsNoSpec(t *testing.T) {
	t.Parallel()

	api := &fakeSpecs{empty: repeats(http.StatusForbidden, "forbidden", "Only the agent itself may say this. ")}

	_, told, err := sendSpec(t, api, "")

	if err == nil || err.Code != clierrors.ExitPermission ||
		!strings.Contains(err.Message, "not sent, because this credential is not the agent's own") {
		t.Errorf("got %v", err)
	}

	if told || !slices.Equal(api.calls, []string{"send org-1 "}) {
		t.Errorf("told %v, called %q", told, api.calls)
	}
}

// TestASpecThatMusherKeeps: only that very conflict says so, whichever document meets it.
func TestASpecThatMusherKeeps(t *testing.T) {
	t.Parallel()

	locked := repeats(http.StatusConflict, "management-locked", "")

	for name, test := range map[string]struct {
		api  *fakeSpecs
		want bool
	}{
		"the file":           {&fakeSpecs{text: locked}, true},
		"the empty document": {&fakeSpecs{unread: refusal(http.StatusForbidden, "forbidden", nil), empty: locked}, true},
		"another conflict":   {&fakeSpecs{text: repeats(http.StatusConflict, "resource-conflict", "")}, false},
		"another status":     {&fakeSpecs{text: repeats(http.StatusForbidden, "management-locked", "")}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := platform.New(test.api, platform.Scope{}).SendAgentSpec(t.Context(), &platform.AgentSpec{Text: "the text", AgentID: "agent-1"})
			if err == nil || errors.Is(err, platform.ErrSpecKeptInMusher) != test.want {
				t.Errorf("got %v", err)
			}
		})
	}
}

// TestAMovedSpecStaysHere: who keeps the spec is known before anything is sent, and said for
// the same text too.
func TestAMovedSpecStaysHere(t *testing.T) {
	t.Parallel()

	for name, newest := range map[string]string{"the same text": "abc", "another text": "abd"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			api := &fakeSpecs{newest: newest, managedBy: client.SpecManagedByMusher}

			_, err := platform.New(api, platform.Scope{}).SendAgentSpec(t.Context(), &platform.AgentSpec{
				Text: "the text", SHA256: "abc", AgentID: "agent-1", Before: func() { t.Error("it said that the file is sent") },
			})
			if !errors.Is(err, platform.ErrSpecKeptInMusher) || !slices.Equal(api.calls, []string{"read org-1 agent-1"}) {
				t.Errorf("got %v, called %q", err, api.calls)
			}
		})
	}
}

// TestWhyASpecIsNotTaken is about the words for each answer, none of which are Musher's.
func TestWhyASpecIsNotTaken(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		refused error
		code    int
		message string
		hint    string
	}{
		"signed out":     {repeats(401, "unauthorized", ""), clierrors.ExitAuth, "does not accept this credential", ""},
		"another slug":   {repeats(409, "agent-slug-mismatch", ""), clierrors.ExitConflict, "not the one Musher knows this agent by", "keeps its slug"},
		"a taken slug":   {repeats(409, "agent-slug-taken", ""), clierrors.ExitConflict, "another agent of the organization", "slug of its own"},
		"full":           {repeats(409, "resource-conflict", "The agent already has 1000 revisions of its document. "), clierrors.ExitConflict, "no more revisions", "stay as they are"},
		"runs on Musher": {repeats(409, "resource-conflict", "It runs on Musher. "), clierrors.ExitConflict, "runs outside Musher", ""},
		"a new conflict": {repeats(409, "something-else", ""), clierrors.ExitConflict, "Musher did not take the spec", ""},
		"too large":      {repeats(413, "request-body-too-large", ""), clierrors.ExitGeneral, "larger than Musher keeps", ""},
		"not valid": {
			repeats(422, "spec-document-invalid", ""), clierrors.ExitInvalidSpec,
			"passed the check here: ERR_UNKNOWN_FIELD at agent.yaml:12:3", "another release of the specification",
		},
		"too often": {repeats(429, "rate-limit-exceeded", ""), clierrors.ExitRateLimited, "asked too often", "Musher asked for 1m30s before another try"},
		"trouble":   {repeats(500, "internal-error", ""), clierrors.ExitNetwork, "has trouble now", ""},
		"away":      {repeats(503, "service-unavailable", ""), clierrors.ExitNetwork, "has trouble now", "1m30s"},
		"no answer": {&client.RequestError{Cause: errors.New("refused")}, clierrors.ExitNetwork, "did not say whether it has the spec", ""},
		"too late":  {&client.RequestError{Cause: context.DeadlineExceeded}, clierrors.ExitTimeout, "did not answer about the spec in time", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, _, cliErr := sendSpec(t, &fakeSpecs{text: test.refused}, "agent-1")
			if cliErr == nil {
				t.Fatal("got no error")
			}

			if cliErr.Code != test.code || !strings.Contains(cliErr.Message, test.message) || !strings.Contains(cliErr.Hint, test.hint) {
				t.Errorf("got %+v, want exit code %d", cliErr, test.code)
			}

			for _, said := range []string{cliErr.Error(), cliErr.Hint, strings.Join(cliErr.Details, " ")} {
				if strings.Contains(said, canary) {
					t.Errorf("it repeats the document: %q", said)
				}
			}
		})
	}
}
