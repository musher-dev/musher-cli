package project

import (
	"context"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/cli/source"
	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/platform"
	"github.com/musher-dev/musher-cli/internal/project"
	"github.com/musher-dev/musher-cli/internal/prompt"
	"github.com/musher-dev/musher-cli/internal/wording"
)

// agentProject is the .musher/ directory of the project here when all it has to deploy is an
// agent, or "". A project that runs something deploys that, whatever else it presents.
func agentProject() string {
	found, err := source.FindSource(".")
	if err != nil || found.Project == "" {
		return ""
	}

	contents, err := project.Survey(filepath.Dir(found.Project))
	if err != nil || !contents.Has(project.AgentFile) || contents.Has(project.BlueprintFile) || len(contents.Components()) > 0 {
		return ""
	}

	return found.Project
}

// runDeployAgent puts the spec of the agent here in force.
func runDeployAgent(cmd *cobra.Command, args []string, flags *deployFlags, directory string) error {
	if err := refuseAppFlags(cmd, args); err != nil {
		return err
	}

	ctx := cmd.Context()
	out := output.FromContext(ctx)

	agent, file, err := openAgent(out, directory)
	if err != nil {
		return err
	}

	service, err := kit.SignedIn(ctx)
	if err != nil {
		return err
	}

	return deployAgent(ctx, out, service, agent, file, flags.yes)
}

// deployAgent finds the agent, asks, and puts its spec in force.
func deployAgent(
	ctx context.Context, out *output.Writer, service *platform.Service, agent *project.Agent, file string, yes bool,
) error {
	target, err := service.AgentToDeploy(ctx, agent.Slug, agent.DisplayName)
	if err != nil {
		return err //nolint:wrapcheck // the use case says what failed
	}

	if confirmErr := confirmAgent(out, agent, file, target, yes); confirmErr != nil {
		return confirmErr
	}

	spec := &platform.AgentSpec{
		Text:      agent.Document.Text(),
		Expertise: agent.Expertise != "",
		Place: func(pointer string) string {
			place := agent.Document.Position(pointer)

			return source.Shown(file) + ":" + strconv.Itoa(place.Line) + ":" + strconv.Itoa(place.Column)
		},
	}

	deployed, err := service.DeployAgent(ctx, target, spec, client.AddAgentInput{
		DisplayName: agent.DisplayName, Title: titleFor(agent),
	})
	if err != nil {
		return err //nolint:wrapcheck // the use case says what failed
	}

	return reportAgentDeploy(out, agent, deployed)
}

// refuseAppFlags refuses what says how an app is built, run or watched: an agent's spec says
// all there is to say of it here.
func refuseAppFlags(cmd *cobra.Command, args []string) error {
	if len(args) > 0 {
		return clierrors.UsageFailure("The project here is an agent, which has the name and the slug that its spec states",
			"Run 'musher deploy' with no name")
	}

	var refused string

	cmd.LocalNonPersistentFlags().VisitAll(func(flag *pflag.Flag) {
		if flag.Changed && flag.Name != "yes" && refused == "" {
			refused = flag.Name
		}
	})

	if refused != "" {
		return clierrors.UsageFailure("--"+refused+" does not apply to an agent, and the project here is one",
			"Change the agent in its spec, "+project.Directory+"/"+project.AgentFile)
	}

	return nil
}

// openAgent checks the whole project, and answers its agent and the agent's file.
func openAgent(out *output.Writer, directory string) (agent *project.Agent, file string, err error) {
	if _, err = source.OpenProject(out, directory); err != nil {
		return nil, "", err
	}

	file = filepath.Join(directory, project.AgentFile)

	agent, _, err = project.LoadAgent(file)
	if err != nil {
		return nil, "", source.ValidateFailure(err)
	}

	agent.DisplayName = strings.TrimSpace(agent.DisplayName)

	return agent, file, nil
}

// titleFor is the role that a new agent is added with. Musher asks for one, and a spec may
// state none: then it is what the agent knows, or that it is an agent.
func titleFor(agent *project.Agent) string {
	for _, stated := range []string{agent.Title, agent.Expertise} {
		if title := strings.TrimSpace(stated); title != "" {
			return title
		}
	}

	return "Agent"
}

// confirmAgent says what is sent, and who can read it, and asks.
func confirmAgent(out *output.Writer, agent *project.Agent, file string, target *platform.AgentTarget, yes bool) error {
	out.Info("Musher keeps a copy of the whole file, and members of %s who may see its agents can read it. Keep secrets out of it",
		wording.OneLine(target.Organization))

	prompter := prompt.New(out)
	if yes || out.NoInput || out.JSON || out.Quiet || !prompter.CanPrompt() {
		return nil
	}

	out.Muted("Deploy %s", wording.OneLine(agent.DisplayName))
	out.Muted("  spec:         %s", source.Shown(file))
	out.Muted("  organization: %s", wording.OneLine(target.Organization))
	out.Muted("  agent:        %s", targetLabel(target))

	return askToDeploy(prompter)
}

func targetLabel(target *platform.AgentTarget) string {
	switch agent := target.Agent; {
	case agent == nil:
		return "a new one"
	case agent.Slug == "":
		return wording.OneLine(agent.DisplayName) + ", which has no slug yet and gets the spec's"
	default:
		return wording.OneLine(agent.DisplayName) + " (" + agent.Slug + ")"
	}
}

// agentPayload is what --json answers.
type agentPayload struct {
	Agent struct {
		ID          string `json:"id"`
		Slug        string `json:"slug"`
		DisplayName string `json:"displayName"`
	} `json:"agent"`
	IsNewAgent    bool `json:"isNewAgent"`
	Revision      int  `json:"revision"`
	IsNewRevision bool `json:"isNewRevision"`
	// Setup is null where Musher does not say what is left.
	Setup *client.AgentSetup `json:"setup"`
}

// reportAgentDeploy says what Musher has now, and what a person does next.
func reportAgentDeploy(out *output.Writer, agent *project.Agent, deployed *platform.AgentDeployed) error {
	name := wording.OneLine(agent.DisplayName)

	if deployed.SetupTrouble != nil {
		out.Warning("%s is deployed, but what is left to set up is not known: %v", name, deployed.SetupTrouble)
	}

	if out.JSON {
		payload := agentPayload{
			IsNewAgent: deployed.IsNewAgent, Revision: deployed.Sent.Revision, IsNewRevision: deployed.Sent.IsNew, Setup: deployed.Setup,
		}
		payload.Agent.ID, payload.Agent.Slug, payload.Agent.DisplayName = deployed.Agent.ID, agent.Slug, agent.DisplayName

		return kit.WriteJSONLine(out, payload)
	}

	switch {
	case deployed.IsNewAgent:
		out.Success("Added %s, with revision %d of its spec", name, deployed.Sent.Revision)
	case deployed.Sent.IsNew:
		out.Success("Revision %d of %s's spec is in force", deployed.Sent.Revision, name)
	default:
		out.Success("Nothing changed: revision %d of %s's spec is in force already", deployed.Sent.Revision, name)
	}

	if deployed.Agent.RunsOnHostedAgentID == "" {
		out.Info("Musher does not run %s. Start it here with 'musher agent run'", name)
	} else if deployed.Sent.IsNew {
		out.Info("%s runs on Musher, and goes on with the revision it runs until this one is applied", name)
	}

	for _, line := range leftToDo(name, deployed.Setup) {
		out.Info("%s", line)
	}

	return nil
}

// leftToDo says which required steps are left, one line each.
func leftToDo(name string, setup *client.AgentSetup) []string {
	if setup == nil || setup.RequiredDoneCount >= setup.RequiredCount {
		return nil
	}

	lines := []string{fmt.Sprintf("%d of %d required steps are done before %s can do its job:", setup.RequiredDoneCount, setup.RequiredCount, name)}

	for index := range setup.Steps {
		if step := &setup.Steps[index]; step.IsRequired {
			if text := stepText(step); text != "" {
				lines = append(lines, "  "+text)
			}
		}
	}

	return lines
}

// stepText is what a person does for a step, or "" for one that is done.
func stepText(step *client.AgentSetupStep) string {
	what := "Approve or refuse its request to act for its sponsor"
	if step.Kind == client.SetupCredential {
		what = "Give it " + wording.OneLine(step.Subject)
		if step.Purpose != nil {
			what += ": " + wording.OneLine(*step.Purpose)
		}
	}

	switch step.Status {
	case client.SetupToDo:
		return what
	case client.SetupNotWorking:
		return what + " (the one it has does not work)"
	case client.SetupNotKnown:
		return what + " (it has not said whether it has it)"
	default:
		return ""
	}
}
