package project

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/platform"
	"github.com/musher-dev/musher-cli/internal/testutil"
	"github.com/musher-dev/musher-cli/internal/testutil/projecttest"
)

const (
	agentConfig = "specVersion: v2\nkind: PROJECT\nmetadata: {slug: scout}\nspec: {}\n"
	scoutSpec   = "# mine\nspecVersion: v2\nkind: AGENT\nmetadata: {slug: scout}\n" +
		"spec:\n  profile: {displayName: Scout, title: Plans releases}\n"
)

// inAgent makes the folder of an agent the working directory.
func inAgent(t *testing.T, changes map[string]string) {
	t.Helper()

	files := map[string]string{".git/HEAD": "ref", ".musher/config.yaml": agentConfig, ".musher/agent.yaml": scoutSpec}
	for name, text := range changes {
		files[name] = text
	}

	root := t.TempDir()
	testutil.WriteTree(t, root, files)
	t.Chdir(root)
}

// fakeScout is a Musher that has an agent, or none.
type fakeScout struct {
	clitest.Acme

	agents []client.Agent
	sent   client.AgentSpecSent
	setup  client.AgentSetup
	text   string
}

func (f *fakeScout) ListAgents(context.Context, string, int, string) (*client.Page[client.Agent], error) {
	return &client.Page[client.Agent]{Data: f.agents}, nil
}

func (*fakeScout) AddAgent(_ context.Context, _ string, input client.AddAgentInput) (*client.Agent, error) {
	return &client.Agent{ID: "new", DisplayName: input.DisplayName}, nil
}

func (f *fakeScout) ImportAgentSpec(_ context.Context, _, _, text string) (*client.AgentSpecSent, error) {
	f.text = text

	return &f.sent, nil
}

func (f *fakeScout) GetAgentSetup(context.Context, string, string) (*client.AgentSetup, error) {
	return &f.setup, nil
}

func (*fakeScout) GetOrganizationFeatures(context.Context, string) (*client.OrganizationFeatures, error) {
	return &client.OrganizationFeatures{LineupOfferingIDs: []string{client.OfferingAgentSpecs}}, nil
}

func deployScoutHere(t *testing.T, api *fakeScout, asJSON bool) (stdout, stderr string) {
	t.Helper()

	out, stdoutBuf, stderrBuf := clitest.Writer(false, asJSON)

	agent, file, err := openAgent(out, agentProject())
	if err != nil {
		t.Fatal(err)
	}

	if err := deployAgent(t.Context(), out, platform.New(api, platform.Scope{}), agent, file, false); err != nil {
		t.Fatal(err)
	}

	return stdoutBuf.String(), stderrBuf.String()
}

func TestDeployAgentSaysWhatIsLeft(t *testing.T) {
	inAgent(t, nil)

	purpose := "opens pull requests"
	api := &fakeScout{
		sent: client.AgentSpecSent{Revision: 1, IsNew: true},
		setup: client.AgentSetup{RequiredCount: 3, RequiredDoneCount: 1, Steps: []client.AgentSetupStep{
			{Kind: client.SetupActsAsRequest, Subject: "SPONSOR", IsRequired: true, Status: client.SetupToDo},
			{Kind: client.SetupCredential, Subject: "GH_TOKEN", Purpose: &purpose, IsRequired: true, Status: client.SetupNotWorking},
			{Kind: client.SetupCredential, Subject: "DONE_TOKEN", IsRequired: true, Status: "DONE"},
			{Kind: client.SetupCredential, Subject: "SPARE_TOKEN", Status: client.SetupToDo},
		}},
	}

	stdout, stderr := deployScoutHere(t, api, false)

	if stdout != "" || api.text != scoutSpec {
		t.Errorf("stdout = %q, and sent %q", stdout, api.text)
	}

	clitest.WantAll(t, stderr, "Keep secrets out of it", "Added Scout, with revision 1", "Musher does not run Scout",
		"1 of 3 required steps are done", "Approve or refuse its request", "Give it GH_TOKEN: opens pull requests (the one it has does not work)")
	clitest.WantNone(t, stderr, "DONE_TOKEN", "SPARE_TOKEN")
}

func TestDeployAgentAgain(t *testing.T) {
	inAgent(t, nil)

	hosted := []client.Agent{{ID: "a", Slug: "scout", DisplayName: "Scout", RunsOnHostedAgentID: "h"}}

	_, stderr := deployScoutHere(t, &fakeScout{agents: hosted, sent: client.AgentSpecSent{Revision: 4, IsNew: true}}, false)
	clitest.WantAll(t, stderr, "Revision 4 of Scout's spec is in force", "goes on with the revision it runs")

	_, stderr = deployScoutHere(t, &fakeScout{agents: hosted, sent: client.AgentSpecSent{Revision: 4}}, false)
	clitest.WantAll(t, stderr, "Nothing changed: revision 4")
	clitest.WantNone(t, stderr, "required steps", "goes on with")
}

func TestDeployAgentAsJSON(t *testing.T) {
	inAgent(t, nil)

	stdout, stderr := deployScoutHere(t, &fakeScout{sent: client.AgentSpecSent{Revision: 2, IsNew: true}}, true)

	var answer map[string]any
	if err := json.Unmarshal([]byte(stdout), &answer); err != nil || stderr != "" || strings.Count(stdout, "\n") != 1 {
		t.Fatalf("got %q, %q, %v", stdout, stderr, err)
	}

	if answer["isNewAgent"] != true || answer["revision"] != 2.0 || answer["setup"] == nil {
		t.Errorf("answer = %v", answer)
	}
}

func TestDeployRefusesWhatIsNoAgents(t *testing.T) {
	inAgent(t, nil)

	for _, args := range [][]string{{"scout"}, {"--size", "small"}, {"--yes", "--no-build"}} {
		_, _, err := clitest.Execute(t, NewDeploy(), false, args...)
		clitest.WantExit(t, err, clierrors.ExitUsage, "")
	}
}

func TestAnAgentBesideAnAppIsNotWhatIsDeployed(t *testing.T) {
	projecttest.InShop(t, map[string]string{".musher/agent.yaml": scoutSpec})

	if directory := agentProject(); directory != "" {
		t.Errorf("deploys the agent in %s, not the app", directory)
	}
}

func TestDeployAgentRefusesASpecThatIsNotValid(t *testing.T) {
	inAgent(t, map[string]string{".musher/agent.yaml": scoutSpec + "extra: 1\n"})

	out, _, stderr := clitest.Writer(false, false)

	_, _, err := openAgent(out, agentProject())
	clitest.WantExit(t, err, clierrors.ExitInvalidSpec, "")
	clitest.WantAll(t, stderr.String(), "agent.yaml")
}
