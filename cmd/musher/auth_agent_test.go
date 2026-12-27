package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/musher-dev/musher-cli/internal/auth"
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/config"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/terminal"
	"github.com/musher-dev/musher-cli/internal/testutil"
)

const (
	agentsPath  = "/v1/organizations/org-1/agents"
	membersPath = "/v1/organizations/org-1/members"
	rolePath    = "/v1/organizations/org-1/roles/role-1"
	forbidden   = 403

	organizationsPath = "/v1/organizations"

	balto = `{"id": "agent-1", "displayName": "Balto", "title": "Looks after the platform", "isCaller": true, "connections": [
		{"approvedByUserId": "user-9", "roleId": "role-9", "clientName": "Claude Code", "isConnected": true},
		{"approvedByUserId": "user-1", "roleId": "role-1", "clientName": "Musher CLI", "isConnected": true},
		{"approvedByUserId": "user-9", "roleId": "role-9", "clientName": "Musher CLI", "isConnected": false}]}`
	someoneElse = `{"id": "agent-2", "displayName": "Togo", "title": "Answers customers", "isCaller": false, "connections": []}`
	// oldAgent is an agent as platform-api 48 sends it.
	oldAgent = `{"id": "agent-2", "displayName": "Togo", "title": "Answers customers", "phase": "ACTIVE"}`
)

func pageOf(items ...string) string {
	return `{"data": [` + strings.Join(items, ",") + `], "meta": {"hasMore": false, "nextCursor": null}}`
}

// agentPlatform is an API with an organization and an agent, who is the caller.
type agentPlatform struct {
	*testutil.SignInPlatform
}

func newAgentPlatform(t *testing.T) *agentPlatform {
	t.Helper()

	dir := t.TempDir()
	t.Setenv("MUSHER_DATA_HOME", filepath.Join(dir, "data"))
	t.Setenv("MUSHER_STATE_HOME", filepath.Join(dir, "state"))
	t.Setenv("MUSHER_CONFIG_HOME", filepath.Join(dir, "config"))
	t.Setenv("MUSHER_API_KEY", "")

	fake := &agentPlatform{testutil.NewSignInPlatform(t)}
	t.Setenv("MUSHER_API_URL", fake.URL)
	t.Cleanup(func() { _ = auth.DeleteSession(fake.URL, config.DefaultProfile) })

	fake.Answers[organizationsPath] = pageOf(`{"id": "org-1", "name": "Acme", "handle": "acme"}`)
	fake.Answers[agentsPath] = pageOf(someoneElse, balto)
	fake.Answers[membersPath] = pageOf(`{"userId": "user-9", "displayName": "Nobody", "email": "n@example.com"}`,
		`{"userId": "user-1", "displayName": "Ada Lovelace", "email": "ada@example.com"}`)
	fake.Answers[rolePath] = `{"id": "role-1", "name": "viewer"}`

	return fake
}

// run runs a command line with a person who opens the link it shows.
func (p *agentPlatform) run(t *testing.T, args ...string) (stdout, stderr string, err error) {
	t.Helper()

	var answer bytes.Buffer

	reader := p.Person(t)
	root := newRootCmdWithOutput(output.NewWriter(&answer, reader, &terminal.Info{}))
	root.SilenceErrors, root.SilenceUsage = true, true
	root.SetArgs(append([]string{"--no-input"}, args...))

	err = root.Execute()

	reader.Wait()

	return answer.String(), reader.String(), err
}

func (p *agentPlatform) keptSession() (auth.StoredSession, bool) {
	return auth.GetSession(p.URL, config.DefaultProfile)
}

func wantFailure(t *testing.T, err error, code int, texts ...string) {
	t.Helper()

	var cliErr *clierrors.CLIError
	if !clierrors.As(err, &cliErr) || cliErr.Code != code {
		t.Fatalf("error = %v, want exit code %d", err, code)
	}

	for _, text := range texts {
		if !strings.Contains(cliErr.Message+"\n"+cliErr.Hint, text) {
			t.Errorf("error = %q, hint %q, want %q in it", cliErr.Message, cliErr.Hint, text)
		}
	}
}

func TestAnAgentSignsInAsItself(t *testing.T) {
	fake := newAgentPlatform(t)

	_, stderr, err := fake.run(t, "auth", "login", "--no-browser", "--agent", " Balto ", "--title", "Looks after the platform")
	if err != nil {
		t.Fatalf("login: %v", err)
	}

	if name, title := fake.Link().Get("agent_name"), fake.Link().Get("agent_title"); name != "Balto" || title != "Looks after the platform" {
		t.Errorf("asked for %q, %q", name, title)
	}

	for _, said := range []string{"Signed in as the agent Balto", "Run 'musher agent report' beside it"} {
		if !strings.Contains(stderr, said) {
			t.Errorf("stderr = %q, want %q in it", stderr, said)
		}
	}

	if kept, ok := fake.keptSession(); !ok || kept.RefreshToken != "refresh" || fake.Revoked() != "" {
		t.Errorf("kept %v, revoked %q, want the session kept", ok, fake.Revoked())
	}
}

// TestAPersonSignsInAsBefore: without --agent nothing is asked about agents.
func TestAPersonSignsInAsBefore(t *testing.T) {
	fake := newAgentPlatform(t)
	fake.TakesAgents(false)

	_, stderr, err := fake.run(t, "auth", "login", "--no-browser")
	if err != nil {
		t.Fatalf("login: %v", err)
	}

	if fake.Link().Has("agent_name") || fake.Link().Has("agent_title") {
		t.Errorf("the link names an agent: %v", fake.Link())
	}

	if strings.Contains(fake.Calls(), agentsPath) || !strings.Contains(stderr, "Signed in\n") {
		t.Errorf("calls = %v, stderr = %q", fake.Calls(), stderr)
	}

	if _, ok := fake.keptSession(); !ok {
		t.Error("the session was not kept")
	}
}

func TestAnAPIWithoutAgentsIsRefusedBeforeTheBrowser(t *testing.T) {
	for name, change := range map[string]func(*agentPlatform){
		"it does not take a name":   func(fake *agentPlatform) { fake.TakesAgents(false) },
		"it has no browser sign-in": func(fake *agentPlatform) { fake.HasNoSignIn() },
	} {
		t.Run(name, func(t *testing.T) {
			fake := newAgentPlatform(t)
			change(fake)

			_, stderr, err := fake.run(t, "auth", "login", "--no-browser", "--agent", "Balto")
			wantFailure(t, err, clierrors.ExitAuth, "cannot sign an agent in as itself yet")

			if fake.Link() != nil || strings.Contains(stderr, "Open this link") {
				t.Errorf("a sign-in was started: %q", stderr)
			}
		})
	}
}

// TestASignInThatIsNotTheAgentIsNotKept: the agent must not go on under the name
// of the person who approved it, nor lose the sign-in it had.
func TestASignInThatIsNotTheAgentIsNotKept(t *testing.T) {
	for name, test := range map[string]struct {
		change func(*agentPlatform)
		code   int
		want   string
	}{
		"approved as the person": {
			func(fake *agentPlatform) { fake.Answers[agentsPath] = pageOf(someoneElse) },
			clierrors.ExitAuth, "approved to act as a person, not as the agent Balto",
		},
		"agents cannot be read": {
			func(fake *agentPlatform) { fake.Statuses[agentsPath] = forbidden },
			clierrors.ExitPermission, "Could not check",
		},
		"agents are off for the organization": {
			func(fake *agentPlatform) { fake.Statuses[agentsPath] = 404 },
			clierrors.ExitNotFound, "Agents are not turned on for the organization Acme. Could not check",
		},
		"organizations cannot be read": {
			func(fake *agentPlatform) { fake.Statuses[organizationsPath] = forbidden },
			clierrors.ExitPermission, "Could not check",
		},
		"no organization": {
			func(fake *agentPlatform) { fake.Answers[organizationsPath] = pageOf() },
			clierrors.ExitPermission, "Could not check",
		},
	} {
		t.Run(name, func(t *testing.T) {
			fake := newAgentPlatform(t)
			test.change(fake)

			before := &auth.StoredSession{AccessToken: "earlier", RefreshToken: "earlier", ExpiresAt: time.Now().Add(time.Hour)}
			if err := auth.StoreSession(fake.URL, config.DefaultProfile, before); err != nil {
				t.Fatal(err)
			}

			_, stderr, err := fake.run(t, "auth", "login", "--no-browser", "--agent", "Balto")
			wantFailure(t, err, test.code, test.want, "not kept")

			if strings.Contains(stderr, "Signed in") {
				t.Errorf("stderr claims success: %q", stderr)
			}

			if fake.Revoked() != "refresh" {
				t.Errorf("revoked %q, want the new sign-in ended", fake.Revoked())
			}

			if kept, _ := fake.keptSession(); kept.RefreshToken != "earlier" {
				t.Errorf("kept %q, want the earlier sign-in", kept.RefreshToken)
			}
		})
	}
}

func TestAgentFlagsAreChecked(t *testing.T) {
	for name, test := range map[string]struct {
		args []string
		want string
	}{
		"a title alone":       {[]string{"--title", "Looks after the platform"}, "--title needs --agent"},
		"no name":             {[]string{"--agent", ""}, "--agent must be one line of 1 to 64 characters"},
		"a blank name":        {[]string{"--agent", "  "}, "--agent must be"},
		"a long name":         {[]string{"--agent", strings.Repeat("é", 65)}, "--agent must be"},
		"two lines":           {[]string{"--agent", "Balto\nTogo"}, "--agent must be"},
		"a hidden character":  {[]string{"--agent", "Bal\u200bto"}, "--agent must be"},
		"a line separator":    {[]string{"--agent", "Bal\u2028to"}, "--agent must be"},
		"not text":            {[]string{"--agent", "Bal\xffto"}, "--agent must be"},
		"a blank title":       {[]string{"--agent", "Balto", "--title", ""}, "--title must be one line of 1 to 120 characters"},
		"a long title":        {[]string{"--agent", "Balto", "--title", strings.Repeat("x", 121)}, "--title must be"},
		"with a password":     {[]string{"--agent", "Balto", "--password"}, "password"},
		"with an API key":     {[]string{"--agent", "Balto", "--api-key", "-"}, "api-key"},
		"with a key as it is": {[]string{"--agent", "Balto", "--no-verify"}, "no-verify"},
	} {
		t.Run(name, func(t *testing.T) {
			fake := newAgentPlatform(t)

			_, _, err := fake.run(t, append([]string{"auth", "login"}, test.args...)...)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("error = %v, want %q in it", err, test.want)
			}

			if fake.Calls() != "" {
				t.Errorf("the API was asked: %v", fake.Calls())
			}
		})
	}
}

func TestTheLongestAgentNameIsAccepted(t *testing.T) {
	if !isOneLine(strings.Repeat("é", agentNameLimit), agentNameLimit) {
		t.Error("a name of 64 characters was refused")
	}
}

func TestAnAgentDoesNotSignInBesideAnAPIKey(t *testing.T) {
	fake := newAgentPlatform(t)
	t.Setenv("MUSHER_API_KEY", wellFormedKey)

	_, _, err := fake.run(t, "auth", "login", "--agent", "Balto", "--no-browser")
	wantFailure(t, err, clierrors.ExitUsage, "MUSHER_API_KEY is set")
}

func TestAnAgentWithNobodyThereIsNotToldToActAsAPerson(t *testing.T) {
	fake := newAgentPlatform(t)

	_, _, err := fake.run(t, "auth", "login", "--agent", "Balto")
	wantFailure(t, err, clierrors.ExitUsage, "Add --web")

	if strings.Contains(err.(*clierrors.CLIError).Hint, "MUSHER_API_KEY") { //nolint:errorlint,forcetypeassert // wantFailure checked it
		t.Errorf("hint = %v", err)
	}
}

// signedIn keeps a session, as a login would.
func (p *agentPlatform) signedIn(t *testing.T) {
	t.Helper()

	session := &auth.StoredSession{AccessToken: "access", RefreshToken: "refresh", ExpiresAt: time.Now().Add(time.Hour)}
	if err := auth.StoreSession(p.URL, config.DefaultProfile, session); err != nil {
		t.Fatal(err)
	}
}

func TestStatusSaysWhichAgentItIs(t *testing.T) {
	fake := newAgentPlatform(t)
	fake.signedIn(t)

	stdout, _, err := fake.run(t, "auth", "status")
	if err != nil {
		t.Fatalf("status: %v", err)
	}

	want := "Checking credentials... done\n\nActs as:\n  Balto (Looks after the platform)\n  Approved by: Ada Lovelace\n  Role:        viewer\n" +
		"\nOrganizations:\n  Acme (acme)\n"
	if stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}

	stdout, _, err = fake.run(t, "--json", "auth", "status")
	if err != nil {
		t.Fatalf("status --json: %v", err)
	}

	wantJSON := `"agent":{"id":"agent-1","name":"Balto","title":"Looks after the platform",` +
		`"approvedBy":{"id":"user-1","name":"Ada Lovelace"},"role":{"id":"role-1","name":"viewer"}}`
	if !strings.Contains(stdout, wantJSON) {
		t.Errorf("stdout = %s, want %s in it", stdout, wantJSON)
	}
}

func TestStatusGivesTheIDOfWhatItCannotRead(t *testing.T) {
	fake := newAgentPlatform(t)
	fake.signedIn(t)
	fake.Statuses[membersPath], fake.Statuses[rolePath] = forbidden, forbidden

	stdout, _, err := fake.run(t, "auth", "status")
	if err != nil || !strings.Contains(stdout, "Approved by: user-1 (this sign-in cannot read the name)\n  Role:        role-1 (this sign-in cannot read the name)\n") {
		t.Errorf("stdout = %q, %v", stdout, err)
	}
}

// TestStatusOfAPersonIsAsBefore also covers an API that knows no agents, or none
// that sign themselves in.
func TestStatusOfAPersonIsAsBefore(t *testing.T) {
	for name, change := range map[string]func(*agentPlatform){
		"a person":            func(fake *agentPlatform) { fake.Answers[agentsPath] = pageOf(someoneElse) },
		"an old API":          func(fake *agentPlatform) { fake.Answers[agentsPath] = pageOf(oldAgent) },
		"agents switched off": func(fake *agentPlatform) { delete(fake.Answers, agentsPath) },
	} {
		t.Run(name, func(t *testing.T) {
			fake := newAgentPlatform(t)
			fake.signedIn(t)
			change(fake)

			stdout, stderr, err := fake.run(t, "auth", "status")
			if err != nil || stdout != "Checking credentials... done\n\nOrganizations:\n  Acme (acme)\n" || strings.Contains(stderr, "agent") {
				t.Errorf("stdout = %q, stderr = %q, %v", stdout, stderr, err)
			}

			stdout, _, err = fake.run(t, "--json", "auth", "status")
			if err != nil || strings.Contains(stdout, `"agent"`) || strings.Contains(stdout, `"warning"`) {
				t.Errorf("stdout = %s, %v", stdout, err)
			}
		})
	}
}

func TestStatusSaysWhenItCannotTell(t *testing.T) {
	fake := newAgentPlatform(t)
	fake.signedIn(t)
	fake.Statuses[agentsPath] = forbidden

	stdout, stderr, err := fake.run(t, "auth", "status")
	if err != nil || !strings.Contains(stderr, "Could not check whether this credential acts as an agent") || !strings.Contains(stdout, "Acme") {
		t.Errorf("stdout = %q, stderr = %q, %v", stdout, stderr, err)
	}

	// A narrow key often cannot read agents, and that says nothing about it.
	t.Setenv("MUSHER_API_KEY", wellFormedKey)

	if _, stderr, err = fake.run(t, "auth", "status"); err != nil || strings.Contains(stderr, "Could not check") {
		t.Errorf("with a key: stderr = %q, %v", stderr, err)
	}
}

func TestApprovalOf(t *testing.T) {
	t.Parallel()

	here := func(approver, role string) client.AgentConnection {
		return client.AgentConnection{ApprovedByUserID: approver, RoleID: role, ClientName: ownClientName, IsConnected: true}
	}

	for name, test := range map[string]struct {
		connections    []client.AgentConnection
		approver, role string
	}{
		"none":                {nil, "", ""},
		"one":                 {[]client.AgentConnection{here("a", "r")}, "a", "r"},
		"two approvers":       {[]client.AgentConnection{here("a", "r"), here("b", "r")}, "", "r"},
		"and the first again": {[]client.AgentConnection{here("a", "r"), here("b", "s"), here("a", "r")}, "", ""},
	} {
		if approver, role := approvalOf(test.connections); approver != test.approver || role != test.role {
			t.Errorf("%s: approvalOf = %q, %q, want %q, %q", name, approver, role, test.approver, test.role)
		}
	}
}
