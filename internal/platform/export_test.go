package platform

import (
	"time"

	"github.com/musher-dev/musher-cli/internal/client"
)

// JudgeTwice judges the same state of a rollout at once and again after a while,
// for a change that must replace the replicas in old.
func JudgeTwice(
	status *client.DeploymentStatus, rollout *client.Rollout, old map[string]bool, after time.Duration,
) (first, later Outcome) {
	started := time.Now()
	watch := &rolloutWatch{events: NopRolloutEvents{}, settle: DefaultSettleOptions(), started: started}
	state := (&replacement{old: old}).stateOf(rollout)
	deployment := &client.Deployment{Status: *status}

	watch.judge(deployment, state, started)
	first = watch.outcome

	watch.judge(deployment, state, started.Add(after))

	return first, watch.outcome
}
