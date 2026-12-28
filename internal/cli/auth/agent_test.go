package auth

import (
	"strings"
	"testing"
	"time"

	"github.com/musher-dev/musher-cli/internal/auth"
	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/config"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/testutil/authtest"
)

const (
	forbidden = 403

	// oldAgent is an agent as platform-api 48 sends it.
	oldAgent = `{"id": "agent-2", "displayName": "Togo", "title": "Answers customers", "phase": "ACTIVE"}`
)

// run runs a command line with a person who opens the link it shows.
func run(t *testing.T, fake *authtest.AgentPlatform, args ...string) (stdout, stderr string, err error) {
	t.Helper()

	person := fake.Person(t)
	stdout, err = clitest.ExecuteOnline(t, New(kit.Factory{}), person, args...)

	person.Wait()

	return stdout, person.String(), err
}

func TestAnAgentSignsInAsItself(t *testing.T) {
	fake := authtest.NewAgentPlatform(t)

	_, stderr, err := run(t, fake, "auth", "login", "--no-browser", "--agent", " Balto ", "--title", "Looks after the platform")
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

	if kept, ok := fake.KeptSession(); !ok || kept.RefreshToken != "refresh" || fake.Revoked() != "" {
		t.Errorf("kept %v, revoked %q, want the session kept", ok, fake.Revoked())
	}
}

// TestAPersonSignsInAsBefore: without --agent nothing is asked about agents.
func TestAPersonSignsInAsBefore(t *testing.T) {
	fake := authtest.NewAgentPlatform(t)
	fake.TakesAgents(false)

	_, stderr, err := run(t, fake, "auth", "login", "--no-browser")
	if err != nil {
		t.Fatalf("login: %v", err)
	}

	if fake.Link().Has("agent_name") || fake.Link().Has("agent_title") {
		t.Errorf("the link names an agent: %v", fake.Link())
	}

	if strings.Contains(fake.Calls(), authtest.AgentsPath) || !strings.Contains(stderr, "Signed in\n") {
		t.Errorf("calls = %v, stderr = %q", fake.Calls(), stderr)
	}

	if _, ok := fake.KeptSession(); !ok {
		t.Error("the session was not kept")
	}
}

func TestAnAPIWithoutAgentsIsRefusedBeforeTheBrowser(t *testing.T) {
	for name, change := range map[string]func(*authtest.AgentPlatform){
		"it does not take a name":   func(fake *authtest.AgentPlatform) { fake.TakesAgents(false) },
		"it has no browser sign-in": func(fake *authtest.AgentPlatform) { fake.HasNoSignIn() },
	} {
		t.Run(name, func(t *testing.T) {
			fake := authtest.NewAgentPlatform(t)
			change(fake)

			_, stderr, err := run(t, fake, "auth", "login", "--no-browser", "--agent", "Balto")
			clitest.WantCLIError(t, err, clierrors.ExitAuth, "cannot sign an agent in as itself yet")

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
		change func(*authtest.AgentPlatform)
		code   int
		want   string
	}{
		"approved as the person": {
			func(fake *authtest.AgentPlatform) {
				fake.Answers[authtest.AgentsPath] = authtest.PageOf(authtest.SomeoneElse)
			},
			clierrors.ExitAuth, "approved to act as a person, not as the agent Balto",
		},
		"agents cannot be read": {
			func(fake *authtest.AgentPlatform) { fake.Statuses[authtest.AgentsPath] = forbidden },
			clierrors.ExitPermission, "Could not check",
		},
		"agents are off for the organization": {
			func(fake *authtest.AgentPlatform) { fake.Statuses[authtest.AgentsPath] = 404 },
			clierrors.ExitNotFound, "Agents are not turned on for the organization Acme. Could not check",
		},
		"organizations cannot be read": {
			func(fake *authtest.AgentPlatform) { fake.Statuses[authtest.OrganizationsPath] = forbidden },
			clierrors.ExitPermission, "Could not check",
		},
		"no organization": {
			func(fake *authtest.AgentPlatform) { fake.Answers[authtest.OrganizationsPath] = authtest.PageOf() },
			clierrors.ExitPermission, "Could not check",
		},
	} {
		t.Run(name, func(t *testing.T) {
			fake := authtest.NewAgentPlatform(t)
			test.change(fake)

			before := &auth.StoredSession{AccessToken: "earlier", RefreshToken: "earlier", ExpiresAt: time.Now().Add(time.Hour)}
			if err := auth.StoreSession(fake.URL, config.DefaultProfile, before); err != nil {
				t.Fatal(err)
			}

			_, stderr, err := run(t, fake, "auth", "login", "--no-browser", "--agent", "Balto")
			clitest.WantCLIError(t, err, test.code, test.want, "not kept")

			if strings.Contains(stderr, "Signed in") {
				t.Errorf("stderr claims success: %q", stderr)
			}

			if fake.Revoked() != "refresh" {
				t.Errorf("revoked %q, want the new sign-in ended", fake.Revoked())
			}

			if kept, _ := fake.KeptSession(); kept.RefreshToken != "earlier" {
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
		"no name":             {[]string{"--agent", ""}, "--agent must be one line of 1 to 200 characters"},
		"a blank name":        {[]string{"--agent", "  "}, "--agent must be"},
		"a long name":         {[]string{"--agent", strings.Repeat("é", 201)}, "--agent must be"},
		"two lines":           {[]string{"--agent", "Balto\nTogo"}, "--agent must be"},
		"a hidden character":  {[]string{"--agent", "Bal\u200bto"}, "--agent must be"},
		"a line separator":    {[]string{"--agent", "Bal\u2028to"}, "--agent must be"},
		"not text":            {[]string{"--agent", "Bal\xffto"}, "--agent must be"},
		"a blank title":       {[]string{"--agent", "Balto", "--title", ""}, "--title must be one line of 1 to 200 characters"},
		"a long title":        {[]string{"--agent", "Balto", "--title", strings.Repeat("x", 201)}, "--title must be"},
		"with a password":     {[]string{"--agent", "Balto", "--password"}, "password"},
		"with an API key":     {[]string{"--agent", "Balto", "--api-key", "-"}, "api-key"},
		"with a key as it is": {[]string{"--agent", "Balto", "--no-verify"}, "no-verify"},
	} {
		t.Run(name, func(t *testing.T) {
			fake := authtest.NewAgentPlatform(t)

			_, _, err := run(t, fake, append([]string{"auth", "login"}, test.args...)...)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("error = %v, want %q in it", err, test.want)
			}

			if fake.Calls() != "" {
				t.Errorf("the API was asked: %v", fake.Calls())
			}
		})
	}
}

func TestAnAgentDoesNotSignInBesideAnAPIKey(t *testing.T) {
	fake := authtest.NewAgentPlatform(t)
	t.Setenv("MUSHER_API_KEY", wellFormedKey)

	_, _, err := run(t, fake, "auth", "login", "--agent", "Balto", "--no-browser")
	clitest.WantCLIError(t, err, clierrors.ExitUsage, "MUSHER_API_KEY is set")
}

func TestAnAgentWithNobodyThereIsNotToldToActAsAPerson(t *testing.T) {
	fake := authtest.NewAgentPlatform(t)

	_, _, err := run(t, fake, "auth", "login", "--agent", "Balto")
	clitest.WantCLIError(t, err, clierrors.ExitUsage, "Add --web")

	if strings.Contains(err.(*clierrors.CLIError).Hint, "MUSHER_API_KEY") { //nolint:errorlint,forcetypeassert // wantFailure checked it
		t.Errorf("hint = %v", err)
	}
}

func TestStatusSaysWhichAgentItIs(t *testing.T) {
	fake := authtest.NewAgentPlatform(t)
	fake.SignIn(t)

	stdout, _, err := run(t, fake, "auth", "status")
	if err != nil {
		t.Fatalf("status: %v", err)
	}

	want := "Checking credentials... done\n\nActs as:\n  Balto (Looks after the platform)\n  Approved by: Ada Lovelace\n  Role:        viewer\n" +
		"\nOrganizations:\n  Acme (acme)\n"
	if stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}

	stdout, _, err = run(t, fake, "--json", "auth", "status")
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
	fake := authtest.NewAgentPlatform(t)
	fake.SignIn(t)
	fake.Statuses[authtest.MembersPath], fake.Statuses[authtest.RolePath] = forbidden, forbidden

	stdout, _, err := run(t, fake, "auth", "status")
	if err != nil || !strings.Contains(stdout, "Approved by: user-1 (this sign-in cannot read the name)\n  Role:        role-1 (this sign-in cannot read the name)\n") {
		t.Errorf("stdout = %q, %v", stdout, err)
	}
}

// TestStatusOfAPersonIsAsBefore also covers an API that knows no agents, or none
// that sign themselves in.
func TestStatusOfAPersonIsAsBefore(t *testing.T) {
	for name, change := range map[string]func(*authtest.AgentPlatform){
		"a person": func(fake *authtest.AgentPlatform) {
			fake.Answers[authtest.AgentsPath] = authtest.PageOf(authtest.SomeoneElse)
		},
		"an old API":          func(fake *authtest.AgentPlatform) { fake.Answers[authtest.AgentsPath] = authtest.PageOf(oldAgent) },
		"agents switched off": func(fake *authtest.AgentPlatform) { delete(fake.Answers, authtest.AgentsPath) },
	} {
		t.Run(name, func(t *testing.T) {
			fake := authtest.NewAgentPlatform(t)
			fake.SignIn(t)
			change(fake)

			stdout, stderr, err := run(t, fake, "auth", "status")
			if err != nil || stdout != "Checking credentials... done\n\nOrganizations:\n  Acme (acme)\n" || strings.Contains(stderr, "agent") {
				t.Errorf("stdout = %q, stderr = %q, %v", stdout, stderr, err)
			}

			stdout, _, err = run(t, fake, "--json", "auth", "status")
			if err != nil || strings.Contains(stdout, `"agent"`) || strings.Contains(stdout, `"warning"`) {
				t.Errorf("stdout = %s, %v", stdout, err)
			}
		})
	}
}

func TestStatusSaysWhenItCannotTell(t *testing.T) {
	fake := authtest.NewAgentPlatform(t)
	fake.SignIn(t)
	fake.Statuses[authtest.AgentsPath] = forbidden

	stdout, stderr, err := run(t, fake, "auth", "status")
	if err != nil || !strings.Contains(stderr, "Could not check whether this credential acts as an agent") || !strings.Contains(stdout, "Acme") {
		t.Errorf("stdout = %q, stderr = %q, %v", stdout, stderr, err)
	}

	// A narrow key often cannot read agents, and that says nothing about it.
	t.Setenv("MUSHER_API_KEY", wellFormedKey)

	if _, stderr, err = run(t, fake, "auth", "status"); err != nil || strings.Contains(stderr, "Could not check") {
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
