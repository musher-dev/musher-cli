package platform

import (
	"context"
	"time"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// watchInterval is how often a watch reads the deployment again. It is the first
// rung of the deploy watcher's ladder, so the two feel like one thing.
const watchInterval = 3 * time.Second

// readDeploymentFailed is the message of a deployment that could not be read.
const readDeploymentFailed = "Could not read the deployment"

// DeploymentAPI reads and acts on deployments.
type DeploymentAPI interface {
	ListDeployments(ctx context.Context, orgID string, filter client.DeploymentFilter, limit int, cursor string) (*client.Page[client.Deployment], error)
	GetDeploymentByName(ctx context.Context, orgID, name string) (*client.Deployment, error)
	GetDeployment(ctx context.Context, deploymentID string) (*client.Deployment, error)
	ListEndpoints(ctx context.Context, orgID, deploymentID string) ([]client.Endpoint, error)
	ListReplicas(ctx context.Context, deploymentID string) ([]client.ReplicaGroup, error)
	ListActivity(ctx context.Context, deploymentID string, limit int, cursor string) (*client.Page[client.Activity], error)
	DeploymentAction(ctx context.Context, deploymentID, action, reason string) (*client.Deployment, error)
}

// DeploymentSummary is a deployment as a list shows it. A value the platform did
// not send is empty.
type DeploymentSummary struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Phase       string    `json:"phase"`
	Health      string    `json:"health"`
	Readiness   string    `json:"readiness"`
	Environment string    `json:"environment"`
	CreatedAt   time.Time `json:"createdAt,omitzero"`
	// UpdatedAt is the creation when nothing has changed since.
	UpdatedAt time.Time `json:"updatedAt,omitzero"`
}

// ListDeploymentsInput selects deployments.
type ListDeploymentsInput struct {
	PageInput
	// Environment keeps the deployments of one environment, by name, slug or ID.
	// The environment of the scope does not: it is where a new deployment goes.
	Environment string
}

// ListDeployments lists the organization's deployments, newest first and without
// the deleted ones.
func (s *Service) ListDeployments(
	ctx context.Context, input ListDeploymentsInput,
) (*client.Page[DeploymentSummary], error) {
	organization, err := s.Organization(ctx)
	if err != nil {
		return nil, err
	}

	filter := client.DeploymentFilter{}

	if input.Environment != "" {
		environment, resolveErr := ResolveEnvironment(ctx, s.api, organization.ID, input.Environment)
		if resolveErr != nil {
			return nil, resolveErr
		}

		filter.EnvironmentID = environment.ID
	}

	page, err := client.Collect(ctx, input.Limit, input.Cursor,
		func(ctx context.Context, limit int, cursor string) (*client.Page[client.Deployment], error) {
			return s.api.ListDeployments(ctx, organization.ID, filter, limit, cursor)
		})
	if err != nil {
		return nil, Failure("Could not list deployments", err)
	}

	names := s.environmentNames(ctx, organization.ID)
	list := &client.Page[DeploymentSummary]{Data: make([]DeploymentSummary, 0, len(page.Data)), Meta: page.Meta}

	for index := range page.Data {
		if page.Data[index].Status.Phase != PhaseDeleted {
			list.Data = append(list.Data, summaryOf(&page.Data[index], names))
		}
	}

	return list, nil
}

func summaryOf(deployment *client.Deployment, environments map[string]string) DeploymentSummary {
	updated := deployment.Metadata.UpdatedAt.Time
	if updated.IsZero() {
		updated = deployment.Metadata.CreatedAt.Time
	}

	return DeploymentSummary{
		ID:          deployment.Metadata.ID,
		Name:        deployment.Metadata.Name,
		Phase:       deployment.Status.Phase,
		Health:      deployment.Status.Health,
		Readiness:   deployment.Status.Readiness,
		Environment: environments[deployment.Spec.EnvironmentID],
		CreatedAt:   deployment.Metadata.CreatedAt.UTC(),
		UpdatedAt:   updated.UTC(),
	}
}

// GetDeployment reads a deployment of the organization by its name or ID.
func (s *Service) GetDeployment(ctx context.Context, wanted string) (*client.Deployment, error) {
	organization, err := s.Organization(ctx)
	if err != nil {
		return nil, err
	}

	if IsID(wanted) {
		deployment, idErr := s.api.GetDeployment(ctx, wanted)
		if idErr == nil && deployment.Metadata.OrganizationID == organization.ID {
			return deployment, nil
		}

		if idErr != nil && !IsNotFound(idErr) {
			return nil, Failure(readDeploymentFailed, idErr)
		}
		// It can still be a name that reads like an ID.
	}

	// The answer to a name has the phase but not the health, readiness, conditions
	// or standing. Only the answer to an ID has those.
	deployment, err := s.api.GetDeploymentByName(ctx, organization.ID, wanted)
	if err == nil {
		deployment, err = s.api.GetDeployment(ctx, deployment.Metadata.ID)
	}

	switch {
	case err == nil:
		return deployment, nil
	case IsNotFound(err):
		return nil, &clierrors.CLIError{
			Message: "No deployment named " + wanted + " in the organization " + organization.Label(),
			Hint:    "See what exists with 'musher deployment list'",
			Code:    clierrors.ExitNotFound,
		}
	default:
		return nil, Failure(readDeploymentFailed, err)
	}
}

// GetDeploymentByID reads a deployment by its ID.
func (s *Service) GetDeploymentByID(ctx context.Context, deploymentID string) (*client.Deployment, error) {
	deployment, err := s.api.GetDeployment(ctx, deploymentID)
	if err != nil {
		return nil, Failure(readDeploymentFailed, err)
	}

	return deployment, nil
}

// DetailOptions selects what is read beside the deployment itself and its
// endpoints. Each is a request of its own.
type DetailOptions struct {
	Environment bool
	Replicas    bool
	// Activity is how many timeline entries to read.
	Activity int
}

// DeploymentDetail is a deployment and what runs it.
type DeploymentDetail struct {
	Deployment *client.Deployment
	Summary    DeploymentSummary
	Endpoints  []client.Endpoint
	Replicas   []client.ReplicaGroup
	Activity   []client.Activity
}

// DescribeDeployment reads the parts of a deployment that have routes of their
// own, best effort: a state without one of them is still worth showing.
func (s *Service) DescribeDeployment(
	ctx context.Context, deployment *client.Deployment, opts DetailOptions,
) (*DeploymentDetail, error) {
	organization, err := s.Organization(ctx)
	if err != nil {
		return nil, err
	}

	detail := &DeploymentDetail{Deployment: deployment}

	var environments map[string]string
	if opts.Environment {
		environments = s.environmentNames(ctx, organization.ID)
	}

	detail.Summary = summaryOf(deployment, environments)

	if endpoints, endpointsErr := s.api.ListEndpoints(ctx, organization.ID, detail.Summary.ID); endpointsErr == nil {
		detail.Endpoints = endpoints
	}

	if opts.Replicas {
		if groups, groupsErr := s.api.ListReplicas(ctx, detail.Summary.ID); groupsErr == nil {
			detail.Replicas = groups
		}
	}

	if opts.Activity > 0 {
		page, activityErr := s.api.ListActivity(ctx, detail.Summary.ID, opts.Activity, "")
		if activityErr == nil && page != nil {
			detail.Activity = page.Data
		}
	}

	return detail, nil
}

// WatchOptions tunes a watch.
type WatchOptions struct {
	// Timeout ends the watch. 0 takes the deploy's.
	Timeout time.Duration
	// Interval is the time between two reads. 0 takes the default.
	Interval time.Duration
}

// WatchDeployment follows a deployment until it settles, and returns how it was
// last seen and the verdict on it. Ending ctx ends the watch without an error,
// with the verdict pending.
//
// It settles with the predicate `musher deploy` uses, so the two can never
// disagree about whether a deployment is done.
func (s *Service) WatchDeployment(
	ctx context.Context, deployment *client.Deployment, opts WatchOptions, events Events,
) (*client.Deployment, Outcome, error) {
	settle := DefaultSettleOptions()
	if opts.Timeout > 0 {
		settle.Timeout = opts.Timeout
	}

	interval := opts.Interval
	if interval <= 0 {
		interval = watchInterval
	}

	started, degradedSince, previous := time.Now(), time.Time{}, ""

	for {
		now := time.Now()
		snap := SnapshotOf(deployment)
		degradedSince = TrackDegraded(degradedSince, snap, now)

		if snap.Phase != previous {
			events.PhaseChanged(now, snap.Phase)

			previous = snap.Phase
		}

		outcome := Settle(snap, started, degradedSince, now, settle)
		if outcome.Terminal() || !wait(ctx, interval) {
			return deployment, outcome, nil
		}

		next, err := s.api.GetDeployment(ctx, deployment.Metadata.ID)

		switch {
		case err == nil:
			deployment = next
		case ctx.Err() != nil:
			return deployment, OutcomePending, nil //nolint:nilerr // an interrupted watch is not a failed read
		default:
			return nil, OutcomePending, Failure(readDeploymentFailed, err)
		}
	}
}

// wait reports whether delay passed before ctx ended.
func wait(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return ctx.Err() == nil
	}
}

// RedeployDeployment rolls a deployment out again as it is recorded. reason goes
// into its timeline.
func (s *Service) RedeployDeployment(ctx context.Context, deploymentID, reason string) error {
	if _, err := s.api.RollNodes(ctx, deploymentID, client.ActionRedeploy, reason, nil); err != nil {
		return Failure("Could not redeploy", err)
	}

	return nil
}

// DeploymentInfo is what a deployment is: where it lives, what it runs and where
// it answers. How it does now is its status.
type DeploymentInfo struct {
	DeploymentSummary

	Organization string `json:"organization"`
	// URL is the public address, or null without one.
	URL               *string `json:"url"`
	BlueprintID       string  `json:"blueprintId"`
	BlueprintRevision int     `json:"blueprintRevision"`
	// IdleStop is null when it could not be read.
	IdleStop *client.IdleStop `json:"idleStop"`
}

// DescribeTarget reads what a deployment is.
func (s *Service) DescribeTarget(ctx context.Context, target *DeploymentTarget) (*DeploymentInfo, error) {
	detail, err := s.DescribeDeployment(ctx, target.Deployment, DetailOptions{})
	if err != nil {
		return nil, err
	}

	info := &DeploymentInfo{
		DeploymentSummary: detail.Summary,
		Organization:      target.Organization,
		BlueprintID:       target.Deployment.Spec.BlueprintID,
		BlueprintRevision: target.Deployment.Spec.BlueprintVersion,
	}
	info.Environment = target.Environment

	if url := client.PublicURL(detail.Endpoints); url != "" {
		info.URL = &url
	}

	// The deployment is worth showing without it.
	if idle, idleErr := s.api.GetIdleStop(ctx, target.ID()); idleErr == nil {
		info.IdleStop = idle
	}

	return info, nil
}
