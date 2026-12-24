package platform

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// OperateAPI changes what a deployment runs, and reads its history.
type OperateAPI interface {
	GetRollout(ctx context.Context, deploymentID string) (*client.Rollout, error)
	RollNodes(ctx context.Context, deploymentID, action, reason string, nodes []string) (*client.Deployment, error)
	ResumeDeployment(ctx context.Context, deploymentID string) (*client.Deployment, error)
	DeleteDeployment(ctx context.Context, deploymentID, reason string, force bool) (*client.Deployment, error)
	UpdateDeployment(ctx context.Context, deploymentID string, input client.DeploymentUpdateInput) (*client.Deployment, error)
	EditParameters(ctx context.Context, deploymentID string, input client.EditParametersInput) error
	RollbackDeployment(ctx context.Context, deploymentID, reason, recordID string) (*client.Deployment, error)
	ListReleases(ctx context.Context, deploymentID string, limit int, cursor string) (*client.Page[client.Release], error)
	FilterActivity(ctx context.Context, deploymentID string, filter client.ActivityFilter, limit int, cursor string) (*client.Page[client.Activity], error)
	GetMetrics(ctx context.Context, deploymentID string, wanted client.MetricsQuery) (*client.Metrics, error)
	GetDeployForm(ctx context.Context, blueprintID string, revision int) (*client.DeployForm, error)
	GetIdleStop(ctx context.Context, deploymentID string) (*client.IdleStop, error)
	SetIdleStop(ctx context.Context, deploymentID string, input client.IdleStopInput) (*client.IdleStop, error)
}

// defaultReason is what the timeline says when a person gives no reason. The API
// requires one for some actions.
const defaultReason = "Asked for with the musher CLI"

func reasonOr(reason string) string { return messageOr(reason, defaultReason) }

// ChangeInput is what every change of a deployment takes.
type ChangeInput struct {
	WaitOptions

	// Reason goes into the deployment's timeline. Empty takes a default.
	Reason string
}

// FindDeployment finds the deployment to act on, by its name or ID, and names
// where it is.
func (s *Service) FindDeployment(ctx context.Context, wanted string) (*DeploymentTarget, error) {
	deployment, err := s.GetDeployment(ctx, wanted)
	if err != nil {
		return nil, err
	}

	organization, err := s.Organization(ctx)
	if err != nil {
		return nil, err
	}

	return &DeploymentTarget{
		Deployment:   deployment,
		Organization: organization.Label(),
		Environment:  s.environmentNames(ctx, organization.ID)[deployment.Spec.EnvironmentID],
	}, nil
}

// CheckAllowed refuses an action the platform says it would refuse now, so that
// nobody confirms something that cannot happen. hint says what to do instead.
func (t *DeploymentTarget) CheckAllowed(action, hint string) error {
	for _, known := range t.Deployment.Status.AllowedActions {
		if !strings.EqualFold(known.Action, action) || known.IsAllowed {
			continue
		}

		return t.refuse("Cannot "+action+" "+t.Name()+" ("+t.Where()+"): "+
			messageOr(known.Reason, "it is "+t.Phase()), hint)
	}

	return nil
}

func (t *DeploymentTarget) refuse(message, hint string) error {
	return &clierrors.CLIError{Message: message, Hint: hint, Code: clierrors.ExitConflict}
}

// checkRuns refuses to restart a deployment that does not run. The platform
// would accept, and nothing would start.
func (t *DeploymentTarget) checkRuns(action string) error {
	name := t.Name()

	switch t.Phase() {
	case PhaseSuspended:
		return t.refuse("Cannot "+action+" "+name+": it is suspended", "Start it with 'musher deployment resume "+name+"'")
	case PhaseFailed:
		return t.refuse("Cannot "+action+" "+name+": it failed to start", "Start it again with 'musher deployment retry "+name+"'")
	case PhaseDraft:
		return t.refuse("Cannot "+action+" "+name+": it is not running yet", "See how far it is with 'musher status "+name+"'")
	default:
		return nil
	}
}

// finish waits for a change the platform accepted, unless nobody wants to.
func (s *Service) finish(
	ctx context.Context, target *DeploymentTarget, wanted *replacement, input ChangeInput, events RolloutEvents,
) (*DeploymentChange, error) {
	outcome := OutcomePending

	if !input.Detach {
		events.Accepted(target, wanted.nodes)

		if err := s.follow(ctx, target, wanted, input.WaitOptions, events); err != nil {
			return nil, err
		}

		outcome = OutcomeSucceeded
	}

	change := changeOf(target, outcome)
	change.Nodes = wanted.nodes

	return change, nil
}

// RollDeployment restarts (client.ActionRestart) or redeploys
// (client.ActionRedeploy) a deployment, or only the named nodes.
func (s *Service) RollDeployment(
	ctx context.Context, target *DeploymentTarget, action string, nodes []string, input ChangeInput, events RolloutEvents,
) (*DeploymentChange, error) {
	if err := target.checkRuns(action); err != nil {
		return nil, err
	}

	old, err := s.replicaIDs(ctx, target.ID())
	if err != nil {
		return nil, err
	}

	if len(nodes) == 0 {
		nodes = nil
	}

	deployment, err := s.api.RollNodes(ctx, target.ID(), action, reasonOr(input.Reason), nodes)
	if err != nil {
		return nil, Failure("Could not "+action+" "+target.Name(), err)
	}

	target.Deployment = deployment

	return s.finish(ctx, target, &replacement{old: old, nodes: nodes}, input, events)
}

// StartDeployment resumes a suspended deployment (client.ActionResume), or tries
// a failed one again (client.ActionRetry).
func (s *Service) StartDeployment(
	ctx context.Context, target *DeploymentTarget, action string, input ChangeInput, events RolloutEvents,
) (*DeploymentChange, error) {
	var (
		deployment *client.Deployment
		err        error
	)

	if action == client.ActionResume {
		deployment, err = s.api.ResumeDeployment(ctx, target.ID())
	} else {
		deployment, err = s.api.DeploymentAction(ctx, target.ID(), action, reasonOr(input.Reason))
	}

	if err != nil {
		return nil, Failure("Could not "+action+" "+target.Name(), err)
	}

	target.Deployment = deployment

	return s.finish(ctx, target, &replacement{}, input, events)
}

// SuspendDeployment stops a deployment and keeps its data. It is done when the
// platform answers.
func (s *Service) SuspendDeployment(ctx context.Context, target *DeploymentTarget, reason string) (*DeploymentChange, error) {
	return s.end(target, "suspend", func() (*client.Deployment, error) {
		return s.api.DeploymentAction(ctx, target.ID(), client.ActionSuspend, reasonOr(reason))
	})
}

// CancelDeployment gives up a deployment that never ran. Like deleting one, it
// destroys what was made for it.
func (s *Service) CancelDeployment(ctx context.Context, target *DeploymentTarget, reason string) (*DeploymentChange, error) {
	return s.end(target, "cancel", func() (*client.Deployment, error) {
		return s.api.DeploymentAction(ctx, target.ID(), client.ActionCancel, reasonOr(reason))
	})
}

// DeleteDeployment deletes a deployment, its volumes and their data. force does so
// even while another deployment imports from it.
func (s *Service) DeleteDeployment(
	ctx context.Context, target *DeploymentTarget, reason string, force bool,
) (*DeploymentChange, error) {
	change, err := s.end(target, "delete", func() (*client.Deployment, error) {
		return s.api.DeleteDeployment(ctx, target.ID(), reasonOr(reason), force)
	})

	var cliErr *clierrors.CLIError
	if !force && clierrors.As(err, &cliErr) && cliErr.Code == clierrors.ExitConflict {
		return nil, cliErr.WithHint("If another deployment imports from it, --force deletes it anyway")
	}

	return change, err
}

func (s *Service) end(
	target *DeploymentTarget, verb string, send func() (*client.Deployment, error),
) (*DeploymentChange, error) {
	deployment, err := send()
	if err != nil {
		return nil, Failure("Could not "+verb+" "+target.Name(), err)
	}

	target.Deployment = deployment

	return changeOf(target, OutcomeSucceeded), nil
}

// UpdateDeploymentInput changes one thing about a deployment: its revision and
// what it pins, or its parameters.
type UpdateDeploymentInput struct {
	ChangeInput

	// Revision is the blueprint revision to run. 0 keeps the current one.
	Revision int
	// Refresh are the client.Refresh scopes to look up again.
	Refresh []string
	// Set and Clear change parameters, and leave the others as they are.
	Set   map[string]any
	Clear []string
}

// UpdateDeployment changes what a deployment runs, and restarts what the change
// touches.
func (s *Service) UpdateDeployment(
	ctx context.Context, target *DeploymentTarget, input *UpdateDeploymentInput, events RolloutEvents,
) (*DeploymentChange, error) {
	return s.release(ctx, target, input.ChangeInput, events, func() error {
		if len(input.Set)+len(input.Clear) > 0 {
			err := s.api.EditParameters(ctx, target.ID(), client.EditParametersInput{Set: input.Set, Clear: input.Clear})

			return personOnly("Could not change the parameters of "+target.Name(), err)
		}

		_, err := s.api.UpdateDeployment(ctx, target.ID(), client.DeploymentUpdateInput{
			Revision: input.Revision, Refresh: input.Refresh,
		})
		if err != nil {
			return Failure("Could not update "+target.Name(), err)
		}

		return nil
	})
}

// DeployForm reads the parameters of the blueprint a deployment runs.
func (s *Service) DeployForm(ctx context.Context, target *DeploymentTarget) (*client.DeployForm, error) {
	spec := &target.Deployment.Spec

	form, err := s.api.GetDeployForm(ctx, spec.BlueprintID, spec.BlueprintVersion)
	if err != nil {
		return nil, Failure("Could not read the parameters "+target.Name()+" takes", err)
	}

	return form, nil
}

// personOnly is the failure of a route that only a person's own sign-in may call.
func personOnly(message string, err error) error {
	if err == nil {
		return nil
	}

	failure := Failure(message, err)

	var cliErr *clierrors.CLIError
	if client.ProblemOf(err).Slug() == client.SlugUserSessionRequired && clierrors.As(failure, &cliErr) {
		return cliErr.WithHint("An API key cannot do this. Sign in as yourself with 'musher auth login'")
	}

	return failure
}

// release makes a change that puts a new release in force, and waits for it. The
// platform restarts only the nodes whose configuration the release changes, and
// says on the timeline which those are.
func (s *Service) release(
	ctx context.Context, target *DeploymentTarget, input ChangeInput, events RolloutEvents, send func() error,
) (*DeploymentChange, error) {
	before, err := s.lastRelease(ctx, target.ID())
	if err != nil {
		return nil, err
	}

	old, err := s.replicaIDs(ctx, target.ID())
	if err != nil {
		return nil, err
	}

	if sendErr := send(); sendErr != nil {
		return nil, sendErr
	}

	started := time.Now()

	applied, err := s.appliedSince(ctx, target, before, input, events)
	if err != nil {
		return nil, err
	}

	if applied == nil {
		change := changeOf(target, OutcomeSucceeded)
		if building(target.Deployment) {
			change.Outcome = OutcomePending.String()
		} else {
			change.Unchanged = true
		}

		return change, nil
	}

	nodes, all := applied.RolledNodes()
	if all {
		nodes = nil
	}

	var change *DeploymentChange

	if !runs(target.Phase()) || (!all && len(nodes) == 0) {
		// Nothing runs that the change could restart, so it is done as it is.
		change = changeOf(target, OutcomeSucceeded)
		change.Nodes = []string{}
	} else {
		input.Timeout = left(input.Timeout, time.Since(started))

		change, err = s.finish(ctx, target, &replacement{old: old, nodes: nodes}, input, events)
		if err != nil {
			return nil, err
		}
	}

	if generation, ok := applied.Payload["generation"].(float64); ok {
		number := int(generation)
		change.Release = &number
	}

	return change, nil
}

// left is what remains of a timeout, and 0 stays the default.
func left(timeout, spent time.Duration) time.Duration {
	if timeout <= 0 {
		return timeout
	}

	return max(timeout-spent, time.Nanosecond)
}

// lastRelease is the newest release on the timeline, or nil.
func (s *Service) lastRelease(ctx context.Context, deploymentID string) (*client.Activity, error) {
	page, err := s.api.FilterActivity(ctx, deploymentID, client.ActivityFilter{EventKind: client.ActivityReleaseApplied}, 1, "")
	if err != nil {
		return nil, Failure("Could not read the deployment's releases", err)
	}

	if len(page.Data) == 0 {
		return nil, nil //nolint:nilnil // a deployment that never ran has none
	}

	return &page.Data[0], nil
}

func building(deployment *client.Deployment) bool {
	sources := deployment.Status.Sources

	return sources != nil && sources.State == client.SourcesResolving
}

// appliedSince is the release a change made, or nil when it made none. A
// deployment built from git sources gets its release when they are built.
func (s *Service) appliedSince(
	ctx context.Context, target *DeploymentTarget, before *client.Activity, input ChangeInput, events RolloutEvents,
) (*client.Activity, error) {
	settle := DefaultSettleOptions()
	if input.Timeout > 0 {
		settle.Timeout = input.Timeout
	}

	interval := input.Interval
	if interval <= 0 {
		interval = watchInterval
	}

	watch := &rolloutWatch{settle: settle, started: time.Now(), outcome: OutcomeTimedOut}

	for first := true; ; first = false {
		deployment, err := s.api.GetDeployment(ctx, target.ID())
		if err != nil {
			return nil, Failure(readDeploymentFailed, err)
		}

		target.Deployment = deployment

		release, err := s.lastRelease(ctx, target.ID())
		if err != nil {
			return nil, err
		}

		switch {
		case release != nil && (before == nil || release.ID != before.ID):
			return release, nil
		case !building(deployment) && !first && deployment.Status.Sources != nil &&
			deployment.Status.Sources.State == client.SourcesFailed:
			return nil, rolloutFailed(target, "A git source could not be fetched or built")
		case !building(deployment), input.Detach:
			return nil, nil //nolint:nilnil // the change made no release, or not yet
		case first:
			events.NodeChanged(time.Now(), "", "Building the git sources")
		case time.Since(watch.started) >= settle.Timeout:
			return nil, watch.verdict(target)
		}

		if !wait(ctx, interval) {
			return nil, Failure("Stopped waiting for "+target.Name(), ctx.Err())
		}
	}
}

// ListReleases lists a deployment's releases, newest first.
func (s *Service) ListReleases(
	ctx context.Context, target *DeploymentTarget, input PageInput,
) (*client.Page[client.Release], error) {
	page, err := client.Collect(ctx, input.Limit, input.Cursor,
		func(ctx context.Context, limit int, cursor string) (*client.Page[client.Release], error) {
			return s.api.ListReleases(ctx, target.ID(), limit, cursor)
		})
	if err != nil {
		return nil, Failure("Could not list the releases of "+target.Name(), err)
	}

	return page, nil
}

// FindRollbackRelease chooses the release to go back to: the one asked for by its
// number or ID, or the newest that ran something else and was not itself rolled
// back.
func (s *Service) FindRollbackRelease(
	ctx context.Context, target *DeploymentTarget, wanted string,
) (*client.Release, error) {
	releases, err := s.ListReleases(ctx, target, PageInput{})
	if err != nil {
		return nil, err
	}

	hint := "See them with 'musher deployment release list --deployment " + target.Name() + "'"
	current := slices.IndexFunc(releases.Data, func(release client.Release) bool { return release.IsCurrent })

	for index := range releases.Data {
		release := &releases.Data[index]

		if wanted != "" {
			if !strings.EqualFold(release.ID, wanted) && strconv.Itoa(release.Generation) != wanted {
				continue
			}

			if !release.IsRollbackEligible {
				return nil, target.refuse("Release "+strconv.Itoa(release.Generation)+" is the one "+
					target.Name()+" runs, or can no longer be restored", hint)
			}

			return release, nil
		}

		sameAsNow := current >= 0 && release.RecordID == releases.Data[current].RecordID
		if release.IsRollbackEligible && !release.IsCurrent && !sameAsNow && release.Status != client.ReleaseRolledBack {
			return release, nil
		}
	}

	if wanted != "" {
		return nil, &clierrors.CLIError{
			Message: target.Name() + " has no release " + wanted, Hint: hint, Code: clierrors.ExitNotFound,
		}
	}

	return nil, target.refuse(target.Name()+" has no earlier release to go back to",
		"Choose one yourself with --release. "+hint)
}

// RollbackDeployment puts an earlier release in force again, as a new release.
func (s *Service) RollbackDeployment(
	ctx context.Context, target *DeploymentTarget, to *client.Release, input ChangeInput, events RolloutEvents,
) (*DeploymentChange, error) {
	return s.release(ctx, target, input, events, func() error {
		if _, err := s.api.RollbackDeployment(ctx, target.ID(), reasonOr(input.Reason), to.RecordID); err != nil {
			return Failure("Could not roll back "+target.Name(), err)
		}

		return nil
	})
}

// ListActivityInput selects a deployment's timeline entries.
type ListActivityInput struct {
	PageInput

	// Node keeps the entries about one node.
	Node string
}

// ListActivity lists what happened to a deployment, newest first.
func (s *Service) ListActivity(
	ctx context.Context, target *DeploymentTarget, input ListActivityInput,
) (*client.Page[client.Activity], error) {
	page, err := client.Collect(ctx, input.Limit, input.Cursor,
		func(ctx context.Context, limit int, cursor string) (*client.Page[client.Activity], error) {
			return s.api.FilterActivity(ctx, target.ID(), client.ActivityFilter{Node: input.Node}, limit, cursor)
		})
	if err != nil {
		return nil, Failure("Could not read the activity of "+target.Name(), err)
	}

	return page, nil
}

const (
	// maxMetricPoints is the most points the platform gives in one series.
	maxMetricPoints = 1440
	// metricStep is the least time between two points that is asked for.
	metricStep = time.Minute
)

// MaxMetricsWindow is the longest time metrics can be read for.
const MaxMetricsWindow = 30 * 24 * time.Hour

// GetMetrics reads the metrics of the last since, as finely as the platform gives
// them. An empty node reads all of them.
func (s *Service) GetMetrics(
	ctx context.Context, target *DeploymentTarget, since time.Duration, node string,
) (*client.Metrics, error) {
	step := metricStep
	for since/step >= maxMetricPoints {
		step += metricStep
	}

	now := time.Now().UTC().Truncate(time.Second)

	metrics, err := s.api.GetMetrics(ctx, target.ID(), client.MetricsQuery{
		From: now.Add(-since), To: now, Step: step, Node: node,
	})

	switch {
	case err == nil:
		return metrics, nil
	case node != "" && IsNotFound(err):
		return nil, &clierrors.CLIError{
			Message: target.Name() + " never ran a node named " + node,
			Hint:    "See its nodes with 'musher replica list --deployment " + target.Name() + "'",
			Code:    clierrors.ExitNotFound,
		}
	default:
		return nil, Failure("Could not read the metrics of "+target.Name(), err)
	}
}

// SetIdleStop changes whether a deployment stops when nobody uses it. It restarts
// nothing.
func (s *Service) SetIdleStop(
	ctx context.Context, target *DeploymentTarget, input client.IdleStopInput,
) (*DeploymentChange, error) {
	idle, err := s.api.SetIdleStop(ctx, target.ID(), input)
	if err != nil {
		return nil, Failure("Could not change when "+target.Name()+" stops", err)
	}

	change := changeOf(target, OutcomeSucceeded)
	change.Nodes = []string{}
	change.IdleStop = idle

	return change, nil
}

// isID reports whether a resource was asked for by its ID.
func isID(wanted string) bool {
	_, err := uuid.Parse(wanted)

	return err == nil
}
