package main

import (
	"strings"

	"github.com/spf13/cobra"
)

// annotationOperations names the public API operations a command calls, by
// operationId and separated by spaces. Every command that runs carries it, empty
// when it calls none, and command_policy_test.go checks it against
// contracts/cli/coverage.json.
const annotationOperations = "musher.dev/operations"

// calls is the annotation of a command that calls these operations itself. The
// renewal of an expired sign-in is the client's and is not listed.
func calls(operations ...string) map[string]string {
	return map[string]string{annotationOperations: strings.Join(operations, " ")}
}

func newDeploymentCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "deployment",
		Short: "See and operate the apps you run",
		Long: `List your deployments, see how one does, and change what it does.

A deployment is an app running on Musher. Create one, or deploy a new version of
it, with 'musher deploy'. A command that is given no name takes the deployment of
the project here.`,
		Args: groupArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}

	cmd.AddCommand(
		newDeploymentListCmd(), newDeploymentGetCmd(), newDeploymentStatusCmd(), newDeploymentLogsCmd(),
		newDeploymentMetricsCmd(), newDeploymentActivityCmd(),
		newDeploymentUpdateCmd(), newDeploymentRestartCmd(), newDeploymentRedeployCmd(), newDeploymentRollbackCmd(),
		newDeploymentSuspendCmd(), newDeploymentResumeCmd(), newDeploymentRetryCmd(), newDeploymentCancelCmd(),
		newDeploymentDeleteCmd(), newDeploymentReleaseCmd(), newDeploymentCredentialCmd(),
	)

	return cmd
}
