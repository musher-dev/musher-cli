package main

import (
	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/cli"
	"github.com/musher-dev/musher-cli/internal/cli/agent"
	"github.com/musher-dev/musher-cli/internal/cli/auth"
	"github.com/musher-dev/musher-cli/internal/cli/catalog"
	configcmd "github.com/musher-dev/musher-cli/internal/cli/config"
	"github.com/musher-dev/musher-cli/internal/cli/configure"
	"github.com/musher-dev/musher-cli/internal/cli/deployment"
	"github.com/musher-dev/musher-cli/internal/cli/desk"
	"github.com/musher-dev/musher-cli/internal/cli/home"
	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/cli/machine"
	"github.com/musher-dev/musher-cli/internal/cli/mcp"
	"github.com/musher-dev/musher-cli/internal/cli/project"
	"github.com/musher-dev/musher-cli/internal/cli/runner"
	versioncmd "github.com/musher-dev/musher-cli/internal/cli/version"
	"github.com/musher-dev/musher-cli/internal/output"
)

// factory makes the commands of this program: they use the platform as the person who
// signed in.
var factory = kit.Factory{Service: kit.SignedIn}

func defaultOutput() *output.Writer {
	return output.Default()
}

// Help group IDs, from contracts/cli/vocabulary.json.
const (
	groupProject      = "project"
	groupRun          = "run"
	groupConfigure    = "configure"
	groupDiscover     = "discover"
	groupOrganization = "organization"
	groupMachine      = "machine"
	groupAgents       = "agents"
)

func newRootCmd() *cobra.Command {
	return newRootCmdWithOutput(defaultOutput())
}

func newRootCmdWithOutput(out *output.Writer) *cobra.Command {
	return cli.NewRoot(out, newProgram())
}

// newProgram lists the commands of this program, under the headings of its help.
func newProgram() *cli.Program {
	return &cli.Program{
		Groups: []cli.Group{
			{ID: groupProject, Title: "Project:", Commands: []*cobra.Command{
				project.NewInit(), project.NewValidate(), project.NewBuild(), project.NewDeploy(),
			}},
			{ID: groupRun, Title: "Run:", Commands: []*cobra.Command{
				deployment.New(factory), deployment.NewStatus(factory), deployment.NewLogs(factory), deployment.NewReplica(factory),
				agent.New(factory),
			}},
			{ID: groupConfigure, Title: "Configure:", Commands: []*cobra.Command{
				configure.NewEnvironment(factory), configure.NewVariable(factory), configure.NewCustomDomain(factory),
				configure.NewEndpoint(factory), configure.NewVolume(factory), configure.NewSharedVolume(factory),
				configure.NewRegistryCredential(factory),
			}},
			{ID: groupDiscover, Title: "Discover:", Commands: []*cobra.Command{
				catalog.NewListing(factory), catalog.NewBlueprint(factory), catalog.NewComponent(factory),
			}},
			{ID: groupOrganization, Title: "Organization:", Commands: []*cobra.Command{desk.New(factory)}},
			{ID: groupMachine, Title: "This machine:", Commands: []*cobra.Command{
				newWorkCmd(), auth.New(factory), configcmd.New(factory), machine.NewDoctor(factory, project.EngineChecks()...),
				machine.NewUpdate(), versioncmd.New(factory), machine.NewCompletion(),
			}},
			{ID: groupAgents, Title: "For agents:", Commands: []*cobra.Command{mcp.New()}},
		},
		// Runner mode: the host agent runs it inside an isolation guest.
		Hidden:  []*cobra.Command{runner.New()},
		Updates: machine.Updates{},
		Home:    home.New(project.Engine),
	}
}
