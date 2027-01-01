package client_test

import (
	"slices"
	"testing"

	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/platform"
)

// TestWatchedStatesMatchThePublicContract holds what a watch branches on to the
// released platform-api. platform.PhaseDegraded is not here: only platform-api 30
// and earlier have it.
func TestWatchedStatesMatchThePublicContract(t *testing.T) {
	t.Parallel()

	for name, used := range map[string][]string{
		"DeploymentPhase": {
			platform.PhaseDraft, platform.PhaseProvisioning, platform.PhaseActive, platform.PhaseFailed,
			platform.PhaseSuspended, platform.PhaseDeleted,
		},
		"DeploymentStatusResponse.readiness": {
			platform.ReadinessReady, platform.ReadinessNotReady, platform.ReadinessUnknown,
		},
		"HostedAgentResponse.phase": {
			client.HostedRunning, client.HostedStopped, client.HostedFailed, client.HostedRetired,
		},
	} {
		known := client.ContractValues(t, name)

		for _, value := range used {
			if !slices.Contains(known, value) {
				t.Errorf("%s has no %s: it has %v", name, value, known)
			}
		}
	}
}
