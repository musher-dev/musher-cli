package main

import (
	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/cli"
	"github.com/musher-dev/musher-cli/internal/cli/kit"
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
