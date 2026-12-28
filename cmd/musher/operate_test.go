package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/platform"
)

const (
	testDeploymentID = "0192f3a4-5b6c-7d8e-9fa0-b1c2d3e4f5a6"
	testReplicaID    = "0192f3a4-5b6c-7d8e-9fa0-000000000001"
)

// fakeOperations is an organization with one deployment, api. What it is asked to
// do is in sent, and is done by the next time it is read.
type fakeOperations struct {
	platform.API

	status  client.DeploymentStatus
	metrics client.Metrics
	since   time.Duration
	page    []int
	node    string
	sent    []string
}

func running() *fakeOperations {
	return &fakeOperations{status: client.DeploymentStatus{
		Phase: platform.PhaseActive, Readiness: platform.ReadinessReady,
		AllowedActions: client.AllowedActions{{Action: "CANCEL", Reason: "It is live"}, {Action: "SUSPEND", IsAllowed: true}},
	}}
}

func (f *fakeOperations) send(format string, args ...any) (*client.Deployment, error) {
	f.sent = append(f.sent, fmt.Sprintf(format, args...))

	return f.GetDeployment(context.Background(), testDeploymentID)
}

func (*fakeOperations) ListOrganizations(context.Context) ([]client.Organization, error) {
	return []client.Organization{{ID: "org-1", Handle: "acme", Name: "Acme"}}, nil
}

func (*fakeOperations) ListEnvironments(context.Context, string, string) ([]client.Environment, error) {
	return []client.Environment{{ID: "env-1", Name: "Production"}}, nil
}

func (f *fakeOperations) GetDeployment(context.Context, string) (*client.Deployment, error) {
	return &client.Deployment{
		Metadata: client.DeploymentMetadata{ID: testDeploymentID, Name: "api", OrganizationID: "org-1"},
		Spec:     client.DeploymentSpec{EnvironmentID: "env-1", BlueprintID: "bp-1", BlueprintVersion: 3},
		Status:   f.status,
	}, nil
}

func (f *fakeOperations) GetDeploymentByName(ctx context.Context, _, _ string) (*client.Deployment, error) {
	return f.GetDeployment(ctx, testDeploymentID)
}

func (*fakeOperations) ListEndpoints(context.Context, string, string) ([]client.Endpoint, error) {
	return nil, nil
}

func (*fakeOperations) GetIdleStop(context.Context, string) (*client.IdleStop, error) {
	return &client.IdleStop{Enabled: true, WindowMinutes: 15}, nil
}

func (f *fakeOperations) SetIdleStop(_ context.Context, _ string, input client.IdleStopInput) (*client.IdleStop, error) {
	_, _ = f.send("idle %v %d", input.Enabled, input.WindowMinutes)

	return &client.IdleStop{Enabled: input.Enabled, WindowMinutes: input.WindowMinutes}, nil
}

// GetRollout has a new replica for each change that was asked for.
func (f *fakeOperations) GetRollout(context.Context, string) (*client.Rollout, error) {
	return &client.Rollout{Components: []client.ReplicaGroup{{
		Node: "web", Desired: 1, Ready: 1, StageMessage: "web is live",
		Replicas: []client.Replica{{ID: fmt.Sprintf("replica-%d", len(f.sent)), Health: "READY"}},
	}}}, nil
}

func (f *fakeOperations) RollNodes(_ context.Context, _, action, reason string, nodes []string) (*client.Deployment, error) {
	return f.send("%s %q %v", action, reason, nodes)
}

func (f *fakeOperations) DeploymentAction(_ context.Context, _, action, reason string) (*client.Deployment, error) {
	return f.send("%s %q", action, reason)
}

func (f *fakeOperations) ResumeDeployment(context.Context, string) (*client.Deployment, error) {
	f.status.Phase = platform.PhaseActive

	return f.send("resume")
}

func (f *fakeOperations) DeleteDeployment(_ context.Context, _, reason string, force bool) (*client.Deployment, error) {
	return f.send("delete %q %v", reason, force)
}

func (f *fakeOperations) UpdateDeployment(
	_ context.Context, _ string, input client.DeploymentUpdateInput,
) (*client.Deployment, error) {
	return f.send("update %d %v", input.Revision, input.Refresh)
}

func (f *fakeOperations) EditParameters(_ context.Context, _ string, input client.EditParametersInput) error {
	set, err := json.Marshal(input.Set)
	if err == nil {
		_, err = f.send("edit %s %v", set, input.Clear)
	}

	return err
}

func (*fakeOperations) GetDeployForm(context.Context, string, int) (*client.DeployForm, error) {
	return &client.DeployForm{Fields: []client.DeployField{
		{Name: "level", Kind: client.FieldSubmitted, Schema: map[string]any{"type": "string"}},
		{Name: "workers", Kind: client.FieldSubmitted, Schema: map[string]any{"type": "integer"}},
		{Name: "token", Kind: client.FieldSubmitted, Schema: map[string]any{"type": "string"}, Sensitive: true},
	}}, nil
}

func (*fakeOperations) ListReleases(context.Context, string, int, string) (*client.Page[client.Release], error) {
	revision := 2

	return &client.Page[client.Release]{Data: []client.Release{
		{ID: "id-3", Generation: 3, RecordID: "A", IsCurrent: true, TriggerKind: "spec_update", Status: "applied"},
		{
			ID: "id-2", Generation: 2, RecordID: "B", IsRollbackEligible: true, TriggerKind: "initial", Status: "superseded",
			BlueprintVersion: &revision, Reason: "First\nand more",
		},
	}}, nil
}

func (f *fakeOperations) RollbackDeployment(_ context.Context, _, reason, recordID string) (*client.Deployment, error) {
	return f.send("rollback %q %s", reason, recordID)
}

// FilterActivity has one release for each change that was asked for.
func (f *fakeOperations) FilterActivity(
	_ context.Context, _ string, filter client.ActivityFilter, limit int, _ string,
) (*client.Page[client.Activity], error) {
	f.node, f.page = filter.Node, append(f.page, limit)

	return &client.Page[client.Activity]{Data: []client.Activity{{
		ID: fmt.Sprintf("activity-%d", len(f.sent)), EventKind: client.ActivityReleaseApplied,
		Payload: map[string]any{"rolled_nodes": []any{"web"}, "generation": 4.0},
	}}}, nil
}

func (f *fakeOperations) GetMetrics(_ context.Context, _ string, wanted client.MetricsQuery) (*client.Metrics, error) {
	f.since, f.node = wanted.To.Sub(wanted.From), wanted.Node

	return &f.metrics, nil
}

func (*fakeOperations) ListGeneratedCredentials(context.Context, string) ([]client.GeneratedCredential, error) {
	return []client.GeneratedCredential{{ParameterKey: "adminPassword", Label: "Admin password", IsDisclosable: true}}, nil
}

func (*fakeOperations) RevealCredential(_ context.Context, _, key string) (*client.RevealedCredential, error) {
	return &client.RevealedCredential{ParameterKey: key, Value: "hunter2"}, nil
}

func (f *fakeOperations) RotateCredential(_ context.Context, _, key string) (*client.Deployment, error) {
	return f.send("rotate %s", key)
}

func (*fakeOperations) ListReplicaRecords(
	context.Context, string, string, int, string,
) (*client.Page[client.ReplicaRecord], error) {
	return &client.Page[client.ReplicaRecord]{Data: []client.ReplicaRecord{{ID: testReplicaID, Node: "web", State: "RUNNING"}}}, nil
}

func (*fakeOperations) GetReplica(context.Context, string) (*client.ReplicaRecord, error) {
	exit := 137

	return &client.ReplicaRecord{
		ID: testReplicaID, Node: "web", DeploymentID: testDeploymentID, State: "RUNNING",
		LastFailureReason: "OUT_OF_MEMORY", LastExitCode: &exit,
	}, nil
}

func (f *fakeOperations) RestartReplica(_ context.Context, id, reason string) (*client.ReplicaRecord, error) {
	_, err := f.send("replica %s %q", id, reason)

	return &client.ReplicaRecord{ID: id}, err
}

const byDefault = `"Asked for with the musher CLI"`

func TestChangesSayWhatTheyDid(t *testing.T) {
	where := "organization Acme, environment Production"

	tests := []struct {
		args  string
		phase string
		sent  string
		said  []string
	}{
		{"deployment restart api", "", "restart " + byDefault + " []", []string{"Restarting api (" + where, "Restarted api", "web is live"}},
		{"deployment redeploy api --node web --reason Why", "", `redeploy "Why" [web]`, []string{"only web", "Redeployed api"}},
		{"deployment restart api --no-wait", "", "restart " + byDefault + " []", []string{"not finished yet", "musher status api --watch"}},
		{"deployment resume api", platform.PhaseSuspended, "resume", []string{"Resuming api", "Resumed api"}},
		{"deployment suspend api --yes", "", "suspend " + byDefault, []string{"Suspended api (" + where, "musher deployment resume api"}},
		{"deployment delete api --yes --force", "", "delete " + byDefault + " true", []string{"Deleted api (" + where}},
		{"deployment rollback api", "", "rollback " + byDefault + " B", []string{"Going back to release 2: blueprint revision 2", "It is release 4. Restarted: web"}},
		{"deployment rollback api --release 2 --reason Why", "", `rollback "Why" B`, []string{"Rolled back api"}},
		{"deployment update api --refresh images,SOURCES", "", "update 0 [IMAGES SOURCES]", []string{"Updated api"}},
		{"deployment update api --revision 4", "", "update 4 []", []string{"Updated api"}},
		{"deployment update api --param level=5 --param workers=2 --clear color", "", `edit {"level":"5","workers":2} [color]`, []string{"Updated api"}},
		{"deployment update api --idle-stop 30m", "", "idle true 30", []string{"after 30 minutes"}},
		{"deployment update api --idle-stop off", "", "idle false 0", []string{"Idle stop: off"}},
		{"deployment credential rotate adminPassword --deployment api --yes", "", "rotate adminPassword", []string{"Rotated a credential of api", "Restarted: web", "credential reveal adminPassword --deployment api"}},
		{"replica restart " + testReplicaID, "", "replica " + testReplicaID + " " + byDefault, []string{"Restarted a replica of api"}},
	}

	for _, test := range tests {
		t.Run(test.args, func(t *testing.T) {
			api := running()
			if test.phase != "" {
				api.status.Phase = test.phase
			}

			stdout, stderr, err := runAgainst(t, api, strings.Fields(test.args)...)
			if err != nil || stdout != "" {
				t.Fatalf("stdout = %q, err = %v, stderr = %s", stdout, err, stderr)
			}

			if !slices.Equal(api.sent, []string{test.sent}) {
				t.Errorf("sent = %q, want %q", api.sent, test.sent)
			}

			wantAll(t, stderr, test.said...)
		})
	}
}

func TestChangeAsJSON(t *testing.T) {
	stdout, _, err := runAgainst(t, running(), "deployment", "rollback", "api", "--json")
	if err != nil {
		t.Fatal(err)
	}

	var change platform.DeploymentChange
	if err = json.Unmarshal([]byte(stdout), &change); err != nil {
		t.Fatalf("stdout = %q: %v", stdout, err)
	}

	if change.Outcome != "SUCCEEDED" || change.Organization != "Acme" || change.Release == nil || *change.Release != 4 {
		t.Errorf("change = %+v", change)
	}
}

// inAPIProject runs the test in a project whose deployment is api.
func inAPIProject(t *testing.T) {
	t.Helper()
	inProject(t, map[string]string{".musher/config.yaml": strings.Replace(projectConfig, "slug: shop", "slug: api", 1)})
}

func TestNothingIsDestroyedUnasked(t *testing.T) {
	inAPIProject(t)

	for args, code := range map[string]int{
		// Without a terminal nobody can agree.
		"deployment delete api":                                       clierrors.ExitConfirmation,
		"deployment delete":                                           clierrors.ExitConfirmation,
		"deployment suspend api":                                      clierrors.ExitConfirmation,
		"deployment cancel api":                                       clierrors.ExitConflict,
		"deployment delete --yes":                                     clierrors.ExitUsage,
		"deployment suspend --yes":                                    clierrors.ExitUsage,
		"deployment cancel --yes":                                     clierrors.ExitUsage,
		"deployment cancel x --yes":                                   clierrors.ExitConflict,
		"deployment credential rotate adminPassword --yes":            clierrors.ExitUsage,
		"deployment credential rotate adminPassword --deployment api": clierrors.ExitConfirmation,
		"deployment credential rotate nothing --deployment api --yes": clierrors.ExitNotFound,
		"deployment update --param token=abc":                         clierrors.ExitUsage,
		"deployment rollback --release 9":                             clierrors.ExitNotFound,
		"deployment restart --timeout 0s":                             clierrors.ExitUsage,
		"deployment metrics --since 1000h":                            clierrors.ExitUsage,
		"deployment credential list --deployment api --limit 3":       clierrors.ExitUsage,
	} {
		t.Run(args, func(t *testing.T) {
			api := running()

			_, _, err := runAgainst(t, api, strings.Fields(args)...)
			exitError(t, err, code)

			if len(api.sent) > 0 {
				t.Errorf("sent = %q, want nothing", api.sent)
			}
		})
	}
}

// TestQuestionNamesWhatItDestroys: the name can come from the project here, so the
// question has to say it, and what goes with it.
func TestQuestionNamesWhatItDestroys(t *testing.T) {
	inAPIProject(t)

	_, _, err := runAgainst(t, running(), "deployment", "delete")
	cliErr := exitError(t, err, clierrors.ExitConfirmation)
	wantAll(t, cliErr.Message, "Delete api (organization Acme, environment Production)?", "volumes and all data")

	_, _, err = runAgainst(t, running(), "deployment", "suspend")
	cliErr = exitError(t, err, clierrors.ExitConfirmation)
	wantAll(t, cliErr.Message, "Suspend api", "volumes and data are kept")
}

func TestDefaultsToTheProject(t *testing.T) {
	inAPIProject(t)

	api := running()
	if _, stderr, err := runAgainst(t, api, "deployment", "restart"); err != nil || len(api.sent) != 1 {
		t.Errorf("sent = %q, err = %v, stderr = %s", api.sent, err, stderr)
	}
}

func TestUpdateReadsASecretFromAFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(path, []byte("abc\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	api := running()

	stdout, stderr, err := runAgainst(t, api, "deployment", "update", "api", "--param-file", "token="+path)
	if err != nil || !slices.Equal(api.sent, []string{`edit {"token":"abc"} []`}) {
		t.Errorf("sent = %q, err = %v", api.sent, err)
	}

	if strings.Contains(stdout+stderr, "abc") {
		t.Errorf("the secret is in the output: %s%s", stdout, stderr)
	}
}

func TestUpdateFlags(t *testing.T) {
	t.Parallel()

	for name, flags := range map[string]updateFlags{
		"nothing":         {},
		"two things":      {Params: []string{"a=1"}, revision: 2},
		"values and idle": {cleared: []string{"a"}, idleStop: "on"},
		"revision":        {revision: -1},
		"set and cleared": {Params: []string{"a=1"}, cleared: []string{"a"}},
		"given twice":     {Params: []string{"a=1"}, ParamFiles: []string{"a=x"}},
		"no path":         {ParamFiles: []string{"a"}},
		"two from stdin":  {ParamFiles: []string{"a=-", "b=-"}},
		"refresh":         {refresh: []string{"everything"}},
		"idle seconds":    {idleStop: "90s"},
		"idle too long":   {idleStop: "25h"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			exitError(t, flags.check(), clierrors.ExitUsage)
		})
	}

	flags := updateFlags{idleStop: "on"}
	if err := flags.check(); err != nil || !flags.idle.Enabled || flags.idle.WindowMinutes != 0 {
		t.Errorf("idle = %+v, %v", flags.idle, err)
	}
}

func TestReadsADeployment(t *testing.T) {
	api := running()
	api.metrics.Series = []client.MetricSeries{
		{Kind: "CPU_PCT", Unit: client.UnitPercent, Node: "web", Points: []client.MetricPoint{{Value: 10}, {Value: 30}, {Value: 20}}},
		{Kind: "MEMORY_BYTES", Unit: client.UnitBytes, Node: "web", ReplicaID: testReplicaID, Points: []client.MetricPoint{{Value: 1536}}},
		{Kind: "VOLUME_USED_BYTES", Unit: client.UnitBytes, VolumeID: testReplicaID},
	}

	for args, want := range map[string][]string{
		"deployment get api":                          {"Production", "after 15 minutes", testDeploymentID},
		"deployment activity api":                     {"WHEN", "BY", "Musher"},
		"deployment metrics api":                      {"20.0%    20.0%    30.0%", "1.5 KiB", "volume …00000001"},
		"deployment release list --deployment api":    {"current", "first deploy", "First\n"},
		"deployment credential list --deployment api": {"adminPassword", "Admin password", "yes"},
		"replica list --deployment api":               {testReplicaID, "RUNNING"},
		"replica get " + testReplicaID:                {"out of memory", "137"},
	} {
		stdout, stderr, err := runAgainst(t, api, strings.Fields(args)...)
		if err != nil {
			t.Errorf("%s: %v, %s", args, err, stderr)
		}

		wantAll(t, stdout, want...)

		if strings.Contains(stdout, "hunter2") {
			t.Errorf("%s shows a secret", args)
		}
	}

	if api.since != time.Hour {
		t.Errorf("metrics go back %s, want an hour", api.since)
	}

	if len(api.sent) > 0 {
		t.Errorf("reading changed something: %q", api.sent)
	}
}

func TestRevealPrintsOnlyTheSecret(t *testing.T) {
	stdout, _, err := runAgainst(t, running(), "deployment", "credential", "reveal", "adminPassword", "--deployment", "api")
	if err != nil || stdout != "hunter2\n" {
		t.Errorf("stdout = %q, err = %v", stdout, err)
	}
}

func TestMetricValues(t *testing.T) {
	t.Parallel()

	for want, got := range map[string]string{
		"12.3%": metricValue(client.UnitPercent, 12.34), "512 B": metricValue(client.UnitBytes, 512),
		"2.0 GiB": metricValue(client.UnitBytes, 2<<30), "0.25/s": metricValue(client.UnitRequestsPerSecond, 0.25),
		"81 ms": metricValue(client.UnitMilliseconds, 81.2), "7": metricValue("", 7),
	} {
		if got != want {
			t.Errorf("value = %q, want %q", got, want)
		}
	}
}
