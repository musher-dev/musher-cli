package agent

import (
	"context"
	"path/filepath"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/musher-dev/musher-cli/internal/agenthealth"
	"github.com/musher-dev/musher-cli/internal/briefing"
	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/cli/meta"
	"github.com/musher-dev/musher-cli/internal/cli/source"
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/computer"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/harness"
	"github.com/musher-dev/musher-cli/internal/paths"
	"github.com/musher-dev/musher-cli/internal/project"
	"github.com/musher-dev/musher-cli/internal/wording"
)

// notStarted is what does not happen when a document is wrong.
const notStarted = "the agent was not started"

// runFlags is the command line of `musher agent run`.
type runFlags struct {
	harness string
	desk    string
	dryRun  bool

	// path and own are the arguments before and after --.
	path string
	own  []string
}

func newAgentRunCmd(factory kit.Factory) *cobra.Command {
	flags := &runFlags{}

	cmd := kit.NewRunCmd(factory, &kit.CommandSpec{
		Use:   "run [path]",
		Short: "Print how an agent would be started here from its spec",
		Long: `Print how an agent would be started on this machine from its spec, an agent.yaml.
This version of musher starts nothing yet, so --dry-run is required.

path is the spec, or a folder that holds one. Without it, the spec is the one of the
project here, .musher/agent.yaml.

The agent runs on a harness that is installed here, which today is Claude Code. The
harness is told who the agent is, its charter, and with --desk the charter of the desk
it staffs. For what the agent is responsible for, the desk's charter wins where the two
differ. The limits of both apply, and the stricter one holds.

What follows -- is passed to the harness as it is, such as its own flags or a first prompt.

--dry-run prints the command, the files it would read, whole, and which fields of the
spec would have no effect. It writes nothing and does not use the network.`,
		Example: `  musher agent run --dry-run
  musher agent run agents/atlas --dry-run
  musher agent run agents/atlas --desk desks/platform/desk.yaml --dry-run
  musher agent run agents/atlas --harness claude-code --dry-run --json
  musher agent run agents/atlas --dry-run -- "Look at what broke CI last night"`,
		Local: true,
		Flags: func(set *pflag.FlagSet) {
			set.StringVar(&flags.harness, "harness", "", "Harness to run the agent on (default: the one its spec names)")
			set.StringVar(&flags.desk, "desk", "", "Desk the agent staffs, as a desk.yaml `file`")
			set.BoolVar(&flags.dryRun, "dry-run", false, "Print how the agent would be started, and start nothing")
		},
		Check: func() error {
			if flags.dryRun {
				return nil
			}

			return clierrors.UsageFailure("This version of musher cannot start an agent yet. It prints how it would",
				"Add --dry-run")
		},
	}, func(ctx context.Context, c *kit.Call) error {
		plan, err := planRun(ctx, flags)
		if err != nil {
			return err
		}

		if c.Out.JSON {
			return c.Out.PrintJSON(plan)
		}

		printPlan(c.Out, plan)

		return nil
	})

	cmd.Args = flags.split

	return meta.WithLifecycle(cmd, meta.Lifecycle{NoUpdates: true})
}

// split tells the spec's path from the harness's own arguments. Only -- does: a
// harness's flag before it is a mistake that Cobra reports.
func (f *runFlags) split(cmd *cobra.Command, args []string) error {
	ours := args

	if dash := cmd.ArgsLenAtDash(); dash >= 0 {
		ours, f.own = args[:dash], args[dash:]
	}

	if err := meta.CountArgs(cmd, ours, 0, 1); err != nil {
		return err
	}

	if len(ours) > 0 {
		f.path = ours[0]
	}

	return nil
}

// runPlan is how an agent would be started, and what --json prints.
type runPlan struct {
	File    string      `json:"file"`
	Desk    string      `json:"desk,omitempty"`
	Harness usedHarness `json:"harness"`

	*harness.Plan

	agent *project.Agent
}

// usedHarness is a harness as it is on this machine.
type usedHarness struct {
	Name    string `json:"name"`
	Product string `json:"product"`
	Version string `json:"version,omitempty"`
}

// planRun works out how an agent is started. It reads this machine and changes nothing.
func planRun(ctx context.Context, flags *runFlags) (*runPlan, error) {
	spec, err := readAgentSpec("musher agent run", flags.path, notStarted)
	if err != nil {
		return nil, err
	}

	made := &runPlan{File: spec.File, agent: spec.Agent}

	var desk *project.Desk

	if flags.desk != "" {
		if desk, err = readDesk(flags.desk); err != nil {
			return nil, err
		}

		made.Desk = filepath.ToSlash(flags.desk)
	}

	chosen, err := harness.Choose(flags.harness, spec.Harness)
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what to choose from
	}

	runs, err := paths.AgentRunsDir()
	if err != nil {
		return nil, clierrors.Wrap(clierrors.ExitGeneral, "Could not find the folder for the agent's files", err)
	}

	version, missing := versionHere(ctx, chosen)
	made.Harness = usedHarness{Name: chosen.Name(), Product: chosen.Product(), Version: version}

	made.Plan, err = chosen.Plan(briefing.New(spec.Agent, desk, computer.Read(".")), &harness.Options{
		Agent: spec.Agent, Directory: filepath.Join(runs, "dry-run"), Version: version, Arguments: flags.own,
	})
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what stands in the way
	}

	if missing != "" {
		made.Warnings = append(made.Warnings, missing)
	}

	return made, nil
}

// versionHere asks a harness for its version, and says what is wrong with it.
func versionHere(ctx context.Context, chosen harness.Harness) (version, missing string) {
	version, ready := agenthealth.NewClaudeCode().Version(ctx)

	switch {
	case ready.Reason == client.ReasonNotInstalled:
		return "", chosen.Program() + " is not on the PATH, so the agent could not be started here"
	case version == "":
		return "", chosen.Program() + " did not say its version"
	default:
		return version, ""
	}
}

// readDesk reads the desk an agent staffs.
func readDesk(file string) (*project.Desk, error) {
	desk, report, err := project.LoadDesk(file)
	if err != nil {
		return nil, source.ValidateFailure(err)
	}

	if desk == nil {
		return nil, &clierrors.CLIError{
			Message: "The desk is not valid, so " + notStarted + ": " + wording.Printable(filepath.ToSlash(file)),
			Hint:    "Fix the problems listed above, and run this command again",
			Details: source.Problems(report),
			Code:    clierrors.ExitInvalidSpec,
		}
	}

	return desk, nil
}
