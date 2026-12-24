package main

import (
	"fmt"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/platform"
)

// statusFlags holds the parsed command line for `musher deployment status`.
type statusFlags struct {
	watch      bool
	replicas   bool
	conditions bool
	timeout    time.Duration
}

// newDeploymentStatusCmd builds `musher deployment status`, and `musher status`,
// which is the same command under a shorter name.
func newDeploymentStatusCmd() *cobra.Command {
	flags := &statusFlags{}

	cmd := &cobra.Command{
		Use:   "status [name]",
		Short: "Show the state of a deployment",
		Long: `Show the phase, health, readiness and URL of a deployment.

With no name, the deployment of the project around the current directory is
used. 'musher status' is short for 'musher deployment status'.`,
		Example: `  musher status api
  musher status api --watch
  musher status api --replicas --conditions
  musher status api --json | jq -r '.url'`,
		Args: cobra.MaximumNArgs(1),
		Annotations: calls(
			"list_organizations", "get_deployment_by_name", "list_deployment_endpoints",
			"list_deployment_replicas",
		),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runStatus(cmd, args, flags)
		},
	}

	cmd.Flags().BoolVar(&flags.watch, "watch", false, "Follow the deployment until it settles")
	cmd.Flags().BoolVar(&flags.replicas, "replicas", false, "Include per-replica detail")
	cmd.Flags().BoolVar(&flags.conditions, "conditions", false, "Include the status conditions")
	cmd.Flags().DurationVar(&flags.timeout, "timeout", 15*time.Minute, "How long --watch waits before giving up")

	return cmd
}

// statusPayload is the machine-readable answer of `musher status`.
type statusPayload struct {
	ID         string              `json:"id"`
	Name       string              `json:"name"`
	URL        *string             `json:"url"`
	Phase      string              `json:"phase"`
	Health     string              `json:"health"`
	Readiness  string              `json:"readiness"`
	Reason     string              `json:"reason"`
	CreatedAt  string              `json:"createdAt"`
	UpdatedAt  string              `json:"updatedAt"`
	Conditions []conditionPayload  `json:"conditions"`
	Replicas   []replicaPayload    `json:"replicas"`
	Endpoints  []endpointPayload   `json:"endpoints"`
	Error      *deployErrorPayload `json:"error"`
}

type conditionPayload struct {
	Type    string `json:"type"`
	Status  string `json:"status"`
	Reason  string `json:"reason"`
	Message string `json:"message"`
}

type replicaPayload struct {
	Component string `json:"component"`
	Name      string `json:"name"`
	State     string `json:"state"`
	Health    string `json:"health"`
	Restarts  int    `json:"restarts"`
}

type endpointPayload struct {
	URL        string `json:"url"`
	Protocol   string `json:"protocol"`
	Port       int    `json:"containerPort"`
	Visibility string `json:"visibility"`
	State      string `json:"state"`
}

func runStatus(cmd *cobra.Command, args []string, flags *statusFlags) error {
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

	if flags.watch {
		deployment, _, err = service.WatchDeployment(
			cmd.Context(), deployment, platform.WatchOptions{Timeout: flags.timeout}, phaseNarrator{out})
		if err != nil {
			return err //nolint:wrapcheck // the use case says what failed
		}
	}

	detail, err := service.DescribeDeployment(cmd.Context(), deployment, platform.DetailOptions{Replicas: flags.replicas})
	if err != nil {
		return err //nolint:wrapcheck // the use case says what failed
	}

	return renderStatus(detail, flags, out)
}

// phaseNarrator tells a person, on stderr, what a deployment goes through.
type phaseNarrator struct{ out *output.Writer }

// PhaseChanged implements platform.Events.
func (n phaseNarrator) PhaseChanged(at time.Time, phase string) {
	n.out.Muted("%s %s", at.UTC().Format(stampLayout), phase)
}

// renderStatus writes the answer: JSON on stdout, or a human summary.
func renderStatus(detail *platform.DeploymentDetail, flags *statusFlags, out *output.Writer) error {
	payload := newStatusPayload(detail.Deployment, detail.Endpoints)
	payload.Replicas = replicaPayloads(detail.Replicas)

	if flags.conditions {
		payload.Conditions = conditionPayloads(detail.Deployment.Status.Conditions)
	}

	if out.JSON {
		return writeJSONLine(out, payload)
	}

	renderStatusHuman(out, &payload)

	return nil
}

// newStatusPayload projects a deployment onto the JSON contract.
func newStatusPayload(deployment *client.Deployment, endpoints []client.Endpoint) statusPayload {
	payload := statusPayload{
		ID:         deployment.Metadata.ID,
		Name:       deployment.Metadata.Name,
		Phase:      deployment.Status.Phase,
		Health:     deployment.Status.Health,
		Readiness:  deployment.Status.Readiness,
		Reason:     deployment.Status.Reason,
		CreatedAt:  formatTimestamp(deployment.Metadata.CreatedAt.Time),
		UpdatedAt:  formatTimestamp(deployment.Metadata.UpdatedAt.Time),
		Conditions: []conditionPayload{},
		Replicas:   []replicaPayload{},
		Endpoints:  endpointPayloads(endpoints),
	}

	if url := client.PublicURL(endpoints); url != "" {
		payload.URL = &url
	}

	if failure := deployment.Status.Error; failure != nil {
		payload.Error = &deployErrorPayload{
			Code:        failure.Code,
			Title:       failure.Title,
			Detail:      failure.Detail,
			Remediation: failure.Remediation,
			Origin:      failure.Origin,
			IsRetryable: failure.IsRetryable,
			CanRetry:    failure.IsRetryable && deployment.Status.AllowedActions.Allows(client.ActionRetry),
		}
	}

	return payload
}

func endpointPayloads(endpoints []client.Endpoint) []endpointPayload {
	rows := make([]endpointPayload, 0, len(endpoints))
	for index := range endpoints {
		endpoint := &endpoints[index]
		rows = append(rows, endpointPayload{
			URL:        endpoint.PublicURL,
			Protocol:   endpoint.Protocol,
			Port:       endpoint.ContainerPort,
			Visibility: endpoint.Visibility,
			State:      endpoint.State,
		})
	}

	return rows
}

func conditionPayloads(conditions []client.DeploymentCondition) []conditionPayload {
	rows := make([]conditionPayload, 0, len(conditions))
	for index := range conditions {
		condition := &conditions[index]
		rows = append(rows, conditionPayload{
			Type:    condition.Type,
			Status:  condition.Status,
			Reason:  condition.Reason,
			Message: condition.Message,
		})
	}

	return rows
}

// replicaPayloads flattens the replica groups.
func replicaPayloads(groups []client.ReplicaGroup) []replicaPayload {
	rows := []replicaPayload{}

	for groupIndex := range groups {
		group := &groups[groupIndex]
		for replicaIndex := range group.Replicas {
			replica := &group.Replicas[replicaIndex]
			rows = append(rows, replicaPayload{
				Component: group.Node,
				Name:      group.ReplicaName(replica),
				State:     replica.State(),
				Health:    replica.Health,
				Restarts:  replica.Restarts,
			})
		}
	}

	return rows
}

// renderStatusHuman writes the summary: the URL on stdout, everything else on
// stderr, so `musher status api` still pipes cleanly.
func renderStatusHuman(out *output.Writer, payload *statusPayload) {
	out.Muted("Name:      %s", payload.Name)
	out.Muted("Phase:     %s", orDash(payload.Phase))
	out.Muted("Health:    %s", orDash(payload.Health))
	out.Muted("Readiness: %s", orDash(payload.Readiness))

	if payload.Error != nil {
		out.Failure("%s", messageOr(payload.Error.Title, "The deployment failed"))

		if payload.Error.Remediation != "" {
			out.Info("%s", payload.Error.Remediation)
		}
	}

	renderConditionTable(out, payload.Conditions)
	renderReplicaTable(out, payload.Replicas)

	if payload.URL != nil {
		fmt.Fprintln(out.Out, *payload.URL)
	}
}

func renderConditionTable(out *output.Writer, conditions []conditionPayload) {
	if len(conditions) == 0 {
		return
	}

	writer := tabwriter.NewWriter(out.Err, 0, 0, 2, ' ', 0)

	fmt.Fprintln(writer, "\nCONDITION\tSTATUS\tREASON\tMESSAGE")

	for _, condition := range conditions {
		fmt.Fprintf(writer, "%s\t%s\t%s\t%s\n",
			condition.Type, condition.Status, orDash(condition.Reason), orDash(condition.Message))
	}

	_ = writer.Flush() //nolint:errcheck // a failed stderr flush is not actionable
}

func renderReplicaTable(out *output.Writer, replicas []replicaPayload) {
	if len(replicas) == 0 {
		return
	}

	writer := tabwriter.NewWriter(out.Err, 0, 0, 2, ' ', 0)

	fmt.Fprintln(writer, "\nREPLICA\tCOMPONENT\tSTATE\tHEALTH\tRESTARTS")

	for _, replica := range replicas {
		fmt.Fprintf(writer, "%s\t%s\t%s\t%s\t%d\n",
			orDash(replica.Name), orDash(replica.Component), orDash(replica.State),
			orDash(replica.Health), replica.Restarts)
	}

	_ = writer.Flush() //nolint:errcheck // a failed stderr flush is not actionable
}

// resolveDeploymentName takes the name from the command line, falling back to
// the project's so `musher status` works from its directory.
func resolveDeploymentName(out *output.Writer, args []string) (string, error) {
	if len(args) == 1 && strings.TrimSpace(args[0]) != "" {
		return strings.TrimSpace(args[0]), nil
	}

	name, err := deploymentNameHere(out)
	if err != nil || name != "" {
		return name, err
	}

	return "", &clierrors.CLIError{
		Message: "No deployment name",
		Hint:    "Pass a name, or run this from a project",
		Code:    clierrors.ExitUsage,
	}
}
