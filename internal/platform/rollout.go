package platform

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// componentTypeJob runs and ends, some on a schedule only, so nothing waits for
// its replicas.
const componentTypeJob = "JOB"

// componentTypeExternal runs nothing: it stands for something outside Musher.
const componentTypeExternal = "EXTERNAL"

// replicaFailed is the standing of a replica that will not run.
const replicaFailed = "FAILED"

// WaitOptions says whether a change that rolls out is followed to its end.
type WaitOptions struct {
	WatchOptions

	// Detach returns as soon as the platform accepts the change.
	Detach bool
}

// RolloutEvents receives the progress of a change that rolls out.
type RolloutEvents interface {
	Events
	// Accepted reports that the platform took the change, before the wait. nodes
	// are the parts of the app that restart, and none when that is all of them.
	Accepted(target *DeploymentTarget, nodes []string)
	// NodeChanged reports what a node of the rollout does now.
	NodeChanged(at time.Time, node, message string)
}

// NopRolloutEvents discards every event.
type NopRolloutEvents struct{ NopEvents }

// Accepted is a no-op.
func (NopRolloutEvents) Accepted(*DeploymentTarget, []string) {}

// NodeChanged is a no-op.
func (NopRolloutEvents) NodeChanged(time.Time, string, string) {}

// DeploymentTarget is the deployment a command acts on, and where it is.
type DeploymentTarget struct {
	Deployment   *client.Deployment
	Organization string
	Environment  string
}

// ID is the deployment's.
func (t *DeploymentTarget) ID() string { return t.Deployment.Metadata.ID }

// Name is the deployment's.
func (t *DeploymentTarget) Name() string { return t.Deployment.Metadata.Name }

// Phase is the one the deployment was last seen in.
func (t *DeploymentTarget) Phase() string { return t.Deployment.Status.Phase }

// Where names the organization and the environment, for a person.
func (t *DeploymentTarget) Where() string {
	if t.Environment == "" {
		return "organization " + t.Organization
	}

	return "organization " + t.Organization + ", environment " + t.Environment
}

// DeploymentChange is what a command did to a deployment, and how the deployment
// was last seen.
type DeploymentChange struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Organization string `json:"organization"`
	Environment  string `json:"environment"`
	// Outcome is SUCCEEDED, or PENDING when nobody waited for the end.
	Outcome   string `json:"outcome"`
	Phase     string `json:"phase"`
	Health    string `json:"health"`
	Readiness string `json:"readiness"`
	// Unchanged says that there was nothing to change.
	Unchanged bool `json:"unchanged"`
	// Release is the generation that is now in force, for a change that made one.
	Release *int `json:"release"`
	// Nodes are the parts of the app that restarted, and null for all of them.
	Nodes []string `json:"nodes"`
	// IdleStop is the new setting, for a change of it.
	IdleStop *client.IdleStop `json:"idleStop,omitempty"`
}

func changeOf(target *DeploymentTarget, outcome Outcome) *DeploymentChange {
	status := &target.Deployment.Status

	return &DeploymentChange{
		ID:           target.ID(),
		Name:         target.Name(),
		Organization: target.Organization,
		Environment:  target.Environment,
		Outcome:      outcome.String(),
		Phase:        status.Phase,
		Health:       status.Health,
		Readiness:    status.Readiness,
	}
}

// runs reports whether the deployment is in a phase in which a change restarts
// its replicas. In any other the change is only recorded.
func runs(phase string) bool {
	return phase == PhaseActive || phase == PhaseProvisioning || phase == PhaseDegraded
}

// replacement is what a change must replace before it is done.
//
// The platform accepts a change and starts it a moment later. Until then the
// deployment is as ACTIVE and READY as it was, so its status alone would call the
// change done before it began. The IDs of the replicas tell: each one that is
// restarted comes back with another.
type replacement struct {
	// old are the IDs of the replicas that must go.
	old map[string]bool
	// nodes are the ones to look at. Nil looks at all of them.
	nodes []string
}

// covers reports whether the change restarts a node.
func (r *replacement) covers(node string) bool {
	return r.nodes == nil || slices.Contains(r.nodes, node)
}

// replicaIDs are the replicas a deployment has now.
func (s *Service) replicaIDs(ctx context.Context, deploymentID string) (map[string]bool, error) {
	rollout, err := s.api.GetRollout(ctx, deploymentID)
	if err != nil {
		return nil, Failure("Could not read the deployment's replicas", err)
	}

	ids := map[string]bool{}

	for group := range rollout.Components {
		for _, replica := range rollout.Components[group].Replicas {
			if replica.ID != "" {
				ids[replica.ID] = true
			}
		}
	}

	return ids, nil
}

// rolloutState is where the replacement stands in one read.
type rolloutState struct {
	// taken is true once every replica that must go has a successor.
	taken bool
	// ready is true once those successors are ready too.
	ready bool
	// failed says why the rollout cannot go on, or is empty.
	failed string
}

// stateOf reads the state of a replacement from a rollout.
func (r *replacement) stateOf(rollout *client.Rollout) rolloutState {
	state := rolloutState{taken: true, ready: true}

	if progress := rollout.Progress; progress != nil && progress.StartOrder != nil &&
		progress.StartOrder.Completion == client.StartOrderFailed {
		state.failed = messageOr(progress.Message, "A job that other parts wait for failed")
	}

	seen := map[string]bool{}

	for index := range rollout.Components {
		group := &rollout.Components[index]
		seen[group.Node] = true

		if r.covers(group.Node) && !isJob(rollout, group.Node) {
			r.addGroup(&state, group)
		}
	}

	// A node the change adds is not listed until it is placed.
	for _, node := range rollout.Nodes {
		if slices.Contains(r.nodes, node.Node) && !seen[node.Node] && node.ComponentType != componentTypeJob {
			state.taken, state.ready = false, false
		}
	}

	return state
}

func (r *replacement) addGroup(state *rolloutState, group *client.ReplicaGroup) {
	if len(group.Replicas) < group.Desired {
		state.taken = false
	}

	if group.Ready < group.Desired {
		state.ready = false
	}

	for index := range group.Replicas {
		replica := &group.Replicas[index]

		if r.old[replica.ID] {
			state.taken = false

			continue
		}

		if replica.ID == "" {
			state.taken = false
		}

		if replica.Health == replicaFailed && state.failed == "" {
			state.failed = messageOr(replica.Message, group.ReplicaName(replica)+" does not start")
		}
	}
}

func isJob(rollout *client.Rollout, node string) bool {
	return slices.ContainsFunc(rollout.Nodes, func(known client.RolloutNode) bool {
		return known.Node == node && known.ComponentType == componentTypeJob
	})
}

func messageOr(message, otherwise string) string {
	if strings.TrimSpace(message) == "" {
		return otherwise
	}

	return message
}

// follow waits until a change has replaced what it must and the deployment has
// settled, and returns the deployment as last seen. A change that adds nothing to
// replace settles as `musher deploy` does.
//
// A failure of the new replicas counts only once it has lasted the grace a deploy
// gives. One of the old ones never does: it may be why the change was made.
func (s *Service) follow(
	ctx context.Context, target *DeploymentTarget, wanted *replacement, opts WaitOptions, events RolloutEvents,
) error {
	settle := DefaultSettleOptions()
	if opts.Timeout > 0 {
		settle.Timeout = opts.Timeout
	}

	interval := opts.Interval
	if interval <= 0 {
		interval = watchInterval
	}

	watch := &rolloutWatch{
		events: events, settle: settle, started: time.Now(), said: map[string]string{}, oldBuild: failedBuild(target.Deployment),
	}

	for {
		if err := s.look(ctx, target, wanted, watch); err != nil {
			return err
		}

		if watch.outcome.Terminal() {
			return watch.verdict(target)
		}

		if !wait(ctx, interval) {
			return Failure("Stopped waiting for "+target.Name(), ctx.Err())
		}
	}
}

// rolloutWatch is what a wait remembers between two reads.
type rolloutWatch struct {
	events  RolloutEvents
	settle  SettleOptions
	started time.Time
	// failingSince is when the new replicas began to fail.
	failingSince time.Time
	phase        string
	said         map[string]string
	outcome      Outcome
	// oldBuild is a build of git sources that failed before the change, if one did.
	oldBuild *client.DeploymentSources
	// reason says why the rollout failed, when the replicas say it.
	reason string
}

// failedBuild is the build of a deployment's git sources, if it failed.
func failedBuild(deployment *client.Deployment) *client.DeploymentSources {
	if sources := deployment.Status.Sources; sources != nil && sources.State == client.SourcesFailed {
		return sources
	}

	return nil
}

// look reads the deployment once and judges it.
func (s *Service) look(ctx context.Context, target *DeploymentTarget, wanted *replacement, watch *rolloutWatch) error {
	deployment, err := s.api.GetDeployment(ctx, target.ID())
	if err != nil {
		return Failure(readDeploymentFailed, err)
	}

	target.Deployment = deployment
	state := rolloutState{taken: true, ready: true}

	if runs(deployment.Status.Phase) {
		rollout, rolloutErr := s.api.GetRollout(ctx, target.ID())
		if rolloutErr != nil {
			return Failure("Could not read the deployment's replicas", rolloutErr)
		}

		state = wanted.stateOf(rollout)
		watch.narrate(rollout, wanted)
	}

	watch.judge(deployment, state, time.Now())

	return nil
}

func (w *rolloutWatch) judge(deployment *client.Deployment, state rolloutState, now time.Time) {
	snap := SnapshotOf(deployment)

	if snap.Phase != w.phase {
		w.events.PhaseChanged(now, snap.Phase)
		w.phase = snap.Phase
	}

	build := failedBuild(deployment)
	if build != nil && (w.oldBuild == nil || build.ResolutionID != w.oldBuild.ResolutionID) {
		w.outcome, w.reason = OutcomeFailed, "A git source could not be fetched or built"

		return
	}

	// The status is about the old replicas until each has a successor, so a fault
	// in it says nothing about the change.
	if !state.taken || !state.ready {
		snap.Readiness = ReadinessNotReady
	}

	failing := state.failed != "" || (state.taken && snap.Degraded())

	switch {
	case !failing:
		w.failingSince = time.Time{}
	case w.failingSince.IsZero():
		w.failingSince = now
	case now.Sub(w.failingSince) >= w.settle.DegradedGrace:
		w.outcome, w.reason = OutcomeFailed, state.failed

		return
	}

	if snap.Phase == PhaseActive && !state.taken {
		snap.Standing = nil
	}

	w.outcome = Settle(snap, w.started, time.Time{}, now, w.settle)
}

// narrate reports the nodes whose stage changed since the last read.
func (w *rolloutWatch) narrate(rollout *client.Rollout, wanted *replacement) {
	for index := range rollout.Components {
		group := &rollout.Components[index]
		if group.StageMessage == "" || !wanted.covers(group.Node) || w.said[group.Node] == group.StageMessage {
			continue
		}

		w.said[group.Node] = group.StageMessage
		w.events.NodeChanged(time.Now(), group.Node, group.StageMessage)
	}
}

// verdict is the error of a rollout that ended in anything but success.
func (w *rolloutWatch) verdict(target *DeploymentTarget) error {
	name := target.Name()

	switch w.outcome {
	case OutcomeFailed:
		return rolloutFailed(target, w.reason)
	case OutcomeTimedOut:
		return &clierrors.CLIError{
			Message:   "Timed out waiting for " + name + " (" + target.Where() + "). The change goes on without this command",
			Hint:      "Follow it with 'musher status " + name + " --watch'",
			Code:      clierrors.ExitTimeout,
			ErrorCode: "ERR-DEPLOY-TIMEOUT",
		}
	case OutcomeAborted:
		return &clierrors.CLIError{
			Message:   name + " was suspended or deleted while this command waited",
			Hint:      "See who did with 'musher deployment activity " + name + "'",
			Code:      clierrors.ExitConflict,
			ErrorCode: "ERR-DEPLOY-ABORTED",
		}
	case OutcomePending, OutcomeSucceeded:
	}

	return nil
}

func rolloutFailed(target *DeploymentTarget, reason string) error {
	failure := &clierrors.CLIError{
		Message:   "The change to " + target.Name() + " (" + target.Where() + ") failed",
		Hint:      "Read why with 'musher logs " + target.Name() + "'. Go back with 'musher deployment rollback " + target.Name() + "'",
		Code:      clierrors.ExitDeployFailed,
		ErrorCode: "ERR-DEPLOY-UNKNOWN",
	}

	// A fault the platform recorded says more than the state of a replica.
	if known := target.Deployment.Status.Error; known != nil {
		failure.Message += ": " + known.Title
		failure.Hint = messageOr(known.Remediation, failure.Hint)
		failure.ErrorCode = "ERR-DEPLOY-" + messageOr(known.Code, "UNKNOWN")
		reason = messageOr(known.Detail, reason)
	}

	if reason != "" {
		failure.Cause = errors.New(reason)
	}

	return failure
}

// poll reads something until it is done or the time is over, and returns it as last
// seen.
func poll[T any](
	ctx context.Context, opts WaitOptions, done func(T) bool, read func(context.Context) (T, error),
) (T, error) {
	timeout, interval := opts.Timeout, opts.Interval
	if timeout <= 0 {
		timeout = DefaultSettleOptions().Timeout
	}

	if interval <= 0 {
		interval = watchInterval
	}

	for deadline := time.Now().Add(timeout); ; {
		now, err := read(ctx)
		if err != nil || done(now) || !time.Now().Before(deadline) {
			return now, err
		}

		if !wait(ctx, min(interval, time.Until(deadline))) {
			return now, Failure("Stopped waiting", ctx.Err())
		}
	}
}
