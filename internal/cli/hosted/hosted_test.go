package hosted

import (
	"context"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/platform"
)

var run = clitest.Against(func(service clitest.Service) []*cobra.Command {
	factory := kit.Factory{Service: service}

	return append(Commands(factory), NewSetupCmd(factory))
})

// fakeAgents is an organization with two agents that Musher runs, and a self-hosted one.
type fakeAgents struct {
	clitest.Acme
	clitest.Recorder

	listErr, templatesErr error
	// starts are the states an agent goes through, one for each time it is read.
	starts []client.HostedAgent
	rate   string
	whole  bool
}

func anAgent(id, name, phase string) client.HostedAgent {
	return client.HostedAgent{
		ID: id, DisplayName: name, Phase: phase, SpendCapMicros: 20 * kit.Micros,
		Template: client.HostedAgentTemplateRef{Slug: "openclaw"},
		Harness:  client.HostedAgentHarness{Name: "OpenClaw", Version: "1.2"},
		Model:    client.HostedAgentModelRef{Name: "anthropic/small", DisplayName: "Small"},
	}
}

func someAgents() *fakeAgents { return &fakeAgents{rate: "0.0720", whole: true} }

func (f *fakeAgents) ListAgents(context.Context, string, int, string) (*client.Page[client.Agent], error) {
	return &client.Page[client.Agent]{Data: []client.Agent{
		{ID: "roster-1", Slug: "atlas-support", DisplayName: "Atlas", RunsOnHostedAgentID: "agent-1"},
		{ID: "roster-2", Slug: "ada", DisplayName: "Ada"},
	}}, nil
}

func (f *fakeAgents) ListHostedAgents(context.Context, string, int, string) (*client.Page[client.HostedAgent], error) {
	if f.listErr != nil {
		return nil, f.listErr
	}

	balto := anAgent("agent-2", "Balto", client.HostedStopped)
	balto.StopReason = "SPEND_CAP"

	return &client.Page[client.HostedAgent]{Data: []client.HostedAgent{anAgent("agent-1", "Atlas", client.HostedRunning), balto}}, nil
}

func (f *fakeAgents) GetHostedAgent(context.Context, string, string) (*client.HostedAgent, error) {
	if len(f.starts) == 0 {
		return nil, &client.HTTPStatusError{Status: 404}
	}

	now := f.starts[0]
	if len(f.starts) > 1 {
		f.starts = f.starts[1:]
	}

	return &now, nil
}

func (f *fakeAgents) ListHostedAgentTemplates(context.Context, string) ([]client.HostedAgentTemplate, error) {
	if f.templatesErr != nil {
		return nil, f.templatesErr
	}

	return []client.HostedAgentTemplate{
		{ID: "tpl-1", Slug: "openclaw", Name: "OpenClaw", Harness: client.HostedAgentHarness{Name: "OpenClaw", Version: "1.2"}},
		{ID: "tpl-2", Slug: "hermes", Name: "Hermes", Harness: client.HostedAgentHarness{Name: "Hermes", Version: "3"}},
	}, nil
}

func (f *fakeAgents) ListHostedAgentPrices(context.Context) ([]client.HostedAgentPrice, error) {
	price := client.HostedAgentPrice{Slug: "openclaw"}
	price.CostEstimate = &struct {
		HourlyRate string `json:"hourlyRate"`
		Currency   string `json:"currency"`
		Complete   bool   `json:"complete"`
	}{f.rate, "usd", f.whole}

	return []client.HostedAgentPrice{{Slug: "hermes"}, price}, nil
}

func (f *fakeAgents) ListHostedAgentModels(context.Context, string) ([]client.HostedAgentModel, error) {
	return []client.HostedAgentModel{
		{Name: "anthropic/large", DisplayName: "Large"},
		{Name: "anthropic/small", DisplayName: "Small", Default: true},
	}, nil
}

// changed is the agent after a change, or how the change is refused.
func (f *fakeAgents) changed(id, phase string) (*client.HostedAgent, error) {
	agent := anAgent(id, "Atlas", phase)

	return &agent, f.Refuse
}

func (f *fakeAgents) CreateHostedAgent(_ context.Context, _ string, in client.CreateHostedAgentInput) (*client.HostedAgent, error) {
	f.Record("create %s %s %s %d", in.Name, in.TemplateID, in.Model, in.SpendCapMicros)

	return f.changed("agent-3", "STARTING")
}

func (f *fakeAgents) UpdateHostedAgent(_ context.Context, _, id string, in client.UpdateHostedAgentInput) (*client.HostedAgent, error) {
	f.Record("update %s %q %q %d", id, in.Name, in.Model, in.SpendCapMicros)

	return f.changed(id, client.HostedRunning)
}

func (f *fakeAgents) ActOnHostedAgent(_ context.Context, _, id, action string) (*client.HostedAgent, error) {
	f.Record("%s %s", action, id)

	if action == client.HostedAgentStop {
		return f.changed(id, client.HostedStopped)
	}

	return f.changed(id, "STARTING")
}

func (f *fakeAgents) DeleteHostedAgent(_ context.Context, _, id string) (*client.HostedAgent, error) {
	f.Record("delete %s", id)

	return f.changed(id, client.HostedRetired)
}

func TestChanges(t *testing.T) {
	clitest.WantChanges(t, run, someAgents, map[string]string{
		"create Nova --template openclaw --spend-cap 20 --yes --no-wait":                 "create Nova tpl-1 anthropic/small 20000000",
		"create Nova --template Hermes --model Large --spend-cap $12.50 --yes --no-wait": "create Nova tpl-2 anthropic/large 12500000",
		"update Atlas --spend-cap 50":                                                    `update agent-1 "" "" 50000000`,
		"update Atlas --model Large":                                                     `update agent-1 "" "anthropic/large" 0`,
		"update Atlas --name Nova":                                                       `update agent-1 "Nova" "" 0`,
		"stop Atlas --yes":                                                               "stop agent-1",
		"resume Balto --no-wait":                                                         "resume agent-2",
		"restart atlas":                                                                  "restart agent-1",
		"restart atlas-support":                                                          "restart agent-1",
		"stop agent-2 --yes":                                                             "stop agent-2",
		"delete Atlas --yes":                                                             "delete agent-1",
	})
}

// TestNothingIsChangedUnasked holds what costs money or ends something to a yes, and every
// mistake to the time before the first change.
func TestNothingIsChangedUnasked(t *testing.T) {
	clitest.WantRefusals(t, run, someAgents, map[string]int{
		"create Nova --template openclaw --spend-cap 20":                 clierrors.ExitConfirmation,
		"create Nova --template openclaw --yes":                          clierrors.ExitUsage,
		"create Nova --spend-cap 20 --yes":                               clierrors.ExitUsage,
		"create Nova --template nope --spend-cap 20 --yes":               clierrors.ExitUsage,
		"create Nova --template openclaw --model x --spend-cap 20 --yes": clierrors.ExitUsage,
		"create Nova --template openclaw --spend-cap 0.5 --yes":          clierrors.ExitUsage,
		"create Nova --template openclaw --spend-cap 1001 --yes":         clierrors.ExitUsage,
		"create Nova --template openclaw --spend-cap NaN --yes":          clierrors.ExitUsage,
		"create Nova --template openclaw --spend-cap lots --yes":         clierrors.ExitUsage,
		"update Atlas":                        clierrors.ExitUsage,
		"update Atlas --name x --spend-cap 5": clierrors.ExitUsage,
		"update Atlas --model nope":           clierrors.ExitUsage,
		"stop Atlas":                          clierrors.ExitConfirmation,
		"delete Atlas":                        clierrors.ExitConfirmation,
		"delete nope --yes":                   clierrors.ExitNotFound,
		"restart nope":                        clierrors.ExitNotFound,
		"stop Ada --yes":                      clierrors.ExitUsage,
		"delete ada --yes":                    clierrors.ExitUsage,
	})
}

// TestASelfHostedOne is told apart from an agent that is not there.
func TestASelfHostedOne(t *testing.T) {
	_, _, err := run(t, someAgents(), "restart", "ada")
	clitest.WantCLIError(t, err, clierrors.ExitUsage, "Ada is self-hosted", "where the agent runs")
}

// TestOneThatMayNotBeSeen is one whose agent the caller sees, and not what runs it.
func TestOneThatMayNotBeSeen(t *testing.T) {
	api := someAgents()
	api.listErr = &client.HTTPStatusError{Status: 403}

	_, _, err := run(t, api, "restart", "Atlas")
	clitest.WantCLIError(t, err, clierrors.ExitPermission, "may not see what runs Atlas", "admin")
}

// TestSwitchedOff holds a 404 on the templates to what it means. It is no missing agent.
func TestSwitchedOff(t *testing.T) {
	api := someAgents()
	api.templatesErr = &client.HTTPStatusError{Status: 404}

	_, _, err := run(t, api, "create", "Nova", "--template", "openclaw", "--spend-cap", "20", "--yes")
	clitest.WantCLIError(t, err, clierrors.ExitNotFound, "Musher runs no agents", "--org")
}

func TestMissingChoicesAreListed(t *testing.T) {
	_, _, err := run(t, someAgents(), "create", "Nova", "--spend-cap", "20", "--yes")
	clitest.WantCLIError(t, err, clierrors.ExitUsage, "--template", "openclaw, hermes")

	_, _, err = run(t, someAgents(), "update", "Atlas", "--model", "nope")
	clitest.WantCLIError(t, err, clierrors.ExitUsage, "nope", "anthropic/large, anthropic/small")
}

func TestPlanSaysWhatItCosts(t *testing.T) {
	for name, test := range map[string]struct {
		api  *fakeAgents
		want string
		none string
	}{
		"a price":           {someAgents(), "about $0.072 an hour", "are billed beside that"},
		"a whole price":     {&fakeAgents{rate: "1.000", whole: true}, "about $1.00 an hour", ""},
		"a part of a price": {&fakeAgents{rate: "0.0720"}, "Its compute and storage are billed beside that", "an hour"},
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := run(t, test.api, "create", "Nova", "--template", "openclaw", "--spend-cap", "20")

			failed := clitest.ExitError(t, err, clierrors.ExitConfirmation)
			said := failed.Message + failed.Hint
			clitest.WantAll(t, said, "Nova", "Acme", "OpenClaw 1.2", "Small", "$20.00 a month", test.want)

			if test.none != "" {
				clitest.WantNone(t, said, test.none)
			}
		})
	}
}

func TestCreateWaitsUntilItCanAnswer(t *testing.T) {
	starting := anAgent("agent-3", "Nova", "STARTING")
	starting.Progress = &client.HostedAgentStep{Message: "It waits for a machine."}
	deaf := anAgent("agent-3", "Nova", client.HostedRunning)
	deaf.Readiness = &client.HostedAgentNote{Status: client.HostedNotReady, Message: "Its gateway does not answer."}

	create := []string{"create", "Nova", "--template", "openclaw", "--spend-cap", "20", "--yes", "--timeout", "1ms"}

	for name, test := range map[string]struct {
		reads client.HostedAgent
		code  int
		want  []string
	}{
		"still starting": {starting, clierrors.ExitTimeout, []string{"It waits for a machine.", "goes on without"}},
		"cannot answer":  {deaf, clierrors.ExitTimeout, []string{"Its gateway does not answer.", "goes on without"}},
		"failed": {
			anAgent("agent-3", "Nova", client.HostedFailed), clierrors.ExitGeneral,
			[]string{"did not start", "agent get agent-3"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			api := someAgents()
			api.starts = []client.HostedAgent{test.reads}

			_, stderr, err := run(t, api, create...)
			clitest.WantCLIError(t, err, test.code, test.want...)
			clitest.WantAll(t, stderr, "Starting Atlas", platform.HostedAgentNote(&test.reads))
		})
	}

	api := someAgents()
	api.starts = []client.HostedAgent{anAgent("agent-3", "Nova", client.HostedRunning)}

	stdout, stderr, err := run(t, api, create...)
	if err != nil {
		t.Fatal(err)
	}

	clitest.WantAll(t, stdout+stderr, "Created Nova. It is up", "agent get agent-3")
}

func TestRefusedChange(t *testing.T) {
	for status, code := range map[int]int{402: clierrors.ExitGeneral, 403: clierrors.ExitPermission, 409: clierrors.ExitConflict} {
		api := someAgents()
		api.Refuse = &client.HTTPStatusError{Status: status, Detail: "The organization has no balance."}

		for _, line := range []string{
			"create Nova --template openclaw --spend-cap 20 --yes", "resume Balto", "stop Atlas --yes", "update Atlas --name x", "delete Atlas --yes",
		} {
			_, _, err := run(t, api, strings.Fields(line)...)

			failed := clitest.ExitError(t, err, code)
			if failed.Cause == nil || !strings.Contains(failed.Cause.Error(), "no balance") {
				t.Errorf("musher hosted-agent %s: %q because of %v, want why", line, failed.Message, failed.Cause)
			}
		}
	}
}
