package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/musher-dev/musher-cli/internal/agenthealth"
	"github.com/musher-dev/musher-cli/internal/buildinfo"
	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/observability"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/paths"
	"github.com/musher-dev/musher-cli/internal/platform"
)

// The commands that run beside an agent. Nobody watches them, so the root's hooks do
// not look for an update of a binary that is in use, and print no notice.
const (
	cmdNameAgent  = "agent"
	cmdNameReport = "report"
	cmdNameLink   = "link"
)

// isAgentReporter reports whether cmd is `musher agent report` or `musher agent
// link`, which goes on as a reporter.
func isAgentReporter(cmd *cobra.Command) bool {
	return (cmd.Name() == cmdNameReport || cmd.Name() == cmdNameLink) && isUnder(cmd, cmdNameAgent)
}

func newAgentCmd() *cobra.Command {
	return newNounCmd(cmdNameAgent, "Tell Musher how an agent that runs elsewhere is",
		`Tell Musher how an agent is that runs on a machine Musher does not host.

The agent is the one whose key this CLI is signed in with.`,
		newAgentLinkCmd(), newAgentReportCmd())
}

// reportFlags holds the flags of a command that reports.
type reportFlags struct {
	once   bool
	dryRun bool
}

func (f *reportFlags) add(set *pflag.FlagSet) {
	set.BoolVar(&f.once, "once", false, "Send one report and exit, with 0 if Musher took it")
	set.BoolVar(&f.dryRun, "dry-run", false, "Print the report that would be sent, as JSON, and send nothing")
}

func newAgentReportCmd() *cobra.Command {
	flags := &reportFlags{}

	return newRunCmd(&commandSpec{
		Use:   cmdNameReport,
		Short: "Report how the agent on this machine is, until stopped",
		Long: `Report to Musher how the agent on this machine is, about once a minute, until
stopped with Ctrl-C or SIGTERM. Run it beside the agent, signed in as the agent:
put the agent's own key in MUSHER_API_KEY.

A report says whether Claude Code is there, signed in, and working, waiting for a
person or idle, and whether the machine has disk and memory left. It holds only
versions, times, counts and fixed words. It never holds a prompt, code, a path, a
machine name, an address or a secret. --dry-run prints one and sends nothing.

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
	}, func(ctx context.Context, c *call) error { return reportAgent(ctx, c.Out, flags) })
}

func reportAgent(ctx context.Context, out *output.Writer, flags *reportFlags) error {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	say := func(line string) { out.Info("%s %s", time.Now().UTC().Format(time.RFC3339), line) }

	monitor, err := newAgentMonitor(say)
	if err != nil {
		return err
	}

	reporter := &agentReporter{}

	if !flags.once && !flags.dryRun {
		return agenthealth.Run(withoutRequestLogs(ctx), monitor, reporter.send, say) //nolint:wrapcheck // the use case says what failed
	}

	report := monitor.Read(ctx)

	if flags.dryRun && ctx.Err() == nil {
		return writeJSONLine(out, report)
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

func newAgentMonitor(say func(string)) (*agenthealth.Monitor, error) {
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
		ReporterID: id, Version: buildinfo.Version, Harness: agenthealth.NewClaudeCode(), ConditionsDir: conditions,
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

// agentReporter sends reports, signed in with whatever this CLI is signed in with.
type agentReporter struct {
	service *platform.Service
}

func (r *agentReporter) send(ctx context.Context, report *client.AgentHealthReport) (*client.AgentHealthReceipt, error) {
	if r.service == nil {
		service, err := platformService(ctx)
		if err != nil {
			return nil, err
		}

		r.service = service
	}

	receipt, err := r.service.ReportAgentHealth(ctx, report)

	// Somebody may have signed in again, or changed the key, by the next attempt.
	var cliErr *clierrors.CLIError
	if clierrors.As(err, &cliErr) && (cliErr.Code == clierrors.ExitAuth || cliErr.Code == clierrors.ExitPermission) {
		r.service = nil
	}

	return receipt, err //nolint:wrapcheck // the use case says what failed
}
