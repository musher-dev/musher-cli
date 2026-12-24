package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/platform"
)

func statusDeployment(phase, readiness string) *client.Deployment {
	return &client.Deployment{
		Metadata: client.DeploymentMetadata{
			ID: "dep-1", Name: "api",
			CreatedAt: client.APITime{Time: time.Now().Add(-time.Hour)},
		},
		Status: client.DeploymentStatus{Phase: phase, Readiness: readiness, Health: "HEALTHY"},
	}
}

func TestRenderStatusJSONIsOneObject(t *testing.T) {
	t.Parallel()

	deployment := statusDeployment(platform.PhaseActive, platform.ReadinessReady)
	deployment.Status.Conditions = []client.DeploymentCondition{
		{Type: "Available", Status: "True", Reason: "MinimumReplicas", Message: "ok"},
	}

	detail := &platform.DeploymentDetail{
		Deployment: deployment,
		Endpoints:  liveEndpoint(),
		Replicas: []client.ReplicaGroup{{
			Node: "api",
			Replicas: []client.Replica{{
				ActualState: "RUNNING", Health: "READY", Restarts: 1,
			}},
		}},
	}

	out, stdout, _ := testWriter(false, true)

	flags := &statusFlags{conditions: true, replicas: true}
	if err := renderStatus(detail, flags, out); err != nil {
		t.Fatalf("renderStatus() error = %v", err)
	}

	body := stdout.String()
	if strings.Count(body, "\n") != 1 {
		t.Fatalf("stdout = %q, want one line", body)
	}

	var payload map[string]any
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		t.Fatalf("stdout is not JSON: %v", err)
	}

	if payload["url"] != "https://api.acme.dev" {
		t.Errorf("url = %v", payload["url"])
	}

	conditions, ok := payload["conditions"].([]any)
	if !ok || len(conditions) != 1 {
		t.Errorf("conditions = %v", payload["conditions"])
	}

	replicas, ok := payload["replicas"].([]any)
	if !ok || len(replicas) != 1 {
		t.Errorf("replicas = %v", payload["replicas"])
	}
}

func TestRenderStatusHumanPutsOnlyTheURLOnStdout(t *testing.T) {
	t.Parallel()

	deployment := statusDeployment(platform.PhaseActive, platform.ReadinessReady)

	detail := &platform.DeploymentDetail{Deployment: deployment, Endpoints: liveEndpoint()}

	out, stdout, stderr := testWriter(true, false)

	if err := renderStatus(detail, &statusFlags{}, out); err != nil {
		t.Fatalf("renderStatus() error = %v", err)
	}

	if stdout.String() != "https://api.acme.dev\n" {
		t.Errorf("stdout = %q, want just the URL", stdout.String())
	}

	if !strings.Contains(stderr.String(), "Phase:") {
		t.Errorf("stderr = %q, want the summary", stderr.String())
	}
}

func TestRenderStatusShowsAFailure(t *testing.T) {
	t.Parallel()

	deployment := statusDeployment(platform.PhaseFailed, platform.ReadinessNotReady)
	deployment.Status.Error = &client.DeploymentError{
		Title:       "Could not pull the image",
		Remediation: "Check the registry credentials",
		IsRetryable: true,
	}
	deployment.Status.AllowedActions = client.AllowedActions{{Action: "RETRY", IsAllowed: true}}

	out, _, stderr := testWriter(true, false)

	if err := renderStatus(&platform.DeploymentDetail{Deployment: deployment}, &statusFlags{}, out); err != nil {
		t.Fatalf("renderStatus() error = %v", err)
	}

	story := stderr.String()
	for _, want := range []string{"Could not pull the image", "Check the registry credentials"} {
		if !strings.Contains(story, want) {
			t.Errorf("stderr %q missing %q", story, want)
		}
	}
}

func TestPhaseNarratorWritesToStderr(t *testing.T) {
	t.Parallel()

	out, stdout, stderr := testWriter(false, false)
	phaseNarrator{out}.PhaseChanged(time.Now(), platform.PhaseActive)

	if stdout.Len() != 0 || !strings.Contains(stderr.String(), platform.PhaseActive) {
		t.Errorf("stdout = %q, stderr = %q, want the phase on stderr", stdout.String(), stderr.String())
	}
}

func TestResolveDeploymentName(t *testing.T) {
	t.Parallel()

	name, err := resolveDeploymentName(discardWriter(), []string{"  api  "})
	if err != nil || name != "api" {
		t.Fatalf("resolveDeploymentName() = %q, %v", name, err)
	}

	if _, err := resolveDeploymentName(discardWriter(), nil); err == nil {
		t.Fatal("expected a usage error with no name and no file")
	}
}

func TestStatusCommandShape(t *testing.T) {
	t.Parallel()

	cmd := newDeploymentStatusCmd()

	if cmd.Name() != "status" {
		t.Errorf("name = %q", cmd.Name())
	}

	for _, flag := range []string{"watch", "replicas", "conditions", "timeout"} {
		if cmd.Flags().Lookup(flag) == nil {
			t.Errorf("missing flag --%s", flag)
		}
	}
}

func TestEndpointAndConditionPayloadsAreNeverNil(t *testing.T) {
	t.Parallel()

	payload := newStatusPayload(statusDeployment(platform.PhaseActive, platform.ReadinessReady), nil)

	if payload.URL != nil {
		t.Errorf("url = %v, want nil when nothing is live", payload.URL)
	}

	if payload.Conditions == nil || payload.Replicas == nil || payload.Endpoints == nil {
		t.Error("list fields must be empty arrays, never nil, so JSON consumers can iterate")
	}
}

func TestRenderStatusHumanTables(t *testing.T) {
	t.Parallel()

	deployment := statusDeployment(platform.PhaseDegraded, platform.ReadinessNotReady)
	deployment.Status.Conditions = []client.DeploymentCondition{
		{Type: "Available", Status: "False", Reason: "MinimumReplicasUnavailable"},
	}

	detail := &platform.DeploymentDetail{Deployment: deployment, Replicas: []client.ReplicaGroup{{
		Node: "api",
		Replicas: []client.Replica{
			{ActualState: "CRASH_LOOP", Health: "UNREADY", Restarts: 7},
		},
	}}}

	out, stdout, stderr := testWriter(true, false)

	flags := &statusFlags{conditions: true, replicas: true}
	if err := renderStatus(detail, flags, out); err != nil {
		t.Fatalf("renderStatus() error = %v", err)
	}

	if stdout.Len() != 0 {
		t.Errorf("stdout = %q, want nothing without a public URL", stdout.String())
	}

	story := stderr.String()
	for _, want := range []string{"CONDITION", "MinimumReplicasUnavailable", "REPLICA", "CRASH_LOOP", "api#0"} {
		if !strings.Contains(story, want) {
			t.Errorf("stderr %q missing %q", story, want)
		}
	}
}
