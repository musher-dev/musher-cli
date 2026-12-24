package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/platform"
)

// listPageSize is how many deployments one `musher deployment list` fetches. It is a
// screenful and then some; --limit raises it.
const listPageSize = 50

// emptyCell is what a table prints when the platform sent nothing.
const emptyCell = "-"

func newDeploymentListCmd() *cobra.Command {
	var (
		limit int
		all   bool
	)

	cmd := &cobra.Command{
		Use:   "list",
		Short: "List deployments",
		Long: `List the deployments in the active organization.

The table goes to stdout so it can be piped; use --json for a machine-readable
array.`,
		Example: `  musher deployment list
  musher deployment list --json | jq -r '.[] | select(.phase != "ACTIVE") | .name'`,
		Args:        noArgs,
		Annotations: calls("list_organizations", "list_deployments", "list_environments"),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runList(cmd, limit, all)
		},
	}

	cmd.Flags().IntVar(&limit, "limit", listPageSize, "Maximum number of deployments to show")
	cmd.Flags().BoolVar(&all, "all", false, "Include deployments in every environment")

	return cmd
}

// deploymentSummary is one row of `musher deployment list`.
type deploymentSummary struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Phase       string `json:"phase"`
	Health      string `json:"health"`
	Readiness   string `json:"readiness"`
	Environment string `json:"environment"`
	CreatedAt   string `json:"createdAt"`
	Age         string `json:"age"`
}

func runList(cmd *cobra.Command, limit int, all bool) error {
	out := output.FromContext(cmd.Context())

	service, err := platformService(cmd.Context())
	if err != nil {
		return err
	}

	page, err := service.ListDeployments(cmd.Context(), platform.ListDeploymentsInput{Limit: limit, IncludeDeleted: all})
	if err != nil {
		return err //nolint:wrapcheck // the use case says what failed
	}

	rows := deploymentRows(page.Data, time.Now())

	if out.JSON {
		return writeJSONLine(out, rows)
	}

	renderDeploymentTable(out, rows)

	return nil
}

// deploymentRows renders deployments as rows, with a dash for what the platform
// did not send.
func deploymentRows(deployments []platform.DeploymentSummary, now time.Time) []deploymentSummary {
	rows := make([]deploymentSummary, 0, len(deployments))

	for index := range deployments {
		deployment := &deployments[index]
		rows = append(rows, deploymentSummary{
			ID:          deployment.ID,
			Name:        deployment.Name,
			Phase:       orDash(deployment.Phase),
			Health:      orDash(deployment.Health),
			Readiness:   orDash(deployment.Readiness),
			Environment: orDash(deployment.Environment),
			CreatedAt:   formatTimestamp(deployment.CreatedAt),
			Age:         relativeAge(deployment.CreatedAt, now),
		})
	}

	return rows
}

// renderDeploymentTable writes the human table to stdout.
func renderDeploymentTable(out *output.Writer, rows []deploymentSummary) {
	if len(rows) == 0 {
		out.Muted("No deployments yet. Create one with 'musher deploy'.")

		return
	}

	writer := tabwriter.NewWriter(out.Out, 0, 0, 2, ' ', 0)

	fmt.Fprintln(writer, "NAME\tPHASE\tHEALTH\tREADY\tENVIRONMENT\tAGE")

	for index := range rows {
		row := &rows[index]
		fmt.Fprintf(writer, "%s\t%s\t%s\t%s\t%s\t%s\n",
			row.Name, row.Phase, row.Health, row.Readiness, row.Environment, row.Age)
	}

	_ = writer.Flush() //nolint:errcheck // a failed stdout flush is reported by the shell, not by us
}

// writeJSONLine writes one compact JSON value to stdout, and nothing else.
func writeJSONLine(out *output.Writer, value any) error {
	encoded, err := json.Marshal(value)
	if err != nil {
		return clierrors.Wrap(clierrors.ExitGeneral, "Failed to encode the result", err)
	}

	fmt.Fprintln(out.Out, string(encoded))

	return nil
}

// orDash renders an empty server value as a table dash.
func orDash(value string) string {
	if strings.TrimSpace(value) == "" {
		return emptyCell
	}

	return value
}

// formatTimestamp renders a timestamp as RFC 3339, or "" when unknown.
func formatTimestamp(at time.Time) string {
	if at.IsZero() {
		return ""
	}

	return at.UTC().Format(time.RFC3339)
}
