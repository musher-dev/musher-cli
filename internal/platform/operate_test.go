package platform_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/platform"
)

const (
	fleetDeployment = "0192f3a4-5b6c-7d8e-9fa0-b1c2d3e4f5a6"
	fleetReplica    = "0192f3a4-5b6c-7d8e-9fa0-000000000001"
)

// fakeFleet is one deployment that changes the way the platform does it: a
// request is accepted, and what runs changes some reads later.
type fakeFleet struct {
	platform.API

	// phases, rollouts and applied are served one entry per read, the last one
	// again and again.
	phases   []client.DeploymentStatus
	rollouts []*client.Rollout
	applied  []*client.Activity

	releases    []client.Release
	credentials []client.GeneratedCredential
	replica     *client.ReplicaRecord
	form        *client.DeployForm
	metrics     client.MetricsQuery
	filter      client.ActivityFilter
	sendErr     error
	readErr     error
	sent        []string

	phaseReads, rolloutReads, appliedReads int
}

// next serves the entries of a script one after the other.
func next[T any](script []T, reads *int) T {
	*reads++

	return script[min(*reads, len(script))-1]
}

func (f *fakeFleet) send(format string, args ...any) (*client.Deployment, error) {
	f.sent = append(f.sent, fmt.Sprintf(format, args...))
	if f.sendErr != nil {
		return nil, f.sendErr
	}

	return f.read(), nil
}

func (f *fakeFleet) read() *client.Deployment {
	return &client.Deployment{
		Metadata: client.DeploymentMetadata{ID: fleetDeployment, Name: "api", OrganizationID: "org-1"},
		Spec:     client.DeploymentSpec{EnvironmentID: "env-1", BlueprintID: "bp-1", BlueprintVersion: 3},
		Status:   f.phases[min(max(f.phaseReads, 1), len(f.phases))-1],
	}
}

func (*fakeFleet) ListOrganizations(context.Context) ([]client.Organization, error) {
	return acme(), nil
}

func (*fakeFleet) ListEnvironments(context.Context, string, string) ([]client.Environment, error) {
	return []client.Environment{{ID: "env-1", Name: "Production"}}, nil
}

func (f *fakeFleet) GetDeployment(_ context.Context, id string) (*client.Deployment, error) {
	if f.readErr != nil {
		return nil, f.readErr
	}

	if id != fleetDeployment {
		return nil, notFound()
	}

	f.phaseReads++

	return f.read(), nil
}

func (f *fakeFleet) GetDeploymentByName(_ context.Context, _, name string) (*client.Deployment, error) {
	if name != "api" {
		return nil, notFound()
	}

	return f.read(), nil
}

func (f *fakeFleet) GetRollout(context.Context, string) (*client.Rollout, error) {
	return next(f.rollouts, &f.rolloutReads), nil
}

func (f *fakeFleet) FilterActivity(
	_ context.Context, _ string, filter client.ActivityFilter, _ int, _ string,
) (*client.Page[client.Activity], error) {
	f.filter = filter
	page := &client.Page[client.Activity]{}

	if len(f.applied) > 0 {
		if entry := next(f.applied, &f.appliedReads); entry != nil {
			page.Data = append(page.Data, *entry)
		}
	}

	return page, nil
}

func (f *fakeFleet) RollNodes(_ context.Context, _, action, reason string, nodes []string) (*client.Deployment, error) {
	return f.send("%s %s %v", action, reason, nodes)
}

func (f *fakeFleet) DeploymentAction(_ context.Context, _, action, reason string) (*client.Deployment, error) {
	return f.send("%s %s", action, reason)
}

func (f *fakeFleet) ResumeDeployment(context.Context, string) (*client.Deployment, error) {
	return f.send("resume")
}

func (f *fakeFleet) DeleteDeployment(_ context.Context, _, reason string, force bool) (*client.Deployment, error) {
	return f.send("delete %s %v", reason, force)
}

func (f *fakeFleet) UpdateDeployment(
	_ context.Context, _ string, input client.DeploymentUpdateInput,
) (*client.Deployment, error) {
	return f.send("update %d %v %v", input.Revision, input.Refresh, input.Parameters)
}

func (f *fakeFleet) EditParameters(_ context.Context, _ string, input client.EditParametersInput) error {
	_, err := f.send("edit %v %v", input.Set, input.Clear)

	return err
}

func (f *fakeFleet) RollbackDeployment(_ context.Context, _, reason, recordID string) (*client.Deployment, error) {
	return f.send("rollback %s %s", reason, recordID)
}

func (f *fakeFleet) RotateCredential(_ context.Context, _, key string) (*client.Deployment, error) {
	return f.send("rotate %s", key)
}

func (f *fakeFleet) RestartReplica(_ context.Context, id, _ string) (*client.ReplicaRecord, error) {
	_, err := f.send("restart replica %s", id)

	return f.replica, err
}

func (f *fakeFleet) GetReplica(context.Context, string) (*client.ReplicaRecord, error) {
	if f.replica == nil {
		return nil, notFound()
	}

	return f.replica, nil
}

func (f *fakeFleet) ListReplicaRecords(
	_ context.Context, orgID, deploymentID string, _ int, _ string,
) (*client.Page[client.ReplicaRecord], error) {
	f.sent = append(f.sent, "replicas "+orgID+" "+deploymentID)

	return &client.Page[client.ReplicaRecord]{Data: []client.ReplicaRecord{{ID: fleetReplica}}}, nil
}

func (f *fakeFleet) ListReleases(context.Context, string, int, string) (*client.Page[client.Release], error) {
	return &client.Page[client.Release]{Data: f.releases}, nil
}

func (f *fakeFleet) ListGeneratedCredentials(context.Context, string) ([]client.GeneratedCredential, error) {
	return f.credentials, nil
}

func (f *fakeFleet) RevealCredential(_ context.Context, _, key string) (*client.RevealedCredential, error) {
	if f.sendErr != nil {
		return nil, f.sendErr
	}

	return &client.RevealedCredential{ParameterKey: key, Value: "hunter2"}, nil
}

func (f *fakeFleet) GetDeployForm(context.Context, string, int) (*client.DeployForm, error) {
	return f.form, nil
}

func (f *fakeFleet) GetMetrics(_ context.Context, _ string, query client.MetricsQuery) (*client.Metrics, error) {
	f.metrics = query

	return &client.Metrics{}, f.sendErr
}

func (*fakeFleet) ListEndpoints(context.Context, string, string) ([]client.Endpoint, error) {
	return []client.Endpoint{{
		PublicURL: "https://api.acme.dev", Visibility: client.VisibilityPublic, State: client.EndpointStateActive,
	}}, nil
}

func (*fakeFleet) GetIdleStop(context.Context, string) (*client.IdleStop, error) {
	return &client.IdleStop{Enabled: true, WindowMinutes: 15}, nil
}

func (f *fakeFleet) SetIdleStop(_ context.Context, _ string, input client.IdleStopInput) (*client.IdleStop, error) {
	if _, err := f.send("idle %v %d", input.Enabled, input.WindowMinutes); err != nil {
		return nil, err
	}

	return &client.IdleStop{Enabled: input.Enabled, WindowMinutes: input.WindowMinutes}, nil
}

func in(phase string) client.DeploymentStatus {
	return client.DeploymentStatus{Phase: phase, Readiness: platform.ReadinessReady}
}

// ready is a node whose replicas, one for each ID, serve. An empty ID is a slot
// that has no replica yet.
func ready(node string, ids ...string) client.ReplicaGroup {
	group := client.ReplicaGroup{Node: node, Desired: len(ids), Ready: len(ids), StageMessage: node + " is live"}
	for index, id := range ids {
		group.Replicas = append(group.Replicas, client.Replica{ID: id, Index: index, Health: "READY"})
	}

	return group
}

func rollout(groups ...client.ReplicaGroup) *client.Rollout {
	return &client.Rollout{Components: groups}
}

func release(id string, payload map[string]any) *client.Activity {
	return &client.Activity{ID: id, EventKind: client.ActivityReleaseApplied, Payload: payload}
}

// quick waits without the pauses between two reads.
func quick() platform.ChangeInput {
	return platform.ChangeInput{
		Interval: time.Microsecond, Timeout: time.Minute,
	}
}

// recorder keeps what a wait reports.
type recorder struct {
	platform.NopRolloutEvents

	accepted []string
	said     []string
}

func (r *recorder) Accepted(target *platform.DeploymentTarget, nodes []string) {
	r.accepted = append(r.accepted, target.Name()+" ("+target.Where()+") "+strings.Join(nodes, ","))
}

func (r *recorder) NodeChanged(_ time.Time, node, message string) {
	r.said = append(r.said, node+": "+message)
}

// aim finds the fleet's deployment.
func aim(t *testing.T, api *fakeFleet) (*platform.Service, *platform.DeploymentTarget) {
	t.Helper()

	service := platform.New(api, platform.Scope{})

	target, err := service.FindDeployment(t.Context(), "api")
	if err != nil {
		t.Fatal(err)
	}

	return service, target
}

func TestFindDeploymentByNameOrID(t *testing.T) {
	t.Parallel()

	api := &fakeFleet{phases: []client.DeploymentStatus{in("ACTIVE")}}
	service := platform.New(api, platform.Scope{})

	for _, wanted := range []string{"api", fleetDeployment} {
		target, err := service.FindDeployment(t.Context(), wanted)
		if err != nil || target.Name() != "api" || target.Where() != "organization Acme, environment Production" {
			t.Errorf("FindDeployment(%s) = %+v, %v", wanted, target, err)
		}
	}

	for _, wanted := range []string{"web", fleetReplica} {
		_, err := service.FindDeployment(t.Context(), wanted)
		wantCode(t, err, clierrors.ExitNotFound)
	}
}

// TestRestartWaitsForNewReplicas: the deployment is ACTIVE and READY throughout, so
// only the replicas tell when the restart is done.
func TestRestartWaitsForNewReplicas(t *testing.T) {
	t.Parallel()

	api := &fakeFleet{
		phases: []client.DeploymentStatus{in("ACTIVE")},
		rollouts: []*client.Rollout{
			rollout(ready("web", "a", "b")),
			rollout(ready("web", "a", "b")),
			rollout(ready("web", "c", "b")),
			rollout(ready("web", "c", "")),
			rollout(ready("web", "c", "d")),
		},
	}
	service, target := aim(t, api)
	events := &recorder{}

	change, err := service.RollDeployment(t.Context(), target, client.ActionRestart, nil, quick(), events)
	if err != nil || change.Outcome != "SUCCEEDED" || change.Nodes != nil {
		t.Fatalf("change = %+v, %v", change, err)
	}

	if api.rolloutReads != len(api.rollouts) {
		t.Errorf("read the replicas %d times, want until each is new", api.rolloutReads)
	}

	if want := "restart Asked for with the musher CLI []"; api.sent[0] != want {
		t.Errorf("sent = %q, want %q", api.sent, want)
	}

	if !slices.Equal(events.accepted, []string{"api (organization Acme, environment Production) "}) ||
		!slices.Equal(events.said, []string{"web: web is live"}) {
		t.Errorf("events = %+v", events)
	}
}

func TestRestartOfOneNodeIgnoresTheOthersAndJobs(t *testing.T) {
	t.Parallel()

	jobs := []client.RolloutNode{{Node: "migrate", ComponentType: "JOB"}}
	before := &client.Rollout{Components: []client.ReplicaGroup{ready("web", "a"), ready("db", "x"), ready("migrate", "j")}, Nodes: jobs}
	after := &client.Rollout{Components: []client.ReplicaGroup{ready("web", "b"), ready("db", "x"), ready("migrate", "j")}, Nodes: jobs}
	api := &fakeFleet{phases: []client.DeploymentStatus{in("ACTIVE")}, rollouts: []*client.Rollout{before, after}}
	service, target := aim(t, api)

	change, err := service.RollDeployment(t.Context(), target, client.ActionRedeploy, []string{"web", "migrate"}, quick(), &recorder{})
	if err != nil || !slices.Equal(change.Nodes, []string{"web", "migrate"}) {
		t.Fatalf("change = %+v, %v", change, err)
	}
}

// TestRestartAfterAFailedBuild: the build failed before the restart, which has
// nothing to do with it.
func TestRestartAfterAFailedBuild(t *testing.T) {
	t.Parallel()

	status := in("ACTIVE")
	status.Sources = &client.DeploymentSources{ResolutionID: "old", State: client.SourcesFailed}

	service, target := aim(t, &fakeFleet{
		phases: []client.DeploymentStatus{status}, rollouts: []*client.Rollout{rollout(ready("web", "a")), rollout(ready("web", "b"))},
	})

	if _, err := service.RollDeployment(t.Context(), target, client.ActionRestart, nil, quick(), &recorder{}); err != nil {
		t.Error(err)
	}
}

func TestRestartWithoutWaiting(t *testing.T) {
	t.Parallel()

	api := &fakeFleet{phases: []client.DeploymentStatus{in("ACTIVE")}, rollouts: []*client.Rollout{rollout(ready("web", "a"))}}
	service, target := aim(t, api)
	input := quick()
	input.Detach, input.Reason = true, "Because"

	change, err := service.RollDeployment(t.Context(), target, client.ActionRestart, nil, input, &recorder{})
	if err != nil || change.Outcome != "PENDING" || api.rolloutReads != 1 || api.sent[0] != "restart Because []" {
		t.Errorf("change = %+v, %v, sent %v", change, err, api.sent)
	}
}

func TestRestartRefusesWhatDoesNotRun(t *testing.T) {
	t.Parallel()

	for phase, hint := range map[string]string{"SUSPENDED": "resume api", "FAILED": "retry api", "DRAFT": "status api"} {
		api := &fakeFleet{phases: []client.DeploymentStatus{in(phase)}}
		service, target := aim(t, api)

		_, err := service.RollDeployment(t.Context(), target, client.ActionRestart, nil, quick(), &recorder{})
		if cliErr := wantCode(t, err, clierrors.ExitConflict); !strings.Contains(cliErr.Hint, hint) || len(api.sent) > 0 {
			t.Errorf("hint = %q, sent %v", cliErr.Hint, api.sent)
		}
	}
}

// broken is a node whose new replica failed.
func broken(node, id string) client.ReplicaGroup {
	group := ready(node, id)
	group.Ready = 0
	group.Replicas[0].Health, group.Replicas[0].Message = "FAILED", "The image cannot be pulled"

	return group
}

func TestRolloutEnds(t *testing.T) {
	t.Parallel()

	stuck := []*client.Rollout{rollout(ready("web", "a"))}
	failed := in("FAILED")
	failed.Error = &client.DeploymentError{Code: "IMAGE_PULL_FAILED", Title: "No image", Remediation: "Push it", Detail: "404"}

	tests := map[string]struct {
		phases   []client.DeploymentStatus
		rollouts []*client.Rollout
		code     int
		want     string
	}{
		"timeout": {[]client.DeploymentStatus{in("ACTIVE")}, stuck, clierrors.ExitTimeout, "musher status api --watch"},
		"suspended meanwhile": {
			[]client.DeploymentStatus{in("ACTIVE"), in("SUSPENDED")}, stuck, clierrors.ExitConflict, "activity api",
		},
		"failed": {[]client.DeploymentStatus{in("ACTIVE"), failed}, stuck, clierrors.ExitDeployFailed, "Push it"},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			service, target := aim(t, &fakeFleet{phases: test.phases, rollouts: test.rollouts})
			input := quick()
			input.Timeout = 20 * time.Millisecond

			// The first phase is the one the deployment was found in.
			_, err := service.RollDeployment(t.Context(), target, client.ActionRestart, nil, input, &recorder{})
			if cliErr := wantCode(t, err, test.code); !strings.Contains(cliErr.Hint, test.want) {
				t.Errorf("hint = %q, want %q", cliErr.Hint, test.want)
			}
		})
	}
}

// TestJudge holds the verdict on one read after another, at chosen times.
func TestJudge(t *testing.T) {
	t.Parallel()

	old := map[string]bool{"a": true}
	degraded := in("ACTIVE")
	degraded.Standing = &client.DeploymentStanding{Attention: platform.AttentionDegraded}

	held := rollout(ready("web", "a"))
	held.Progress = &client.RolloutProgress{Message: "migrate failed", StartOrder: &client.StartOrder{Completion: "FAILED"}}

	noSource := in("ACTIVE")
	noSource.Sources = &client.DeploymentSources{State: client.SourcesFailed}

	tests := map[string]struct {
		status  client.DeploymentStatus
		rollout *client.Rollout
		// first and later are the outcomes at once and after two minutes.
		first, later platform.Outcome
	}{
		"old replicas serve":  {in("ACTIVE"), rollout(ready("web", "a")), platform.OutcomePending, platform.OutcomePending},
		"new replicas serve":  {in("ACTIVE"), rollout(ready("web", "b")), platform.OutcomeSucceeded, platform.OutcomeSucceeded},
		"new replicas fail":   {degraded, rollout(broken("web", "b")), platform.OutcomePending, platform.OutcomeFailed},
		"unplaced replica":    {in("ACTIVE"), rollout(broken("web", "")), platform.OutcomePending, platform.OutcomeFailed},
		"old replicas failed": {degraded, rollout(broken("web", "a")), platform.OutcomePending, platform.OutcomePending},
		"a held start order":  {in("ACTIVE"), held, platform.OutcomePending, platform.OutcomeFailed},
		"no source":           {noSource, rollout(ready("web", "a")), platform.OutcomeFailed, platform.OutcomeFailed},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			first, later := platform.JudgeTwice(&test.status, test.rollout, old, 2*time.Minute)
			if first != test.first || later != test.later {
				t.Errorf("judged %s and then %s, want %s and %s", first, later, test.first, test.later)
			}
		})
	}
}

func TestStartDeployment(t *testing.T) {
	t.Parallel()

	for action, sent := range map[string]string{"resume": "resume", "retry": "retry Asked for with the musher CLI"} {
		api := &fakeFleet{
			phases:   []client.DeploymentStatus{{Phase: "PROVISIONING"}, {Phase: "PROVISIONING"}, in("ACTIVE")},
			rollouts: []*client.Rollout{rollout(ready("web", ""))},
		}
		api.rollouts = append(api.rollouts, rollout(ready("web", "a")))
		service, target := aim(t, api)

		change, err := service.StartDeployment(t.Context(), target, action, quick(), &recorder{})
		if err != nil || change.Phase != "ACTIVE" || api.sent[0] != sent {
			t.Errorf("%s: change = %+v, %v, sent %v", action, change, err, api.sent)
		}
	}
}

func TestEndingADeployment(t *testing.T) {
	t.Parallel()

	api := &fakeFleet{phases: []client.DeploymentStatus{in("SUSPENDED")}}
	service, target := aim(t, api)

	for _, end := range []func() (*platform.DeploymentChange, error){
		func() (*platform.DeploymentChange, error) { return service.SuspendDeployment(t.Context(), target, "") },
		func() (*platform.DeploymentChange, error) {
			return service.CancelDeployment(t.Context(), target, "Why")
		},
		func() (*platform.DeploymentChange, error) {
			return service.DeleteDeployment(t.Context(), target, "", true)
		},
	} {
		if change, err := end(); err != nil || change.Outcome != "SUCCEEDED" || change.Organization != "Acme" {
			t.Errorf("change = %+v, %v", change, err)
		}
	}

	want := []string{"suspend Asked for with the musher CLI", "cancel Why", "delete Asked for with the musher CLI true"}
	if !slices.Equal(api.sent, want) {
		t.Errorf("sent = %q, want %q", api.sent, want)
	}

	api.sendErr = conflict(client.SlugResourceConflict)

	_, err := service.DeleteDeployment(t.Context(), target, "", false)
	if cliErr := wantCode(t, err, clierrors.ExitConflict); !strings.Contains(cliErr.Hint, "--force") {
		t.Errorf("hint = %q", cliErr.Hint)
	}
}

func TestCheckAllowed(t *testing.T) {
	t.Parallel()

	status := in("ACTIVE")
	status.AllowedActions = client.AllowedActions{
		{Action: "CANCEL", Reason: "It is live"}, {Action: "SUSPEND", IsAllowed: true},
	}
	_, target := aim(t, &fakeFleet{phases: []client.DeploymentStatus{status}})

	if err := target.CheckAllowed("suspend", ""); err != nil {
		t.Errorf("suspend: %v", err)
	}

	wantMessage(t, target.CheckAllowed("cancel", "Delete it"), clierrors.ExitConflict, "It is live")
}

func TestUpdateRestartsWhatTheReleaseChanges(t *testing.T) {
	t.Parallel()

	first := release("r1", nil)

	tests := map[string]struct {
		phase     string
		applied   *client.Activity
		nodes     []string
		unchanged bool
	}{
		"some nodes": {"ACTIVE", release("r2", map[string]any{"rolled_nodes": []any{"web"}, "generation": 7.0}), []string{"web"}, false},
		"every node": {"ACTIVE", release("r2", map[string]any{"generation": 7.0}), nil, false},
		"no node":    {"ACTIVE", release("r2", map[string]any{"rolled_nodes": []any{}, "generation": 7.0}), []string{}, false},
		"suspended":  {"SUSPENDED", release("r2", map[string]any{"generation": 7.0}), []string{}, false},
		"nothing":    {"ACTIVE", first, nil, true},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			api := &fakeFleet{
				phases:   []client.DeploymentStatus{in(test.phase)},
				applied:  []*client.Activity{first, test.applied},
				rollouts: []*client.Rollout{rollout(ready("web", "a"), ready("db", "x")), rollout(ready("web", "b"), ready("db", "y"))},
			}
			service, target := aim(t, api)

			change, err := service.UpdateDeployment(t.Context(), target,
				&platform.UpdateDeploymentInput{ChangeInput: quick(), Revision: 4, Refresh: []string{"IMAGES"}}, &recorder{})
			if err != nil {
				t.Fatal(err)
			}

			if !slices.Equal(change.Nodes, test.nodes) || (change.Nodes == nil) != (test.nodes == nil) || change.Unchanged != test.unchanged {
				t.Errorf("change = %+v", change)
			}

			if !test.unchanged && (change.Release == nil || *change.Release != 7) {
				t.Errorf("release = %v, want 7", change.Release)
			}

			if api.sent[0] != "update 4 [IMAGES] map[]" {
				t.Errorf("sent = %q", api.sent)
			}
		})
	}
}

func TestUpdateWaitsForTheSources(t *testing.T) {
	t.Parallel()

	// The first read of each is of the deployment before the update.
	before := in("ACTIVE")

	resolving := in("ACTIVE")
	resolving.Sources = &client.DeploymentSources{State: client.SourcesResolving}

	failed := in("ACTIVE")
	failed.Sources = &client.DeploymentSources{State: client.SourcesFailed}

	first, second := release("r1", nil), release("r2", map[string]any{"rolled_nodes": []any{}})
	input := &platform.UpdateDeploymentInput{ChangeInput: quick(), Refresh: []string{"SOURCES"}}
	rollouts := []*client.Rollout{rollout(ready("web", "a"))}

	service, target := aim(t, &fakeFleet{
		phases: []client.DeploymentStatus{before, resolving, resolving, in("ACTIVE")}, applied: []*client.Activity{first, first, first, second},
		rollouts: rollouts,
	})
	events := &recorder{}

	change, err := service.UpdateDeployment(t.Context(), target, input, events)
	if err != nil || change.Unchanged || len(events.said) != 1 {
		t.Errorf("change = %+v, %v, said %v", change, err, events.said)
	}

	service, target = aim(t, &fakeFleet{
		phases: []client.DeploymentStatus{before, resolving, failed}, applied: []*client.Activity{first}, rollouts: rollouts,
	})
	_, err = service.UpdateDeployment(t.Context(), target, input, &recorder{})
	wantCode(t, err, clierrors.ExitDeployFailed)

	service, target = aim(t, &fakeFleet{
		phases: []client.DeploymentStatus{before, resolving}, applied: []*client.Activity{first}, rollouts: rollouts,
	})
	input.Detach = true

	change, err = service.UpdateDeployment(t.Context(), target, input, &recorder{})
	if err != nil || change.Outcome != "PENDING" || change.Unchanged {
		t.Errorf("change = %+v, %v, want it still building", change, err)
	}
}

func TestEditParametersNeedsAPerson(t *testing.T) {
	t.Parallel()

	api := &fakeFleet{phases: []client.DeploymentStatus{in("ACTIVE")}, rollouts: []*client.Rollout{rollout()}}
	service, target := aim(t, api)
	input := &platform.UpdateDeploymentInput{ChangeInput: quick(), Set: map[string]any{"level": "debug"}, Clear: []string{"color"}}

	change, err := service.UpdateDeployment(t.Context(), target, input, &recorder{})
	if err != nil || !change.Unchanged || api.sent[0] != "edit map[level:debug] [color]" {
		t.Errorf("change = %+v, %v, sent %q", change, err, api.sent)
	}

	api.sendErr = &client.HTTPStatusError{Status: 403, Problem: &client.Problem{
		Type: "https://example.com/errors/" + client.SlugUserSessionRequired, Status: 403,
	}}

	_, err = service.UpdateDeployment(t.Context(), target, input, &recorder{})
	if cliErr := wantCode(t, err, clierrors.ExitPermission); !strings.Contains(cliErr.Hint, "musher auth login") {
		t.Errorf("hint = %q", cliErr.Hint)
	}
}

func TestFindRollbackRelease(t *testing.T) {
	t.Parallel()

	api := &fakeFleet{phases: []client.DeploymentStatus{in("ACTIVE")}, releases: []client.Release{
		{ID: "id-6", Generation: 6, RecordID: "A", IsCurrent: true, Status: "applied"},
		{ID: "id-5", Generation: 5, RecordID: "C", IsRollbackEligible: true, Status: client.ReleaseRolledBack},
		{ID: "id-4", Generation: 4, RecordID: "A", IsRollbackEligible: true, Status: "superseded"},
		{ID: "id-3", Generation: 3, RecordID: "B", IsRollbackEligible: true, Status: "superseded"},
		{ID: "id-2", Generation: 2, RecordID: "D", Status: "superseded"},
	}}
	service, target := aim(t, api)

	for wanted, generation := range map[string]int{"": 3, "5": 5, "id-4": 4} {
		found, err := service.FindRollbackRelease(t.Context(), target, wanted)
		if err != nil || found.Generation != generation {
			t.Errorf("FindRollbackRelease(%q) = %+v, %v, want %d", wanted, found, err, generation)
		}
	}

	for wanted, code := range map[string]int{"6": clierrors.ExitConflict, "2": clierrors.ExitConflict, "9": clierrors.ExitNotFound} {
		_, err := service.FindRollbackRelease(t.Context(), target, wanted)
		wantCode(t, err, code)
	}

	api.releases = api.releases[:3]

	_, err := service.FindRollbackRelease(t.Context(), target, "")
	wantCode(t, err, clierrors.ExitConflict)
}

func TestRollbackDeployment(t *testing.T) {
	t.Parallel()

	api := &fakeFleet{
		phases:   []client.DeploymentStatus{in("ACTIVE")},
		applied:  []*client.Activity{release("r1", nil), release("r2", map[string]any{"rolled_nodes": []any{"web"}})},
		rollouts: []*client.Rollout{rollout(ready("web", "a")), rollout(ready("web", "b"))},
	}
	service, target := aim(t, api)

	change, err := service.RollbackDeployment(t.Context(), target, &client.Release{RecordID: "B"}, quick(), &recorder{})
	if err != nil || !slices.Equal(change.Nodes, []string{"web"}) || api.sent[0] != "rollback Asked for with the musher CLI B" {
		t.Errorf("change = %+v, %v, sent %q", change, err, api.sent)
	}
}

func TestReadingADeployment(t *testing.T) {
	t.Parallel()

	api := &fakeFleet{phases: []client.DeploymentStatus{in("ACTIVE")}, applied: []*client.Activity{release("r1", nil)}}
	service, target := aim(t, api)

	info, err := service.DescribeTarget(t.Context(), target)
	if err != nil || info.URL == nil || info.Environment != "Production" || info.IdleStop.WindowMinutes != 15 || info.BlueprintRevision != 3 {
		t.Errorf("info = %+v, %v", info, err)
	}

	page, err := service.ListActivity(t.Context(), target, platform.ListActivityInput{Limit: 5, Node: "web"})
	if err != nil || len(page.Data) != 1 || api.filter.Node != "web" {
		t.Errorf("activity = %+v, %v", page, err)
	}

	for since, step := range map[time.Duration]time.Duration{time.Hour: time.Minute, 72 * time.Hour: 4 * time.Minute} {
		if _, err = service.GetMetrics(t.Context(), target, since, ""); err != nil || api.metrics.Step != step {
			t.Errorf("step = %s, %v, want %s", api.metrics.Step, err, step)
		}
	}

	api.sendErr = notFound()
	_, err = service.GetMetrics(t.Context(), target, time.Hour, "nowhere")
	wantMessage(t, err, clierrors.ExitNotFound, "never ran a node named nowhere")

	api.sendErr = nil

	change, err := service.SetIdleStop(t.Context(), target, client.IdleStopInput{Enabled: true, WindowMinutes: 30})
	if err != nil || change.IdleStop.WindowMinutes != 30 || api.sent[0] != "idle true 30" {
		t.Errorf("change = %+v, %v", change, err)
	}
}

func TestCredentials(t *testing.T) {
	t.Parallel()

	api := &fakeFleet{
		phases:      []client.DeploymentStatus{in("ACTIVE")},
		credentials: []client.GeneratedCredential{{ParameterKey: "adminPassword", IsDisclosable: true}},
		applied:     []*client.Activity{release("r1", nil), release("r2", map[string]any{"rolled_nodes": []any{"web"}})},
		rollouts:    []*client.Rollout{rollout(ready("web", "a")), rollout(ready("web", "b"))},
	}
	service, target := aim(t, api)

	if found, err := service.GetCredential(t.Context(), target, "adminPassword"); err != nil || !found.IsDisclosable {
		t.Errorf("credential = %+v, %v", found, err)
	}

	_, err := service.GetCredential(t.Context(), target, "other")
	wantMessage(t, err, clierrors.ExitNotFound, "no generated credential named other")

	if revealed, revealErr := service.RevealCredential(t.Context(), target, "adminPassword"); revealErr != nil || revealed.Value != "hunter2" {
		t.Errorf("revealed = %+v, %v", revealed, revealErr)
	}

	change, err := service.RotateCredential(t.Context(), target, "adminPassword", quick().WaitOptions, &recorder{})
	if err != nil || !slices.Equal(change.Nodes, []string{"web"}) || api.sent[0] != "rotate adminPassword" {
		t.Errorf("change = %+v, %v", change, err)
	}

	api.sendErr = notFound()
	_, err = service.RevealCredential(t.Context(), target, "other")
	wantCode(t, err, clierrors.ExitNotFound)
}

func TestReplicas(t *testing.T) {
	t.Parallel()

	api := &fakeFleet{
		phases:  []client.DeploymentStatus{in("ACTIVE")},
		replica: &client.ReplicaRecord{ID: fleetReplica, Node: "web", DeploymentID: fleetDeployment},
		rollouts: []*client.Rollout{
			rollout(ready("web", fleetReplica, "b"), ready("db", "x")), rollout(ready("web", "c", "b"), ready("db", "x")),
		},
	}
	service, target := aim(t, api)

	page, err := service.ListReplicas(t.Context(), target, platform.PageInput{})
	if err != nil || len(page.Data) != 1 || api.sent[0] != "replicas org-1 "+fleetDeployment {
		t.Errorf("replicas = %+v, %v, sent %q", page, err, api.sent)
	}

	change, err := service.RestartReplica(t.Context(), fleetReplica, quick(), &recorder{})
	if err != nil || change.Name != "api" || !slices.Equal(change.Nodes, []string{"web"}) || api.rolloutReads != 2 {
		t.Errorf("change = %+v, %v", change, err)
	}

	_, err = service.RestartReplica(t.Context(), "web#0", quick(), &recorder{})
	wantCode(t, err, clierrors.ExitUsage)

	api.replica.DeploymentID = ""
	_, err = service.RestartReplica(t.Context(), fleetReplica, quick(), &recorder{})
	wantCode(t, err, clierrors.ExitConflict)

	api.replica = nil
	_, err = service.GetReplica(t.Context(), fleetReplica)
	wantCode(t, err, clierrors.ExitNotFound)
}
