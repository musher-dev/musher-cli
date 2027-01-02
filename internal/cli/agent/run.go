package agent

import (
	"context"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/musher-dev/musher-cli/internal/agenthealth"
	"github.com/musher-dev/musher-cli/internal/briefing"
	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/cli/meta"
	"github.com/musher-dev/musher-cli/internal/cli/signin"
	"github.com/musher-dev/musher-cli/internal/cli/source"
	"github.com/musher-dev/musher-cli/internal/computer"
	"github.com/musher-dev/musher-cli/internal/env"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/harness"
	"github.com/musher-dev/musher-cli/internal/harnesssetup"
	"github.com/musher-dev/musher-cli/internal/healthreport"
	"github.com/musher-dev/musher-cli/internal/paths"
	"github.com/musher-dev/musher-cli/internal/project"
	"github.com/musher-dev/musher-cli/internal/service"
	"github.com/musher-dev/musher-cli/internal/wording"
)

// notStarted is what does not happen when a document is wrong.
const notStarted = harnesssetup.NotStarted

// runFlags is the command line of `musher agent run`.
type runFlags struct {
	harness string
	desk    string
	dryRun  bool
	// alone leaves Musher out, and noBrowser asks for a code to paste.
	alone     bool
	noBrowser bool
	// allowNoSpec starts the harness as it is when there is no spec at the path.
	allowNoSpec bool
	// keepSettings runs OpenClaw on the person's own settings alone.
	keepSettings bool
	// stopTimeout is how long the harness has to end once it was told to.
	stopTimeout time.Duration

	// fromMusher says that path is the slug of an agent, whatever is in this folder, and
	// fetched is the spec that was read there.
	fromMusher bool
	fetched    *agentSpec

	// path and own are the arguments before and after --.
	path string
	own  []string
}

// runLong is what the help of `musher agent run` says.
const runLong = `Start an agent in this terminal from its spec, an agent.yaml, and stay until it ends.

path is the spec, or a folder that holds one. Without it, the spec is the one of the
project here, .musher/agent.yaml. A spec in .musher needs a config.yaml beside it that
states the same metadata.slug, or the command ends with 11.

When nothing here has the name, and it can be an agent's slug, the command reads the
newest published spec of that agent, if Musher is where its spec is kept. The first line
says which revision is run. Nothing of the spec stays here. The first
time, a person approves the agent's sign-in in the browser. Where a person or another
agent is signed in already, set MUSHER_PROFILE to a name for this agent, which keeps its
sign-in apart. When an agent.yaml here, in .musher or in agents/<slug> is about the same
agent and says something else, the agent is not started, and you choose: name the file, or
add --from-musher. A file or folder here that is named like the agent is its spec, until
that is kept in Musher: then the same rule is for it, and one that holds something else is
ignored. In a script or a service, always add --from-musher. An API key cannot read a spec, the agent's own neither.

Musher has to answer for that. While it does not, an agent is not started by its slug, and
no older copy is used. The command then says how to start it from a file. It mostly ends
with 3, 5 or 13 then, and the next try may succeed. A file here that is named like the agent and is its spec is
still run then, with a warning. A revision that is published while the agent runs counts from
its next start.

Exit code 10 means that the agent was not started because two places disagree, and a person
has to choose: a spec here and the one in Musher, where the spec is kept, or the desks.

The agent runs on a harness that is installed here: Claude Code, Codex, OpenClaw or
Hermes. It is told who the agent is, its charter, and the charter of the desk it staffs. For what the
agent is responsible for, the desk's charter wins where the two differ. The limits of
both apply, and the stricter one holds.

The desk is the one the agent staffs on Musher, or the one in the file that --desk names.
When these are two different desks, the agent is not started. When Musher does not say
within 15 seconds which desk it is, the command says so, and the agent starts with the
desk of the file, or without one.

What follows -- is passed to the harness as it is, such as its own flags or a first prompt.

Musher is told how the agent is while it runs, as by 'musher agent report'. The first
time, a person in your organization approves the agent in the browser, as with 'musher
agent link'. Musher then shows the agent's name, title and health to the members of the
organization. Codex does not say whether an agent works or waits, so there Musher shows
that as unknown. When Musher cannot be told, the agent starts all the same and runs on.
--no-connect leaves Musher out, and then only --desk names a desk.

Musher is also sent the spec, whole and byte for byte with its comments, when it does not
have this text of it yet, so keep secrets out of it. It keeps each text it was sent, and
members of your organization who may see its agents can read them. The file here stays
the original, until a person moves the spec into Musher. From then on Musher keeps
nothing of the file, the command says so, and the agent here still runs with it. To start
it from the spec in Musher, name its slug. The spec stays here with --no-connect, with
the key of a person, and where the organization does not have this turned on. The desk's
file is never sent.

On Codex a conversation that began earlier cannot be resumed, because it would keep the
instructions it began with. What Codex saves of your choices in a run, such as to trust
this folder, is gone when it ends.

On OpenClaw this runs 'openclaw gateway', with your own settings and the one agent they
have. The briefing is in .musher-agent in that agent's workspace while the command runs.
Leave it there: without it new conversations are not told the charter, and nothing says so.
OpenClaw changes no settings meanwhile, so change them without musher.

On Hermes this runs 'hermes', or its gateway with -- gateway run. The briefing is in the
environment of Hermes and of the programs it starts. Other users cannot read it there. A
gateway has it in .musher-agent in Hermes's folder too, for the chat of a hosted agent. A
conversation that began earlier cannot be resumed here, because it would keep what it was
first told. Hermes is not started when its own .env or config.yaml names
HERMES_EPHEMERAL_SYSTEM_PROMPT, which would replace the briefing. Its HTTP API tells the
agent only what each request says, so a program of yours that uses it has to send the
charter itself.

Of OpenClaw and Hermes, Musher is told only whether they are there and which version.
Whether the agent works, waits or is idle is unknown to it.

The harness keeps its own sign-in, settings and permissions. It has the terminal, so
Ctrl-C is the harness's. Asked to stop with SIGTERM, or when the terminal closes, the
command passes that on, and after 7 seconds, or --stop-timeout, it ends the harness. Keep
that below the time that a container has to stop. It
never starts one again. It exits with 0 when the harness did or when it was asked to
stop, with 6 when the harness failed, and with 130 when Ctrl-C ended it.

The harness has MUSHER_AGENT_BRIEFED in its environment, set to the agent's slug, which
says that the agent was told who it is.

OpenClaw can change its settings during a run with --keep-settings. It then runs on its
own settings alone, and those have to name the briefing. Whoever can change them can keep
the charter from the agent, from the next conversation on. Who started the agent has to put
that back before each start: a hosted agent's template does, so there it lasts until the
next start. When the settings leave the charter out at the start, the agent starts all the
same, and the first line and a warning say that it is not told its charter.

In a container, --allow-no-spec starts the harness also when no spec was given, which is
so when the file at path is empty or not there. The harness then starts as it would by
itself. It is told no charter, the command says so and names the path, and Musher is left
out. A charter that a killed run left for OpenClaw or Hermes is removed first, and the
command says that too. A conversation on either that began with a charter may keep it. The flag needs
path and --harness. A spec that is there and wrong still starts nothing.

--dry-run prints the command, the files it would read, whole, and which fields of the
spec would have no effect. It writes nothing, and uses the network only to read the spec of an
agent that is named by its slug, so a desk that only Musher knows is not in it.`

func newAgentRunCmd(factory kit.Factory) *cobra.Command {
	flags := &runFlags{}

	cmd := kit.NewRunCmd(factory, &kit.CommandSpec{
		Use:   "run [path|slug]",
		Short: "Start an agent here from its spec",
		Long:  runLong,
		Example: `  musher agent run
  musher agent run agents/atlas --no-connect
  musher agent run agents/atlas --dry-run
  musher agent run agents/atlas --desk desks/platform/desk.yaml
  musher agent run agents/atlas --harness claude-code --dry-run --json
  musher agent run agents/atlas --harness codex
  musher agent run agents/atlas --harness openclaw --no-connect
  musher agent run agents/atlas --harness hermes --no-connect -- gateway run
  musher agent run atlas
  musher agent run atlas --from-musher --dry-run
  musher agent run /etc/musher/agent.yaml --allow-no-spec --harness openclaw --keep-settings --no-connect --stop-timeout 25s
  musher agent run agents/atlas -- "Look at what broke CI last night"`,
		Operations: []string{
			"list_organizations", "list_organization_agents", "list_own_desk_staffings", "read_held_desk",
			"get_agent_spec", "send_agent_spec", "report_agent_health",
		},
		// It signs in itself, as the agent, and runs without.
		Local: true,
		Flags: func(set *pflag.FlagSet) {
			set.StringVar(&flags.harness, "harness", "", "Harness to run the agent on (default: the one its spec names)")
			set.StringVar(&flags.desk, "desk", "", "Desk the agent staffs, as a desk.yaml `file` (default: the one it staffs on Musher)")
			set.BoolVar(&flags.dryRun, "dry-run", false, "Print how the agent would be started, and start nothing")
			set.BoolVar(&flags.alone, "no-connect", false, "Leave Musher out: do not sign in, read no desk there, send no spec, and do not report how the agent is")
			set.BoolVar(&flags.allowNoSpec, "allow-no-spec", false, "Start the harness as it is, told no charter, when path is empty or not there")
			set.BoolVar(&flags.fromMusher, "from-musher", false, "Take the argument as the slug of an agent whose spec is kept in Musher, whatever is in this folder")
			set.BoolVar(&flags.keepSettings, "keep-settings", false, "Run OpenClaw on its own settings alone, which have to name the briefing")
			set.DurationVar(&flags.stopTimeout, "stop-timeout", service.Grace, "Time the harness has to end once it was told to")
			set.BoolVar(&flags.noBrowser, signin.FlagNoBrowser, false, signin.UsageNoBrowser)
		},
	}, func(ctx context.Context, c *kit.Call) error { return flags.run(ctx, c, factory.Service) })

	cmd.Args = flags.split

	return meta.WithLifecycle(cmd, meta.Lifecycle{NoUpdates: true, HandsOver: true})
}

// run starts the agent, or prints how it would.
func (f *runFlags) run(ctx context.Context, c *kit.Call, signIn signedIn) error {
	if err := f.check(); err != nil {
		return err
	}

	if err := f.fetch(ctx, c.Out, signIn); err != nil {
		return err
	}

	lacks, err := f.lacksSpec()
	if err != nil {
		return err
	}

	if !f.dryRun {
		if c.Out.JSON {
			return clierrors.UsageFailure("--json is for the plan alone: the terminal is the agent's while it runs", "Add --dry-run")
		}

		starter := newStarter(signIn, !f.noBrowser)
		starter.grace = f.stopTimeout

		if lacks != "" {
			return starter.startWithoutSpec(ctx, c.Out, f, lacks)
		}

		return starter.start(ctx, c.Out, f)
	}

	if lacks != "" {
		plan, planErr := planWithoutSpec(ctx, f, lacks)
		if planErr != nil {
			return planErr
		}

		return printPlanWithoutSpec(c.Out, plan)
	}

	plan, err := planRun(ctx, f, dryRunDirectory)
	if err != nil {
		return err
	}

	if !f.alone && f.desk == "" {
		plan.Warnings = append(plan.Warnings, "Musher was not asked which desk the agent staffs, so a desk there is not in this plan")
	}

	if c.Out.JSON {
		return c.Out.PrintJSON(plan) //nolint:wrapcheck // it says what failed
	}

	printPlan(c.Out, plan)

	return nil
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
	// File is "" for a spec that is kept in Musher, and Revision is 0 for a file.
	File     string      `json:"file,omitempty"`
	Revision int         `json:"revision,omitempty"`
	Desk     string      `json:"desk,omitempty"`
	Harness  usedHarness `json:"harness"`

	*harness.Plan

	agent  *project.Agent
	reader agenthealth.Harness
	// staffs is the desk the agent is told of, or nil, and from is where it was read.
	staffs *project.Desk
	from   string
	// chosen, options and machine are what a plan is made of beside the desk, and problem
	// is what is wrong with the harness here.
	chosen  harness.Harness
	options *harness.Options
	machine *computer.Computer
	problem string
	// notes are warnings that have nothing to do with what the agent is told.
	notes []string
	// settings and home are where the harness reads its briefing, if that is not in the
	// folder of the run.
	settings *harness.Settings
	home     string
	// keepsSettings says that the harness's own settings decide what the agent is told.
	keepsSettings bool
	// lacks says why there is no spec, left are the briefings that earlier runs left where
	// the harness could still find them, and unsure says that nobody knows. A plan without a
	// spec alone has them.
	lacks  string
	left   []string
	unsure bool
	// missing says that the harness is not on this machine.
	missing bool
}

// usedHarness is a harness as it is on this machine.
type usedHarness struct {
	Name    string `json:"name"`
	Product string `json:"product"`
	Version string `json:"version,omitempty"`
}

// dryRunDirectory is where the files of a run would be. It is not made.
func dryRunDirectory() (string, error) {
	runs, err := paths.AgentRunsDir()
	if err != nil {
		return "", clierrors.Wrap(clierrors.ExitGeneral, "Could not find the folder for the agent's files", err)
	}

	return filepath.Join(runs, "dry-run"), nil
}

// planRun works out how an agent is started. It reads this machine and changes nothing.
// directory is asked for once nothing in the documents stands in the way.
func planRun(ctx context.Context, flags *runFlags, directory func() (string, error)) (*runPlan, error) {
	spec, err := flags.spec()
	if err != nil {
		return nil, err
	}

	made := &runPlan{File: spec.File, Revision: spec.Revision, agent: spec.Agent}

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

	folder, err := directory()
	if err != nil {
		return nil, err
	}

	made.chosen, made.machine, made.reader = chosen, computer.Read("."), agenthealth.ReaderOf(chosen.Name())

	var version string

	version, made.missing, made.problem = versionHere(ctx, chosen, made.reader)
	made.Harness = usedHarness{Name: chosen.Name(), Product: chosen.Product(), Version: version}

	made.notes = flags.longStop()
	made.settings = chosen.Settings()
	made.options = &harness.Options{Agent: spec.Agent, Directory: folder, Version: version, Arguments: flags.own}

	if err := harnesssetup.ReadSettings(made.settings, made.options); err != nil {
		return nil, err //nolint:wrapcheck // it says what failed
	}

	made.home, made.keepsSettings = made.options.Home, flags.keepSettings

	_, isOpenClaw := chosen.(harness.OpenClaw)
	if flags.keepSettings && !isOpenClaw {
		return nil, clierrors.UsageFailure("--keep-settings is for OpenClaw alone",
			"Leave it out. musher changes no settings of "+chosen.Product()+"'s")
	}

	if isOpenClaw {
		if made.missing {
			return nil, notInstalled(chosen)
		}

		if err := harnesssetup.ReadOpenClaw(ctx, made.options, flags.keepSettings); err != nil {
			return nil, err //nolint:wrapcheck // it says what failed
		}
	}

	if _, isHermes := chosen.(harness.Hermes); isHermes {
		if err := harnesssetup.ReadHermes(made.options); err != nil {
			return nil, err //nolint:wrapcheck // it says what failed
		}
	}

	if err := made.tell(desk, made.Desk); err != nil {
		return nil, err
	}

	return made, nil
}

// tell makes the plan one that tells the agent of a desk, or of none when it is nil. from
// says where the desk was read.
func (p *runPlan) tell(desk *project.Desk, from string) error {
	plan, err := p.chosen.Plan(briefing.New(p.agent, desk, p.machine), p.options)
	if err != nil {
		return err //nolint:wrapcheck // it says what stands in the way
	}

	// The plan hands the briefing over, whatever is in it.
	plan.Environment[env.AgentBriefed] = p.agent.Slug

	if plan.Untold != "" {
		plan.Environment[env.AgentBriefed] = ""
	}

	if p.problem != "" {
		plan.Warnings = append(plan.Warnings, p.problem)
	}

	plan.Warnings = append(plan.Warnings, p.notes...)

	p.Plan, p.staffs, p.from = plan, desk, from

	return nil
}

// versionHere asks a harness for its version, and says what is wrong with it.
func versionHere(ctx context.Context, chosen harness.Harness, reader agenthealth.Harness) (version string, missing bool, problem string) {
	version, ready := reader.Version(ctx)

	switch {
	case ready.Reason == healthreport.ReasonNotInstalled:
		return "", true, chosen.Program() + " is not on the PATH, so the agent could not be started here"
	case version == "":
		return "", false, chosen.Program() + " did not say its version"
	default:
		return version, false, ""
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
