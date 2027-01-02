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
)

// fakeKeys is fakeHosting in which Musher runs Atlas, which holds one key that does not work.
// A key that it is given is done when its setup is read again.
type fakeKeys struct {
	*fakeHosting

	// refuseAt is the name of a key that Musher refuses, with Refuse.
	refuseAt string
	values   map[string]string
}

func someKeys() *fakeKeys {
	f := &fakeKeys{fakeHosting: someHosting(), values: map[string]string{}}
	for index := range f.setup.Steps {
		step := &f.setup.Steps[index]
		step.Status = client.SetupToDo

		if step.IsRequired {
			f.setup.RequiredCount++
		}
	}

	f.setup.Steps[2].Status = client.SetupNotWorking

	return f
}

func (f *fakeKeys) ListAgentKeys(context.Context, string, string) ([]client.AgentKey, error) {
	if f.refuseAt == "" && f.Refuse != nil {
		return nil, f.Refuse
	}

	return []client.AgentKey{{ID: "key-1", EnvironmentVariable: "GH_TOKEN"}}, nil
}

func (f *fakeKeys) AddAgentKey(_ context.Context, _, id string, key client.StartingKey) (*client.AgentKey, error) {
	f.Record("add %s %s %s", id, key.EnvironmentVariable, key.Service)

	return f.keep(key.EnvironmentVariable, key.Value)
}

func (f *fakeKeys) ReplaceAgentKey(_ context.Context, _, id, keyID, value string) (*client.AgentKey, error) {
	f.Record("replace %s %s", id, keyID)

	return f.keep("GH_TOKEN", value)
}

func (f *fakeKeys) keep(name, value string) (*client.AgentKey, error) {
	if name == f.refuseAt {
		return nil, f.Refuse
	}

	f.values[name] = value

	for index := range f.setup.Steps {
		if step := &f.setup.Steps[index]; step.Subject == name {
			step.Status = client.SetupDone
			if step.IsRequired {
				f.setup.RequiredDoneCount++
			}
		}
	}

	return &client.AgentKey{}, nil
}

func TestSetupSaysWhatIsLeft(t *testing.T) {
	stdout, stderr, err := run(t, someKeys(), "setup", "atlas")
	if err != nil {
		t.Fatal(err)
	}

	clitest.WantAll(t, stdout, "Give it GH_TOKEN: Opens pull requests", "the one it has does not work", "Give it SLACK_TOKEN",
		"to do", "Approve or refuse its request to act for its sponsor", "SPARE")
	clitest.WantAll(t, stderr, "0 of 3 required steps are done", "--key", "Answer its request on its page in the Console")
}

func TestSetupGivesKeys(t *testing.T) {
	t.Setenv("SLACK_TOKEN", "from-the-environment")

	file := filepath.Join(t.TempDir(), "github")
	if err := os.WriteFile(file, []byte("from-a-file\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	api := someKeys()

	stdout, stderr, err := run(t, api, "setup", "Atlas", "--yes", "--key", "SLACK_TOKEN", "--key-file", "GH_TOKEN="+file)
	if err != nil {
		t.Fatal(err)
	}

	if got := strings.Join(api.Recorded(), "\n"); got != "add agent-1 SLACK_TOKEN slack\nreplace agent-1 key-1" {
		t.Errorf("did %q", got)
	}

	if api.values["SLACK_TOKEN"] != "from-the-environment" || api.values["GH_TOKEN"] != "from-a-file" {
		t.Error("gave other values than it was given")
	}

	clitest.WantAll(t, stdout+stderr, "Atlas has SLACK_TOKEN, GH_TOKEN now", "2 of 3 required steps are done")
	clitest.WantNone(t, stdout+stderr, "from-the-environment", "from-a-file", "Run this again")
}

func TestSetupAsksBeforeTheAgentRestarts(t *testing.T) {
	t.Setenv("GH_TOKEN", "a-secret")
	t.Setenv("SLACK_TOKEN", "a-secret")

	api := someKeys()

	_, _, err := run(t, api, "setup", "atlas", "--key", "GH_TOKEN", "--key", "SLACK_TOKEN")
	failed := clitest.ExitError(t, err, clierrors.ExitConfirmation)
	clitest.WantAll(t, failed.Message+failed.Hint, "Give Atlas GH_TOKEN, SLACK_TOKEN?", "restarts 2 times", "--yes")
	clitest.WantNone(t, failed.Message+failed.Hint, "a-secret")

	if len(api.Recorded()) > 0 {
		t.Errorf("did %q before anybody agreed", api.Recorded())
	}
}

func TestSetupOfASelfHostedAgent(t *testing.T) {
	t.Setenv("GH_TOKEN", "a-secret")

	api := someKeys()
	api.setup.Steps[3].Status = client.SetupNotKnown

	stdout, stderr, err := run(t, api, "setup", "ada")
	if err != nil {
		t.Fatal(err)
	}

	clitest.WantAll(t, stdout, "Musher can't tell whether it has it")
	clitest.WantAll(t, stderr, "Give it the keys where it runs", "musher agent access-report update")

	_, _, err = run(t, api, "setup", "ada", "--key", "GH_TOKEN", "--yes")
	clitest.WantCLIError(t, err, clierrors.ExitUsage, "Ada is self-hosted", "where it runs")
}

func TestSetupOnceNothingIsLeft(t *testing.T) {
	revision := 1

	for want, setup := range map[string]*client.AgentSetup{
		"has no spec":            {},
		"needs nothing from you": {Revision: &revision},
		"Nothing that Ada needs is left": {Revision: &revision, RequiredCount: 1, RequiredDoneCount: 1, Steps: []client.AgentSetupStep{
			{Kind: client.SetupCredential, Subject: "GH_TOKEN", IsRequired: true, Status: client.SetupDone},
		}},
	} {
		api := someKeys()
		api.setup = setup

		stdout, stderr, err := run(t, api, "setup", "ada")
		if err != nil {
			t.Fatal(err)
		}

		clitest.WantAll(t, stdout+stderr, want)
		clitest.WantNone(t, stdout+stderr, "Run this again", "where it runs")
	}
}

func TestSetupRefused(t *testing.T) {
	t.Setenv("GH_TOKEN", "a-secret")
	t.Setenv("GH_TOKN", "a-secret")
	t.Setenv("SLACK_TOKEN", "a-secret")

	_, _, err := run(t, someKeys(), "setup", "atlas", "--yes", "--key", "GH_TOKN")
	clitest.WantCLIError(t, err, clierrors.ExitUsage, "no key named GH_TOKN", "GH_TOKEN, SLACK_TOKEN, SPARE")

	_, _, err = run(t, someKeys(), "setup", "balto")
	clitest.WantCLIError(t, err, clierrors.ExitNotFound, "Balto has no spec", "Access tab")

	api := someKeys()
	api.setup, api.setupErr = nil, &client.HTTPStatusError{Status: 404}
	_, _, err = run(t, api, "setup", "atlas")
	clitest.WantCLIError(t, err, clierrors.ExitNotFound, "doesn't say what an agent of this organization needs", "turned on")

	api = someKeys()
	api.Refuse = &client.HTTPStatusError{Status: 404}
	_, _, err = run(t, api, "setup", "atlas", "--yes", "--key", "GH_TOKEN")
	clitest.WantCLIError(t, err, clierrors.ExitNotFound, "can't give an agent of this organization keys yet", "turned on")

	// The first is given and stays, so the error says so.
	api = someKeys()
	api.Refuse, api.refuseAt = &client.HTTPStatusError{Status: 403}, "SLACK_TOKEN"
	_, _, err = run(t, api, "setup", "atlas", "--yes", "--key", "GH_TOKEN", "--key", "SLACK_TOKEN")
	clitest.WantCLIError(t, err, clierrors.ExitPermission, "Could not give Atlas SLACK_TOKEN", "Atlas has GH_TOKEN now")
}
