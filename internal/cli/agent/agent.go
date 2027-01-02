// Package agent makes `musher agent`: the commands that every agent of the organization has,
// the one that starts an agent here, and those that tell Musher how one that runs here is.
package agent

import (
	"context"
	"log/slog"
	"os/exec"
	"slices"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/musher-dev/musher-cli/internal/agenthealth"
	"github.com/musher-dev/musher-cli/internal/buildinfo"
	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/cli/meta"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/harness"
	"github.com/musher-dev/musher-cli/internal/healthreport"
	"github.com/musher-dev/musher-cli/internal/observability"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/paths"
	"github.com/musher-dev/musher-cli/internal/platform"
	"github.com/musher-dev/musher-cli/internal/service"
)

// besideAgent is how the commands that run beside an agent do. Nobody watches them,
// so they do not look for an update of a binary that is in use.
var besideAgent = meta.Lifecycle{Service: true, NoUpdates: true}

// New makes `musher agent`, with more that other packages make. hosting are the commands that
// only an agent Musher runs has, which the slim edition lacks.
func New(factory kit.Factory, hosting []*cobra.Command, more ...*cobra.Command) *cobra.Command {
	short, long := "See your agents, and run one on this machine",
		`See the organization's agents, and run one on a machine Musher does not host.

list and get say which agents there are, and how each is. run starts an agent
from its spec. link and report say how one that already runs is. access-report says
what an agent reaches.`
	if len(hosting) > 0 {
		short, long = "Create, run and manage your agents",
			`Create, run and manage the organization's agents. Musher can run an agent, or you
run it on a machine of your own.

list, get and setup work for both: setup does what is left before an agent can do
its job. create, update, stop, resume, restart and delete are
for an agent that Musher runs, and host has Musher run one of yours. run starts one
on this machine from its spec, and link and report say how one that already runs
here is. access-report says what an agent reaches.`
	}

	for _, cmd := range hosting {
		meta.NeedsOffering(cmd, meta.OfferingHosting)
	}

	commands := slices.Concat(hosting, []*cobra.Command{
		newAgentLinkCmd(factory), newAgentReportCmd(factory), newAgentRunCmd(factory),
	}, more)

	return meta.NeedsOffering(kit.NewNounCmd("agent", short, long, commands...), meta.OfferingAgents)
}

// reportFlags holds the flags of a command that reports.
type reportFlags struct {
	once    bool
	dryRun  bool
	harness string
}

func (f *reportFlags) add(set *pflag.FlagSet) {
	set.BoolVar(&f.once, "once", false, "Send one report and exit, with 0 if Musher took it")
	set.BoolVar(&f.dryRun, "dry-run", false, "Print the report that would be sent, as JSON, and send nothing")
	set.StringVar(&f.harness, "harness", "", "Harness the agent runs on (default: the first one here that Musher takes reports of)")
}

func newAgentReportCmd(factory kit.Factory) *cobra.Command {
	flags := &reportFlags{}

	return meta.WithLifecycle(kit.NewRunCmd(factory, &kit.CommandSpec{
		Use:   "report",
		Short: "Report how the agent on this machine is, until stopped",
		Long: `Report to Musher how the agent on this machine is, about once a minute, until
stopped with Ctrl-C or SIGTERM. Run it beside the agent, signed in as the agent:
put the agent's own key in MUSHER_API_KEY.

A report says whether the agent's harness, Claude Code or Codex, is there, signed
in, and working, waiting for a person or idle, whether the machine has disk and
memory left, and how much CPU, memory and disk there is and is in use. It holds
only versions, times, counts, sizes and fixed words. It never
holds a prompt, code, a path, a machine name, an address or a secret. --dry-run
prints one and sends nothing.

Codex says neither whether it works, waits or is idle, nor when its sign-in ends.
In the report of an agent on Codex the first is unknown, and the second is null.

It only reads. It starts, stops and changes nothing of the agent's, and when
Musher cannot be reached it goes on trying. It ends by itself only when a reporter
of the same agent that started later takes over, with exit code 16.

Other programs of the same user can add what they know, as files in
agent/conditions.d in Musher's runtime directory.`,
		Example: `  musher agent report
  musher agent report --once
  musher agent report --dry-run | jq`,
		Operations: []string{"list_organizations", "report_agent_health"},
		// It signs in when it first sends, and again when a sign-in is refused.
		Local: true,
		Flags: flags.add,
	}, func(ctx context.Context, c *kit.Call) error {
		reader, err := reportedOn(flags, "")
		if err != nil {
			return err
		}

		return reportAgent(ctx, factory.Service, c.Out, flags, reader, nil)
	}), besideAgent)
}

// reportedOn chooses the harness that is reported on: the one asked for, or the one the
// agent's spec names, or else the first that is here. Of the last two only one that
// Musher takes reports of counts. Without any it is the first of all, which is then
// reported as not installed.
func reportedOn(flags *reportFlags, stated string) (agenthealth.Harness, error) {
	if flags.harness != "" {
		chosen, err := harness.Choose(flags.harness, "")
		if err != nil {
			return nil, err //nolint:wrapcheck // it says what to choose from
		}

		reader := agenthealth.ReaderOf(chosen.Name())
		if !flags.dryRun && !healthreport.TakesReportsOf(reader.Kind()) {
			return nil, clierrors.UsageFailure("Musher takes no reports of an agent on "+chosen.Product()+" yet",
				"Add --dry-run to see what a report would hold")
		}

		return reader, nil
	}

	if chosen, err := harness.Choose("", stated); err == nil {
		if reader := agenthealth.ReaderOf(chosen.Name()); healthreport.TakesReportsOf(reader.Kind()) {
			return reader, nil
		}
	}

	known := harness.All()

	for _, each := range known {
		reader := agenthealth.ReaderOf(each.Name())
		if _, err := exec.LookPath(each.Program()); err == nil && healthreport.TakesReportsOf(reader.Kind()) {
			return reader, nil
		}
	}

	return agenthealth.ReaderOf(known[0].Name()), nil
}

// reportAgent reports until it is stopped. A spec, which only `agent link` has, is sent
// before the first report.
func reportAgent(
	ctx context.Context, signIn signedIn, out *output.Writer, flags *reportFlags, reader agenthealth.Harness, spec *specToSend,
) error {
	ctx, stop := service.Context(ctx)
	defer stop()

	say := func(line string) { out.Info("%s %s", time.Now().UTC().Format(time.RFC3339), line) }

	monitor, err := newAgentMonitor(say, reader)
	if err != nil {
		return err
	}

	reporter := &agentReporter{signIn: signIn}
	send := reporter.send

	if spec != nil && !flags.dryRun {
		spec.first(withoutRequestLogs(ctx), reporter, out, flags.once)

		send = spec.after(reporter, say)
	}

	if !flags.once && !flags.dryRun {
		return agenthealth.Run(withoutRequestLogs(ctx), monitor, send, say) //nolint:wrapcheck // the use case says what failed
	}

	report := monitor.Read(ctx)

	if flags.dryRun && ctx.Err() == nil {
		return kit.WriteJSONLine(out, report)
	}

	if ctx.Err() == nil {
		_, err = reporter.send(withoutRequestLogs(ctx), report)
	}

	if err == nil && ctx.Err() == nil {
		out.Success("Musher took the report")
	}

	// What was read or sent while it was being stopped says nothing.
	if ctx.Err() != nil {
		return clierrors.New(clierrors.ExitInterrupted, "Interrupted")
	}

	return err
}

func newAgentMonitor(say func(string), reader agenthealth.Harness) (*agenthealth.Monitor, error) {
	file, err := paths.AgentReporterFile()
	if err != nil {
		return nil, clierrors.ConfigFailed("find Musher's state directory", err)
	}

	conditions, err := paths.AgentConditionsDir()
	if err != nil {
		return nil, clierrors.ConfigFailed("find Musher's runtime directory", err)
	}

	id, err := agenthealth.ReporterID(file)
	if err != nil {
		say("This reporter's id could not be kept, so it has another one next time: " + err.Error())
	}

	return agenthealth.NewMonitor(&agenthealth.Options{
		ReporterID: id, Version: buildinfo.Version, Harness: reader, ConditionsDir: conditions,
	}), nil
}

// withoutRequestLogs keeps the client from logging each attempt while the platform
// cannot be reached, which is hours at a time. The command says it once.
func withoutRequestLogs(ctx context.Context) context.Context {
	if observability.FromContext(ctx).Enabled(ctx, slog.LevelDebug) {
		return ctx
	}

	return observability.WithLogger(ctx, slog.New(slog.DiscardHandler))
}

// signedIn answers the platform's use cases, as kit.Factory has it.
type signedIn = func(ctx context.Context) (*platform.Service, error)

// agentReporter sends reports, signed in with whatever this CLI is signed in with.
type agentReporter struct {
	signIn  signedIn
	service *platform.Service
}

// ready makes sure that there is a service to call.
func (r *agentReporter) ready(ctx context.Context) error {
	if r.service != nil {
		return nil
	}

	found, err := r.signIn(ctx)
	if err != nil {
		return err
	}

	r.service = found

	return nil
}

func (r *agentReporter) send(ctx context.Context, report *healthreport.AgentHealthReport) (*healthreport.AgentHealthReceipt, error) {
	if err := r.ready(ctx); err != nil {
		return nil, err
	}

	receipt, err := r.service.ReportAgentHealth(ctx, report)

	// Somebody may have signed in again, or changed the key, by the next attempt.
	var cliErr *clierrors.CLIError
	if clierrors.As(err, &cliErr) && (cliErr.Code == clierrors.ExitAuth || cliErr.Code == clierrors.ExitPermission) {
		r.service = nil
	}

	return receipt, err //nolint:wrapcheck // the use case says what failed
}
