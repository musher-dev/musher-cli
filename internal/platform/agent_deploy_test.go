package platform_test

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/platform"
)

// fakeRoster has agents, and keeps the specs that a person puts in force, or refuses them.
type fakeRoster struct {
	platform.API

	agents                     []client.Agent
	unlisted, unadded, refused error
	unread                     error
	// offered is what is turned on, or nil where that is not said.
	offered []string

	calls []string
}

func (*fakeRoster) ListOrganizations(context.Context) ([]client.Organization, error) {
	return acme(), nil
}

func (f *fakeRoster) ListAgents(context.Context, string, int, string) (*client.Page[client.Agent], error) {
	return &client.Page[client.Agent]{Data: f.agents}, f.unlisted
}

func (f *fakeRoster) AddAgent(_ context.Context, _ string, input client.AddAgentInput) (*client.Agent, error) {
	f.calls = append(f.calls, "add "+input.DisplayName+", "+input.Title)

	return &client.Agent{ID: "new", DisplayName: input.DisplayName}, f.unadded
}

func (f *fakeRoster) ImportAgentSpec(_ context.Context, _, agentID, text string) (*client.AgentSpecSent, error) {
	f.calls = append(f.calls, "import "+agentID+" "+text)

	return &client.AgentSpecSent{Revision: 4, IsNew: true}, f.refused
}

func (f *fakeRoster) GetAgentSetup(context.Context, string, string) (*client.AgentSetup, error) {
	return &client.AgentSetup{RequiredCount: 2, RequiredDoneCount: 1}, f.unread
}

func (f *fakeRoster) GetOrganizationFeatures(context.Context, string) (*client.OrganizationFeatures, error) {
	if f.offered == nil {
		return nil, &client.HTTPStatusError{Status: http.StatusForbidden}
	}

	return &client.OrganizationFeatures{LineupOfferingIDs: f.offered}, nil
}

func deployScout(t *testing.T, api *fakeRoster) (*platform.AgentDeployed, error) {
	t.Helper()

	service := platform.New(api, platform.Scope{})

	target, err := service.AgentToDeploy(t.Context(), "scout", "Scout")
	if err != nil {
		return nil, err //nolint:wrapcheck // the test reads it
	}

	return service.DeployAgent(t.Context(), target, &platform.AgentSpec{Text: "the spec"}, //nolint:wrapcheck // the test reads it
		client.AddAgentInput{DisplayName: "Scout", Title: "Plans releases"})
}

func TestDeployAgentFindsTheAgentOrAddsIt(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		agents []client.Agent
		calls  []string
	}{
		"by its slug, whatever it is called now": {
			agents: []client.Agent{{ID: "a", DisplayName: "scout"}, {ID: "b", Slug: "scout", DisplayName: "Ranger"}},
			calls:  []string{"import b the spec"},
		},
		"by its name while it has no slug": {
			agents: []client.Agent{{ID: "a", DisplayName: "scout"}},
			calls:  []string{"import a the spec"},
		},
		"never by the name of one that has another slug": {
			agents: []client.Agent{{ID: "a", Slug: "other", DisplayName: "Scout"}},
			calls:  []string{"add Scout, Plans releases", "import new the spec"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			api := &fakeRoster{agents: test.agents}

			deployed, err := deployScout(t, api)
			if err != nil || !slices.Equal(api.calls, test.calls) {
				t.Fatalf("calls = %q, %v, want %q", api.calls, err, test.calls)
			}

			if deployed.IsNewAgent != (len(test.calls) == 2) || deployed.Sent.Revision != 4 || deployed.Setup.RequiredCount != 2 {
				t.Errorf("deployed = %+v", deployed)
			}
		})
	}
}

func TestDeployAgentSaysWhyItWasRefused(t *testing.T) {
	t.Parallel()

	refusal := func(status int, slug string) error {
		return &client.HTTPStatusError{
			Status: status, Detail: canary, Problem: &client.Problem{Type: "https://api.musher.dev/errors/" + slug, Detail: canary},
		}
	}
	here := []client.Agent{{ID: "a", Slug: "scout", DisplayName: "Scout"}}

	for name, test := range map[string]struct {
		api  fakeRoster
		code int
		says string
	}{
		"agents are off": {
			fakeRoster{unlisted: refusal(http.StatusNotFound, "not-found")}, clierrors.ExitNotFound, "Agents are not turned on",
		},
		"may not add one": {
			fakeRoster{unadded: refusal(http.StatusForbidden, "forbidden")}, clierrors.ExitPermission, "may not add one",
		},
		"files are off": {
			fakeRoster{agents: here, refused: refusal(http.StatusNotFound, "not-found")}, clierrors.ExitNotFound, "takes no agent's spec",
		},
		"files are off, once the agent was added": {
			fakeRoster{offered: []string{client.OfferingAgentSpecs}, refused: refusal(http.StatusNotFound, "not-found")},
			clierrors.ExitNotFound, "The agent was added, and has no spec yet",
		},
		"may not change it": {
			fakeRoster{agents: here, refused: refusal(http.StatusForbidden, "forbidden")}, clierrors.ExitPermission, "may not deploy the agent",
		},
		"its home is Musher": {
			fakeRoster{agents: here, refused: refusal(http.StatusConflict, client.SlugManagementLocked)}, clierrors.ExitConflict, "kept in Musher",
		},
		"its name is another's": {
			fakeRoster{agents: here, refused: refusal(http.StatusConflict, client.SlugAgentNameTaken)}, clierrors.ExitConflict, "displayName",
		},
		"it is not valid there": {
			fakeRoster{agents: here, refused: refusal(http.StatusUnprocessableEntity, client.SlugSpecDocumentInvalid)},
			clierrors.ExitInvalidSpec, "did not take the spec",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := deployScout(t, &test.api)

			var said *clierrors.CLIError
			if !clierrors.As(err, &said) || said.Code != test.code || !strings.Contains(said.Message, test.says) {
				t.Fatalf("error = %#v, want exit %d saying %q", err, test.code, test.says)
			}

			// What Musher says of a spec may repeat a secret that somebody typed into it.
			if test.api.refused != nil && strings.Contains(said.Error()+said.Hint, canary) {
				t.Errorf("repeats what Musher answered: %v", said)
			}
		})
	}
}

func TestDeployAgentAddsNoneWhereSpecsAreOff(t *testing.T) {
	t.Parallel()

	api := &fakeRoster{offered: []string{"FT-101"}}

	_, err := deployScout(t, api)

	var said *clierrors.CLIError
	if !clierrors.As(err, &said) || said.Code != clierrors.ExitNotFound || len(api.calls) != 0 {
		t.Errorf("error = %v, after %q", err, api.calls)
	}
}

func TestDeployAgentStandsWhereTheSetupIsNotSaid(t *testing.T) {
	t.Parallel()

	for status, isTrouble := range map[int]bool{
		http.StatusNotFound: false, http.StatusForbidden: false, http.StatusBadGateway: true,
	} {
		api := &fakeRoster{
			agents: []client.Agent{{ID: "a", Slug: "scout"}}, unread: &client.HTTPStatusError{Status: status},
		}

		deployed, err := deployScout(t, api)
		if err != nil || deployed.Setup != nil || (deployed.SetupTrouble != nil) != isTrouble {
			t.Errorf("%d: deployed = %+v, %v", status, deployed, err)
		}
	}
}
