package main

import (
	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/cli"
	"github.com/musher-dev/musher-cli/internal/cli/agent"
	"github.com/musher-dev/musher-cli/internal/cli/agentaccess"
	"github.com/musher-dev/musher-cli/internal/cli/agentoverview"
	"github.com/musher-dev/musher-cli/internal/cli/auth"
	"github.com/musher-dev/musher-cli/internal/cli/desk"
	"github.com/musher-dev/musher-cli/internal/cli/hostedagent"
	"github.com/musher-dev/musher-cli/internal/cli/mcp"
	versioncmd "github.com/musher-dev/musher-cli/internal/cli/version"
)

// slimLacks are the commands of the full edition that the slim one has not, each with all
// below it. The packages that make them are not linked, so a test compares this with them.
var slimLacks = []string{
	"init", "validate", "build", "deploy",
	"deployment", "status", "logs", "replica",
	"environment", "variable", "custom-domain", "endpoint", "volume", "shared-volume", "registry-credential",
	"listing", "blueprint", "component",
	"config", "doctor", "update", "completion",
	"runner",
	// People manage the agents that Musher runs, and not the agents in such an image.
	"agent create", "agent host", "agent setup", "agent update", "agent stop", "agent resume", "agent restart", "agent delete",
	// People say what a desk is for, and not who works there.
	"desk create", "desk update",
}

// newSlimProgram lists the commands of the slim edition, for images in which agents work
// (docs/decisions/0007). It has no tag, so that the tests of the full edition see it.
func newSlimProgram() *cli.Program {
	return &cli.Program{
		Long: `The slim edition of musher, for images in which agents work.

It serves a desk's worklist to an agent, works at a desk, signs an agent in,
reports how it is, and lets members chat with one that Musher hosts. It does not update itself. The full edition has every command:
https://github.com/musher-dev/musher-cli#install`,
		Groups: []cli.Group{
			{ID: groupRun, Title: "Run:", Commands: []*cobra.Command{agent.New(factory, nil, append(agentoverview.Commands(factory), agentaccess.New(factory))...), hostedagent.New()}},
			{ID: groupOrganization, Title: "Organization:", Commands: []*cobra.Command{desk.New(factory)}},
			{ID: groupMachine, Title: "This machine:", Commands: []*cobra.Command{auth.New(factory), versioncmd.New(factory)}},
			{ID: groupAgents, Title: "For agents:", Commands: []*cobra.Command{mcp.New()}},
		},
		Lacks: slimLacks,
	}
}
