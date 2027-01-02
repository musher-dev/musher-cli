package hosted

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/platform"
)

// fakeHosting is fakeAgents whose Ada, a self-hosted agent, may be run by Musher.
type fakeHosting struct {
	*fakeAgents

	allowed  []string
	setup    *client.AgentSetup
	setupErr error
	sent     *client.RunAgentOnMusherInput
}

func someHosting() *fakeHosting {
	revision := 4

	return &fakeHosting{
		fakeAgents: someAgents(),
		allowed:    []string{client.AgentRunOnMusher},
		setup: &client.AgentSetup{Revision: &revision, Steps: []client.AgentSetupStep{
			{Kind: client.SetupCredential, Subject: "SPARE"},
			{Kind: client.SetupActsAsRequest, Subject: "SPONSOR", IsRequired: true},
			{Kind: client.SetupCredential, Subject: "GH_TOKEN", System: new("github"), Purpose: new("Opens pull requests"), IsRequired: true},
			{Kind: client.SetupCredential, Subject: "SLACK_TOKEN", System: new("slack"), IsRequired: true},
		}},
	}
}

func (f *fakeHosting) ListHostedAgentTemplates(ctx context.Context, orgID string) ([]client.HostedAgentTemplate, error) {
	templates, err := f.fakeAgents.ListHostedAgentTemplates(ctx, orgID)
	if len(templates) > 0 {
		templates[0].TakesSpec, templates[0].TakesServiceTokens = true, true
	}

	return templates, err
}

func (f *fakeHosting) GetAgentActions(_ context.Context, _, id string) (*client.AgentActions, error) {
	if id != "roster-2" {
		return nil, &client.HTTPStatusError{Status: 404}
	}

	return &client.AgentActions{AllowedActions: f.allowed}, nil
}

func (f *fakeHosting) GetAgentSetup(context.Context, string, string) (*client.AgentSetup, error) {
	return f.setup, f.setupErr
}

func (f *fakeHosting) RunAgentOnMusher(
	_ context.Context, _, id string, input *client.RunAgentOnMusherInput,
) (*client.HostedAgent, error) {
	f.Record("host %s %s %s %d", id, input.TemplateID, input.Model, input.SpendCapMicros)
	f.sent = input

	return f.changed("agent-9", "STARTING")
}

const hostAda = "host Ada --template openclaw --spend-cap 20 --yes --no-wait"

func TestHostIsTheSameAgent(t *testing.T) {
	t.Setenv("GH_TOKEN", "from-the-environment")

	file := filepath.Join(t.TempDir(), "slack")
	if err := os.WriteFile(file, []byte("from-a-file\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	api := someHosting()

	stdout, stderr, err := run(t, api, append(strings.Fields(hostAda), "--key", "GH_TOKEN", "--key-file", "SLACK_TOKEN="+file)...)
	if err != nil {
		t.Fatal(err)
	}

	clitest.WantAll(t, strings.Join(api.Recorded(), "\n"), "host roster-2 tpl-1 anthropic/small 20000000")

	want := []client.StartingKey{
		{EnvironmentVariable: "GH_TOKEN", Value: "from-the-environment", Service: "github"},
		{EnvironmentVariable: "SLACK_TOKEN", Value: "from-a-file", Service: "slack"},
	}
	if len(api.sent.ServiceTokens) != 2 || api.sent.ServiceTokens[0] != want[0] || api.sent.ServiceTokens[1] != want[1] {
		t.Errorf("sent %d keys, or not the two that were given", len(api.sent.ServiceTokens))
	}

	clitest.WantAll(t, stdout+stderr, "Stop the copy you run yourself")
	clitest.WantNone(t, stdout+stderr, "from-the-environment", "from-a-file", "It needs")
}

func TestHostSaysWhatItWillDo(t *testing.T) {
	t.Setenv("GH_TOKEN", "a-secret")

	_, _, err := run(t, someHosting(), "host", "ada", "--template", "openclaw", "--spend-cap", "20", "--key", "GH_TOKEN")

	failed := clitest.ExitError(t, err, clierrors.ExitConfirmation)
	said := failed.Message + failed.Hint
	clitest.WantAll(t, said, "Ada", "Acme", "OpenClaw 1.2", "Small", "$20.00 a month", "about $0.072 an hour",
		"starts with 1 key: GH_TOKEN", "needs SLACK_TOKEN too")
	clitest.WantNone(t, said, "a-secret", "SPARE", "SPONSOR")
}

func TestHostSaysWhatIsMissing(t *testing.T) {
	api := someHosting()

	stdout, stderr, err := run(t, api, strings.Fields(hostAda)...)
	if err != nil {
		t.Fatal(err)
	}

	if api.sent.ServiceTokens != nil {
		t.Error("sent keys that nobody gave")
	}

	clitest.WantAll(t, stdout+stderr, "It needs GH_TOKEN, SLACK_TOKEN", "musher agent setup agent-9")
}

// TestHostWithoutItsSpec is a harness that starts from no spec, and takes no key.
func TestHostWithoutItsSpec(t *testing.T) {
	t.Setenv("GH_TOKEN", "a-secret")

	api := someHosting()

	_, stderr, err := run(t, api, strings.Fields(strings.Replace(hostAda, "openclaw", "hermes", 1))...)
	if err != nil {
		t.Fatal(err)
	}

	clitest.WantAll(t, stderr, "Hermes can't start from a spec", "without its instructions")

	_, _, err = run(t, api, strings.Fields(strings.Replace(hostAda, "openclaw", "hermes", 1)+" --key GH_TOKEN")...)
	clitest.WantCLIError(t, err, clierrors.ExitUsage, "can't be given keys on Hermes", "--template")
}

func TestHostRefusesBeforeItStarts(t *testing.T) {
	t.Setenv("GH_TOKEN", "a-secret")
	t.Setenv("GH_TOKN", "a-secret")
	t.Setenv("EMPTY", "")

	clitest.WantRefusals(t, run, someHosting, map[string]int{
		strings.Replace(hostAda, " --yes", "", 1):               clierrors.ExitConfirmation,
		strings.Replace(hostAda, "--template openclaw ", "", 1): clierrors.ExitUsage,
		strings.Replace(hostAda, "--spend-cap 20 ", "", 1):      clierrors.ExitUsage,
		strings.Replace(hostAda, "Ada", "nope", 1):              clierrors.ExitNotFound,
		strings.Replace(hostAda, "Ada", "Atlas", 1):             clierrors.ExitConflict,
		hostAda + " --key GH_TOKN":                              clierrors.ExitUsage,
		hostAda + " --key EMPTY":                                clierrors.ExitUsage,
		hostAda + " --key GH_TOKEN=a-secret":                    clierrors.ExitUsage,
		hostAda + " --key GH_TOKEN --key-file GH_TOKEN=x":       clierrors.ExitUsage,
		hostAda + " --key-file GH_TOKEN":                        clierrors.ExitUsage,
		hostAda + " --key-file GH_TOKEN=- --key-file SPARE=-":   clierrors.ExitUsage,
		hostAda + " --key-file GH_TOKEN=/nowhere/at/all":        clierrors.ExitUsage,
	})

	_, _, err := run(t, someHosting(), strings.Fields(hostAda+" --key GH_TOKEN=a-secret")...)
	failed := clitest.ExitError(t, err, clierrors.ExitUsage)
	clitest.WantAll(t, failed.Message+failed.Hint, "shell's history", "--key GH_TOKEN")
	clitest.WantNone(t, failed.Message+failed.Hint, "a-secret")

	_, _, err = run(t, someHosting(), strings.Fields(hostAda+" --key GH_TOKN")...)
	clitest.WantCLIError(t, err, clierrors.ExitUsage, "no key named GH_TOKN", "GH_TOKEN, SLACK_TOKEN, SPARE")
}

func TestHostIsNotForEveryone(t *testing.T) {
	api := someHosting()
	api.allowed = nil

	_, _, err := run(t, api, strings.Fields(hostAda)...)
	clitest.WantCLIError(t, err, clierrors.ExitPermission, "can't have Musher run Ada", "sponsor or an admin")
}

// TestHostWhereMusherDoesNotSayWhatItNeeds takes any key, since there is no list to hold it to.
func TestHostWhereMusherDoesNotSayWhatItNeeds(t *testing.T) {
	t.Setenv("ANY_KEY", "a-secret")

	for _, status := range []int{403, 404} {
		api := someHosting()
		api.setup, api.setupErr = nil, &client.HTTPStatusError{Status: status}

		if _, _, err := run(t, api, strings.Fields(hostAda+" --key ANY_KEY")...); err != nil {
			t.Fatal(err)
		}

		if len(api.sent.ServiceTokens) != 1 || api.sent.ServiceTokens[0].Service != "" {
			t.Errorf("with %d: sent %d keys, want the one that was given", status, len(api.sent.ServiceTokens))
		}
	}

	api := someHosting()
	api.setup, api.setupErr = nil, &client.HTTPStatusError{Status: 500}

	_, _, err := run(t, api, strings.Fields(hostAda)...)
	clitest.ExitError(t, err, clierrors.ExitGeneral)
}

func TestHostRefused(t *testing.T) {
	t.Setenv("GH_TOKEN", "a-secret")

	api := someHosting()
	api.Refuse = &client.HTTPStatusError{Status: 404}

	_, _, err := run(t, api, strings.Fields(hostAda+" --key GH_TOKEN")...)
	clitest.WantCLIError(t, err, clierrors.ExitNotFound, "Ada was not started", "without the keys")

	api.Refuse = &client.HTTPStatusError{Status: 409, Detail: "x", Problem: &client.Problem{Type: "/errors/" + client.SlugHostedAgentNameTaken, Status: 409}}

	_, _, err = run(t, api, strings.Fields(hostAda)...)
	clitest.WantCLIError(t, err, clierrors.ExitConflict, "another agent named Ada", "Rename")
}

// TestKeysAreAskedFor asks for the ones its job needs that were not given, and an empty
// answer leaves one out.
func TestKeysAreAskedFor(t *testing.T) {
	t.Setenv("GH_TOKEN", "a-secret")

	plan := &platform.AgentHostPlan{Asks: []platform.KeyAsk{
		{Name: "GH_TOKEN", IsRequired: true},
		{Name: "SLACK_TOKEN", Purpose: "Answers\x1b[2J people", IsRequired: true},
		{Name: "DATABASE_URL", IsRequired: true},
		{Name: "SPARE"},
	}}
	plan.Template.TakesServiceTokens = true

	var asked []string

	flags := keyFlags{fromEnvironment: []string{"GH_TOKEN"}}
	if err := flags.check(); err != nil {
		t.Fatal(err)
	}

	err := flags.give(plan, neededOf(plan.Asks), func(field *client.DeployField) (string, error) {
		asked = append(asked, field.Name)

		if !field.Sensitive || strings.ContainsRune(field.Description, '\x1b') {
			t.Errorf("%s is shown as it is typed, or its text can draw on the terminal", field.Name)
		}

		return map[string]string{"SLACK_TOKEN": "typed"}[field.Name], nil
	})
	if err != nil {
		t.Fatal(err)
	}

	if got := strings.Join(asked, " "); got != "SLACK_TOKEN DATABASE_URL" {
		t.Errorf("asked for %q", got)
	}

	if got := strings.Join(plan.Given(), " "); got != "GH_TOKEN SLACK_TOKEN" {
		t.Errorf("gives %q", got)
	}

	if got := strings.Join(plan.Missing(), " "); got != "DATABASE_URL" {
		t.Errorf("leaves out %q", got)
	}
}
