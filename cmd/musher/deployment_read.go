package main

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/platform"
)

func newDeploymentGetCmd() *cobra.Command {
	return newGetCmd(&getSpec[*platform.DeploymentInfo]{
		Use:   "get [name]",
		Short: "Get what a deployment is and where it runs",
		Long: `Get a deployment: where it lives, what it runs, its address and when it stops by
itself. How it does right now is 'musher deployment status'.`,
		Example: `  musher deployment get api
  musher deployment get api --json | jq -r .id`,
		Operations:   also(findsDeployment, "list_deployment_endpoints", "get_deployment_idle_stop"),
		OnDeployment: true,
		Fetch: func(ctx context.Context, c *call) (*platform.DeploymentInfo, error) {
			return c.DescribeTarget(ctx, c.Target)
		},
		Text: renderDeploymentInfo,
	})
}

func renderDeploymentInfo(out *output.Writer, info *platform.DeploymentInfo) {
	url := ""
	if info.URL != nil {
		url = *info.URL
	}

	writeFields(out, [][2]string{
		{"Name", info.Name},
		{"ID", info.ID},
		{"Organization", info.Organization},
		{"Environment", info.Environment},
		{"Phase", info.Phase},
		{"URL", url},
		{"Blueprint", info.BlueprintID},
		{"Revision", strconv.Itoa(info.BlueprintRevision)},
		{"Idle stop", idleStopText(info.IdleStop)},
		{"Created", formatTimestamp(info.CreatedAt)},
		{"Updated", formatTimestamp(info.UpdatedAt)},
	})
}

// writeFields writes names and their values to stdout, one on each line.
func writeFields(out *output.Writer, fields [][2]string) {
	writer := tabwriter.NewWriter(out.Out, 0, 0, 2, ' ', 0)
	for _, field := range fields {
		fmt.Fprintf(writer, "%s:\t%s\n", field[0], orDash(field[1]))
	}

	_ = writer.Flush() //nolint:errcheck // a failed stdout flush is reported by the shell, not by us
}

func idleStopText(idle *client.IdleStop) string {
	switch {
	case idle == nil:
		return ""
	case !idle.Enabled:
		return idleStopOff
	default:
		return "after " + strconv.Itoa(idle.WindowMinutes) + " minutes with no request"
	}
}

func newDeploymentActivityCmd() *cobra.Command {
	node := ""

	return newListCmd(&listSpec[client.Activity]{
		Use:   "activity [name]",
		Short: "See what happened to a deployment and who did it",
		Long:  `List what happened to a deployment, newest first, and who or what did it.`,
		Example: `  musher deployment activity api
  musher deployment activity api --node web --limit 10`,
		Operations:   also(findsDeployment, "list_deployment_activity"),
		OnDeployment: true,
		Flags: func(set *pflag.FlagSet) {
			set.StringVar(&node, "node", "", "Only what happened to this part of the app")
		},
		Things: "entries",
		Empty:  "Nothing has happened yet.",
		Columns: []column[client.Activity]{
			{Title: "WHEN", Value: func(a *client.Activity) string { return formatTimestamp(a.OccurredAt.Time) }},
			{Title: "BY", Value: activityActor},
			{Title: "WHAT", Value: func(a *client.Activity) string { return firstLine(a.Message()) }},
		},
		Fetch: func(ctx context.Context, c *call, page platform.PageInput) (*client.Page[client.Activity], error) {
			return c.ListActivity(ctx, c.Target, platform.ListActivityInput{PageInput: page, Node: node})
		},
	})
}

// firstLine keeps a table to one line for each row.
func firstLine(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")

	return line
}

func activityActor(entry *client.Activity) string {
	if entry.Actor.Label != "" {
		return entry.Actor.Label
	}

	switch entry.Actor.Kind {
	case "", "RECONCILER", "SYSTEM", "AGENT":
		return "Musher"
	default:
		return wordOf(entry.Actor.Kind)
	}
}

// wordOf reads a value of the API, such as API_KEY, as words.
func wordOf(value string) string {
	return strings.ToLower(strings.ReplaceAll(value, "_", " "))
}

func newDeploymentReleaseCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "release",
		Short: "See the releases of a deployment",
		Long: `List the releases of a deployment.

Every deploy, update and rollback makes a release. Go back to one with 'musher
deployment rollback'.`,
		Args: groupArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}

	cmd.AddCommand(newDeploymentReleaseListCmd())

	return cmd
}

func newDeploymentReleaseListCmd() *cobra.Command {
	return newListCmd(&listSpec[client.Release]{
		Use:          "list",
		Short:        "List a deployment's releases, newest first",
		Example:      `  musher deployment release list --deployment api`,
		Operations:   also(findsDeployment, "list_deployment_releases"),
		OfDeployment: true,
		OnDeployment: true,
		Things:       "releases",
		Empty:        "No releases yet.",
		Columns: []column[client.Release]{
			{Title: "RELEASE", Value: func(r *client.Release) string { return strconv.Itoa(r.Generation) }},
			{Title: "STATE", Value: releaseState},
			{Title: "REVISION", Value: func(r *client.Release) string {
				if r.BlueprintVersion == nil {
					return ""
				}

				return strconv.Itoa(*r.BlueprintVersion)
			}},
			{Title: "MADE BY", Value: func(r *client.Release) string { return releaseTrigger(r.TriggerKind) }},
			{Title: "AGE", Value: func(r *client.Release) string { return relativeAge(r.AppliedAt.Time, time.Now()) }},
			{Title: "REASON", Value: func(r *client.Release) string { return firstLine(r.Reason) }},
		},
		Fetch: func(ctx context.Context, c *call, page platform.PageInput) (*client.Page[client.Release], error) {
			return c.ListReleases(ctx, c.Target, page)
		},
	})
}

func releaseState(release *client.Release) string {
	if release.IsCurrent {
		return "current"
	}

	return wordOf(release.Status)
}

func releaseTrigger(kind string) string {
	switch kind {
	case "initial":
		return "first deploy"
	case "spec_update":
		return "update"
	case "config_update":
		return "credential rotation"
	default:
		return wordOf(kind)
	}
}

// defaultMetricsWindow is how far back metrics go unless --since says otherwise.
const defaultMetricsWindow = time.Hour

func newDeploymentMetricsCmd() *cobra.Command {
	var (
		since time.Duration
		node  string
	)

	return newGetCmd(&getSpec[*client.Metrics]{
		Use:   "metrics [name]",
		Short: "See what a deployment uses, over time",
		Long: `Show the CPU, memory, traffic, response times, errors and storage of a deployment.

The table has the last value of each, its average and its peak in the window. With
--json there is every point.`,
		Example: `  musher deployment metrics api
  musher deployment metrics api --since 24h --node web
  musher deployment metrics api --json | jq '.series[] | {kind, node, last: .points[-1].value}'`,
		Operations:   also(findsDeployment, "get_deployment_metrics"),
		OnDeployment: true,
		Flags: func(set *pflag.FlagSet) {
			set.DurationVar(&since, "since", defaultMetricsWindow, "How far back to go, such as 30m or 24h; 720h at most")
			set.StringVar(&node, "node", "", "Only this part of the app")
		},
		Check: func() error {
			if since < time.Minute || since > platform.MaxMetricsWindow {
				return usageFailure("--since must be between 1m and 720h", "Give a duration such as 30m or 24h")
			}

			return nil
		},
		Fetch: func(ctx context.Context, c *call) (*client.Metrics, error) {
			return c.GetMetrics(ctx, c.Target, since, node)
		},
		Text: renderMetrics,
	})
}

func renderMetrics(out *output.Writer, metrics *client.Metrics) {
	if len(metrics.Series) == 0 {
		out.Muted("No metrics between %s and %s.",
			formatTimestamp(metrics.WindowStart.Time), formatTimestamp(metrics.WindowEnd.Time))

		return
	}

	writer := tabwriter.NewWriter(out.Out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(writer, "METRIC\tOF\tLAST\tAVERAGE\tPEAK")

	for index := range metrics.Series {
		series := &metrics.Series[index]
		last, average, peak := summarize(series.Points)
		cells := []string{metricName(series.Kind), metricSubject(series)}

		for _, value := range []float64{last, average, peak} {
			if len(series.Points) == 0 {
				cells = append(cells, emptyCell)
			} else {
				cells = append(cells, metricValue(series.Unit, value))
			}
		}

		fmt.Fprintln(writer, strings.Join(cells, "\t"))
	}

	_ = writer.Flush() //nolint:errcheck // a failed stdout flush is reported by the shell, not by us

	out.Muted("From %s to %s", formatTimestamp(metrics.WindowStart.Time), formatTimestamp(metrics.WindowEnd.Time))
}

// summarize reduces a series to its last value, its average and its highest.
func summarize(points []client.MetricPoint) (last, average, peak float64) {
	for index := range points {
		value := points[index].Value
		average += value / float64(len(points))
		last = value

		if index == 0 || value > peak {
			peak = value
		}
	}

	return last, average, peak
}

func metricName(kind string) string {
	switch kind {
	case "CPU_PCT":
		return "CPU (of one core)"
	case "MEMORY_BYTES":
		return "memory"
	case "REQUESTS_PER_SECOND":
		return "requests"
	case "LATENCY_P50_MS":
		return "response time (median)"
	case "LATENCY_P95_MS":
		return "response time (95th percentile)"
	case "RESPONSES_5XX_PCT":
		return "5xx responses"
	case "VOLUME_USED_BYTES":
		return "volume used"
	default:
		return wordOf(kind)
	}
}

// metricSubject says what a series is of. A replica, endpoint or volume has only
// an ID here, of which the end tells them apart: IDs made together start alike.
func metricSubject(series *client.MetricSeries) string {
	switch {
	case series.ReplicaID != "":
		return series.Node + " " + shortID(series.ReplicaID)
	case series.EndpointID != "":
		return "endpoint " + shortID(series.EndpointID)
	case series.VolumeID != "":
		return "volume " + shortID(series.VolumeID)
	default:
		return orDash(series.Node)
	}
}

const shortIDLength = 8

func shortID(id string) string {
	if len(id) <= shortIDLength {
		return id
	}

	return "…" + id[len(id)-shortIDLength:]
}

func metricValue(unit string, value float64) string {
	switch unit {
	case client.UnitPercent:
		return strconv.FormatFloat(value, 'f', 1, 64) + "%"
	case client.UnitBytes:
		return bytesText(value)
	case client.UnitRequestsPerSecond:
		return strconv.FormatFloat(value, 'f', 2, 64) + "/s"
	case client.UnitMilliseconds:
		return strconv.FormatFloat(value, 'f', 0, 64) + " ms"
	default:
		return strconv.FormatFloat(value, 'g', -1, 64)
	}
}

func bytesText(value float64) string {
	const step = 1024

	units := []string{"B", "KiB", "MiB", "GiB", "TiB"}
	unit := 0

	for value >= step && unit < len(units)-1 {
		value /= step
		unit++
	}

	if unit == 0 {
		return strconv.FormatFloat(value, 'f', 0, 64) + " B"
	}

	return strconv.FormatFloat(value, 'f', 1, 64) + " " + units[unit]
}
