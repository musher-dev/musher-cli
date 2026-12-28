package home

import (
	"context"
	"errors"
	"strings"

	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/platform"
	"github.com/musher-dev/musher-cli/internal/tui"
	"github.com/musher-dev/musher-cli/internal/wording"
)

const (
	// tuiListLimit is how many deployments the TUI list reads.
	tuiListLimit = 50
	// tuiActivityLimit is how many timeline entries the detail screen reads.
	tuiActivityLimit = 10
	// tuiRedeployReason is recorded on redeploys requested from the TUI.
	tuiRedeployReason = "musher tui redeploy"
)

// tuiPlatform adapts the platform's use cases to tui.DeploymentsService and
// tui.LogsService.
type tuiPlatform struct{ service *platform.Service }

// tuiFailure maps an unauthenticated error onto the TUI's sign-in state.
func tuiFailure(err error) error {
	if errors.Is(err, client.ErrUnauthenticated) {
		return &signInRequiredError{err: err}
	}

	return err
}

// signInRequiredError is a failure the TUI renders as its sign-in state. It
// matches both tui.ErrNotAuthenticated and the underlying cause.
type signInRequiredError struct{ err error }

func (e *signInRequiredError) Error() string { return e.err.Error() }

func (e *signInRequiredError) Unwrap() []error { return []error{tui.ErrNotAuthenticated, e.err} }

// ListDeployments implements tui.DeploymentsService.
func (p *tuiPlatform) ListDeployments(ctx context.Context) ([]tui.DeploymentSummary, error) {
	page, err := p.service.ListDeployments(ctx, platform.ListDeploymentsInput{
		Limit: tuiListLimit,
	})
	if err != nil {
		return nil, tuiFailure(err)
	}

	rows := make([]tui.DeploymentSummary, 0, len(page.Data))
	for index := range page.Data {
		rows = append(rows, tuiSummary(&page.Data[index]))
	}

	return rows, nil
}

// tuiSummary projects a deployment onto a list row.
func tuiSummary(deployment *platform.DeploymentSummary) tui.DeploymentSummary {
	return tui.DeploymentSummary{
		ID:          deployment.ID,
		Name:        deployment.Name,
		Phase:       deployment.Phase,
		Health:      deployment.Health,
		Readiness:   deployment.Readiness,
		Environment: deployment.Environment,
		UpdatedAt:   deployment.UpdatedAt,
	}
}

// GetDeployment implements tui.DeploymentsService.
func (p *tuiPlatform) GetDeployment(ctx context.Context, deploymentID string) (*tui.DeploymentDetail, error) {
	deployment, err := p.service.GetDeploymentByID(ctx, deploymentID)
	if err != nil {
		return nil, tuiFailure(err)
	}

	detail, err := p.service.DescribeDeployment(ctx, deployment,
		platform.DetailOptions{Environment: true, Replicas: true, Activity: tuiActivityLimit})
	if err != nil {
		return nil, tuiFailure(err)
	}

	summary := tuiSummary(&detail.Summary)
	summary.URL = client.PublicURL(detail.Endpoints)

	return &tui.DeploymentDetail{
		Summary:         summary,
		Reason:          deployment.Status.Reason,
		Conditions:      deployment.Status.Conditions,
		Error:           deployment.Status.Error,
		Replicas:        detail.Replicas,
		Endpoints:       detail.Endpoints,
		Activity:        detail.Activity,
		RedeployBlocked: redeployBlocked(deployment.Status.AllowedActions),
	}, nil
}

// redeployBlocked returns the server's reason a redeploy is refused, or "".
// An empty permission set means the server did not say, so it is allowed.
func redeployBlocked(actions client.AllowedActions) string {
	for _, entry := range actions {
		if !strings.EqualFold(entry.Action, client.ActionRedeploy) || entry.IsAllowed {
			continue
		}

		return wording.MessageOr(entry.Reason, "the platform does not allow it right now")
	}

	return ""
}

// Redeploy implements tui.DeploymentsService with `deploy --force` semantics
// for a digest-pinned image: replay what the deployment already records.
func (p *tuiPlatform) Redeploy(ctx context.Context, deploymentID string) error {
	return tuiFailure(p.service.RedeployDeployment(ctx, deploymentID, tuiRedeployReason))
}

// RecentLogs implements tui.LogsService.
func (p *tuiPlatform) RecentLogs(ctx context.Context, deploymentID, logStream string, limit int) ([]client.LogEntry, error) {
	entries, err := p.service.RecentLogs(ctx, deploymentID, platform.LogQuery{Stream: logStream}, limit)

	return entries, tuiFailure(err)
}

// TailLogs implements tui.LogsService.
func (p *tuiPlatform) TailLogs(ctx context.Context, deploymentID, logStream string, sink func(client.LogEntry)) error {
	return tuiFailure(p.service.TailLogs(ctx, deploymentID, platform.LogQuery{Stream: logStream},
		func(entry *client.LogEntry) { sink(*entry) }))
}
