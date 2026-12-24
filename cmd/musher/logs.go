package main

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/platform"
)

// defaultLogTail is how many lines a bare `musher logs` shows.
const defaultLogTail = 100

// logsFlags holds the parsed command line for `musher deployment logs`.
type logsFlags struct {
	follow     bool
	timestamps bool
	logStream  string
	replica    string
	severity   string
	tail       int
}

// newDeploymentLogsCmd builds `musher deployment logs`, and `musher logs`, which
// is the same command under a shorter name.
func newDeploymentLogsCmd() *cobra.Command {
	flags := &logsFlags{}

	cmd := &cobra.Command{
		Use:   "logs [name]",
		Short: "Read a deployment's logs",
		Long: `Print recent log lines for a deployment, or follow them live.

With no name, the deployment of the project around the current directory is
used. 'musher logs' is short for 'musher deployment logs'.

Log lines are the answer, so they go to stdout; everything else goes to
stderr.`,
		Example: `  musher logs api
  musher logs api --follow
  musher logs api -n 500 --timestamps
  musher logs api --severity ERROR`,
		Args: cobra.MaximumNArgs(1),
		Annotations: calls(
			"list_organizations", "get_deployment_by_name", "list_deployment_log_entries",
			"mint_deployment_logs_ticket",
		),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runLogs(cmd, args, flags)
		},
	}

	cmd.Flags().BoolVarP(&flags.follow, "follow", "f", false, "Stream new log lines as they arrive")
	cmd.Flags().StringVar(&flags.logStream, "stream", client.LogStreamRuntime, "Log stream to read: RUNTIME or BUILD")
	cmd.Flags().StringVar(&flags.replica, "replica", "", "Show only lines from this replica")
	cmd.Flags().StringVar(&flags.severity, "severity", "", "Show only lines at or above this severity")
	cmd.Flags().IntVarP(&flags.tail, "tail", "n", defaultLogTail, "Number of recent lines to show")
	cmd.Flags().BoolVar(&flags.timestamps, "timestamps", false, "Prefix each line with its timestamp")

	return cmd
}

// logPayload is one machine-readable log line.
type logPayload struct {
	Timestamp string `json:"timestamp"`
	Severity  string `json:"severity"`
	Stream    string `json:"stream"`
	Replica   string `json:"replica"`
	Message   string `json:"message"`
}

func runLogs(cmd *cobra.Command, args []string, flags *logsFlags) error {
	out := output.FromContext(cmd.Context())

	name, err := resolveDeploymentName(out, args)
	if err != nil {
		return err
	}

	service, err := platformService(cmd.Context())
	if err != nil {
		return err
	}

	deployment, err := service.GetDeployment(cmd.Context(), name)
	if err != nil {
		return err //nolint:wrapcheck // the use case says what failed
	}

	query := platform.LogQuery{Stream: flags.logStream, Replica: flags.replica, Severity: flags.severity}

	entries, err := service.RecentLogs(cmd.Context(), deployment.Metadata.ID, query, flags.tail)
	if err != nil {
		return err //nolint:wrapcheck // the use case says what failed
	}

	for index := range entries {
		writeLogEntry(out, &entries[index], flags.timestamps)
	}

	if !flags.follow {
		return nil
	}

	// Ctrl-C ends the tail and is not an error: it has no end of its own.
	tailCtx, _, stop := watchWithInterrupt(cmd.Context(), out, "")
	defer stop()

	//nolint:wrapcheck // the use case says what failed
	return service.TailLogs(tailCtx, deployment.Metadata.ID, query, func(entry *client.LogEntry) {
		writeLogEntry(out, entry, flags.timestamps)
	})
}

// writeLogEntry renders one line to stdout.
func writeLogEntry(out *output.Writer, entry *client.LogEntry, timestamps bool) {
	if out.JSON {
		_ = writeJSONLine(out, logPayload{ //nolint:errcheck // a broken stdout is reported by the shell
			Timestamp: formatTimestamp(entry.Timestamp.Time),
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
