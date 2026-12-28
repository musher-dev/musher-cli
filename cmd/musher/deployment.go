package main

import (
	"context"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/platform"
)

func newDeploymentCmd() *cobra.Command {
	return newNounCmd("deployment", "See and operate the apps you run",
		`List your deployments, see how one does, and change what it does.

A deployment is an app running on Musher. Create one, or deploy a new version of
it, with 'musher deploy'. A command that is given no name takes the deployment of
the project here.`,
		newDeploymentListCmd(), newDeploymentGetCmd(), newDeploymentStatusCmd(), newDeploymentLogsCmd(),
		newDeploymentMetricsCmd(), newDeploymentActivityCmd(),
		newDeploymentUpdateCmd(), newDeploymentRestartCmd(), newDeploymentRedeployCmd(), newDeploymentRollbackCmd(),
		newDeploymentSuspendCmd(), newDeploymentResumeCmd(), newDeploymentRetryCmd(), newDeploymentCancelCmd(),
		newDeploymentDeleteCmd(), newDeploymentReleaseCmd(), newDeploymentCredentialCmd(),
	)
}

func newDeploymentListCmd() *cobra.Command {
	environment := ""

	return newListCmd(&listSpec[platform.DeploymentSummary]{
		Use:   "list",
		Short: "List deployments",
		Long: `List the deployments in the active organization, newest first.

The table goes to stdout so it can be piped. With --json the answer is an object:
the deployments are in data, and meta says whether there are more.`,
		Example: `  musher deployment list
  musher deployment list --environment staging
  musher deployment list --all --json | jq -r '.data[] | select(.phase != "ACTIVE") | .name'`,
		Operations: []string{"list_organizations", "list_deployments", "list_environments"},
		Flags: func(set *pflag.FlagSet) {
			set.StringVar(&environment, "environment", "", "Only the deployments in this environment")
		},
		Things: "deployments",
		Empty:  "No deployments yet. Create one with 'musher deploy'.",
		Columns: []column[platform.DeploymentSummary]{
			{Title: "NAME", Value: func(d *platform.DeploymentSummary) string { return d.Name }},
			{Title: "PHASE", Value: func(d *platform.DeploymentSummary) string { return d.Phase }},
			{Title: "HEALTH", Value: func(d *platform.DeploymentSummary) string { return d.Health }},
			{Title: "READY", Value: func(d *platform.DeploymentSummary) string { return d.Readiness }},
			{Title: "ENVIRONMENT", Value: func(d *platform.DeploymentSummary) string { return d.Environment }},
			{Title: "AGE", Value: func(d *platform.DeploymentSummary) string { return relativeAge(d.CreatedAt, time.Now()) }},
		},
		Fetch: func(ctx context.Context, c *call, page platform.PageInput) (*client.Page[platform.DeploymentSummary], error) {
			return c.ListDeployments(ctx, platform.ListDeploymentsInput{PageInput: page, Environment: environment})
		},
	})
}
