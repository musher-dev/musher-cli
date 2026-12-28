package deployment

import (
	"context"
	"fmt"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/cli/source"
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/platform"
	"github.com/musher-dev/musher-cli/internal/wording"
)

// defaultLogTail is how many lines a bare `musher logs` shows.
const defaultLogTail = 100

// logsFlags holds the parsed command line for `musher deployment logs`.
type logsFlags struct {
	follow     bool
	timestamps bool
	tail       int
	query      platform.LogQuery
}

// NewLogs builds `musher deployment logs`, and `musher logs`, which
// is the same command under a shorter name.
func NewLogs(factory kit.Factory) *cobra.Command {
	flags := &logsFlags{}

	return kit.NewRunCmd(factory, &kit.CommandSpec{
		Use:   "logs [name]",
		Short: "Read a deployment's logs",
		Long: `Print recent log lines for a deployment, or follow them live.

With no name, the deployment of the project around the current directory is
used. 'musher logs' is short for 'musher deployment logs'.

Log lines are the answer, so they go to stdout; everything else goes to
stderr. With --json each line is an object of its own.`,
		Example: `  musher logs api
  musher logs api --follow
  musher logs api -n 500 --timestamps
  musher logs api --severity ERROR`,
		Operations: []string{
			"list_organizations", "get_deployment_by_name", "get_deployment", "list_deployment_log_entries", "mint_deployment_logs_ticket",
		},
		Flags: func(set *pflag.FlagSet) {
			set.BoolVarP(&flags.follow, "follow", "f", false, "Stream new log lines as they arrive")
			set.StringVar(&flags.query.Stream, "stream", client.LogStreamRuntime, "Log stream to read: RUNTIME or BUILD")
			set.StringVar(&flags.query.Replica, "replica", "", "Show only lines from this replica")
			set.StringVar(&flags.query.Severity, "severity", "", "Show only lines at or above this severity")
			set.IntVarP(&flags.tail, "tail", "n", defaultLogTail, "Number of recent lines to show")
			set.BoolVar(&flags.timestamps, "timestamps", false, "Prefix each line with its timestamp")
		},
		Default: source.ProjectDeployment,
	}, func(ctx context.Context, c *kit.Call) error { return runLogs(ctx, c, flags) })
}

// logPayload is one machine-readable log line.
type logPayload struct {
	Timestamp string `json:"timestamp"`
	Severity  string `json:"severity"`
	Stream    string `json:"stream"`
	Replica   string `json:"replica"`
	Message   string `json:"message"`
}

func runLogs(ctx context.Context, c *kit.Call, flags *logsFlags) error {
	deployment, err := c.GetDeployment(ctx, c.Name)
	if err != nil {
		return err //nolint:wrapcheck // the use case says what failed
	}

	write := func(entry *client.LogEntry) { writeLogEntry(c.Out, entry, flags.timestamps) }

	entries, err := c.RecentLogs(ctx, deployment.Metadata.ID, flags.query, flags.tail)
	if err != nil {
		return err //nolint:wrapcheck // the use case says what failed
	}

	for index := range entries {
		write(&entries[index])
	}

	if !flags.follow {
		return nil
	}

	// Ctrl-C ends the tail and is not an error: it has no end of its own.
	tailCtx, _, stop := kit.WatchWithInterrupt(ctx, c.Out, "")
	defer stop()

	return c.TailLogs(tailCtx, deployment.Metadata.ID, flags.query, write) //nolint:wrapcheck // the use case says what failed
}

// writeLogEntry renders one line to stdout.
func writeLogEntry(out *output.Writer, entry *client.LogEntry, timestamps bool) {
	if out.JSON {
		_ = kit.WriteJSONLine(out, logPayload{ //nolint:errcheck // a broken stdout is reported by the shell
			Timestamp: wording.FormatTimestamp(entry.Timestamp.Time),
			Severity:  entry.Severity,
			Stream:    entry.Stream,
			Replica:   entry.ReplicaID,
			Message:   entry.Message,
		})

		return
	}

	line := entry.Message
	if timestamps && !entry.Timestamp.IsZero() {
		line = entry.Timestamp.UTC().Format(time.RFC3339) + " " + line
	}

	fmt.Fprintln(out.Out, line)
}
