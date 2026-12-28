package home

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/musher-dev/musher-cli/internal/build/core"
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/config"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/testutil"
	"github.com/musher-dev/musher-cli/internal/testutil/projecttest"
	"github.com/musher-dev/musher-cli/internal/tui"
	"github.com/musher-dev/musher-cli/internal/workflow"
)

func TestTUIBuildDefaultsAndBuild(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	testutil.WriteTree(t, dir, projecttest.App("web"))

	builder := &projecttest.Builder{Events: []core.Event{{Kind: core.EventLog, Message: "step"}}}
	svc := &tuiBuild{dir: dir, cfg: config.Load(), engine: builder.Engine()}

	defaults := svc.BuildDefaults(t.Context())
	if defaults.Recipe != "Dockerfile Dockerfile" || defaults.Repository != "ghcr.io/acme/web" ||
		!strings.HasSuffix(defaults.Path, ".musher/components/web.yaml") || defaults.Err != nil {
		t.Errorf("defaults = %+v", defaults)
	}

	var events []core.Event

	result, err := svc.Build(t.Context(), tui.BuildRequest{Repository: "ghcr.io/acme/other", Tag: "v1"},
		func(event core.Event) { events = append(events, event) })
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}

	if result.Ref != "ghcr.io/acme/other:v1@"+projecttest.Digest || len(events) != 1 {
		t.Errorf("result = %+v, events = %d", result, len(events))
	}

	builder.Err = errors.New("step failed")

	if _, err := svc.Build(t.Context(), tui.BuildRequest{Repository: "ghcr.io/acme/web"}, func(core.Event) {}); err == nil {
		t.Error("a failed build should be reported")
	}
}

func TestTUIBuildDefaultsWithoutRecipe(t *testing.T) {
	t.Parallel()

	empty := &tuiBuild{dir: t.TempDir(), cfg: config.Load()}
	if defaults := empty.BuildDefaults(t.Context()); defaults.Recipe != "" || defaults.Path != "" {
		t.Errorf("defaults = %+v", defaults)
	}

	if _, err := empty.Build(t.Context(), tui.BuildRequest{}, nil); err == nil {
		t.Error("building without a recipe should fail")
	}

	dir := t.TempDir()
	testutil.WriteTree(t, dir, map[string]string{".musher/config.yaml": "a: ["})

	if defaults := (&tuiBuild{dir: dir, cfg: config.Load()}).BuildDefaults(t.Context()); defaults.Err == nil {
		t.Error("an invalid project should be reported")
	}
}

// recordingReporter collects reports like the TUI pump does.
type recordingReporter struct {
	mu     sync.Mutex
	steps  []string
	notes  []string
	events int
}

func (r *recordingReporter) Step(id, state, _ string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.steps = append(r.steps, id+":"+state)
}

func (r *recordingReporter) Activity(string, string, time.Time) {}

func (r *recordingReporter) Note(_, format string, args ...any) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.notes = append(r.notes, format)
	_ = args
}

func (r *recordingReporter) BuildEvent(core.Event) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.events++
}

func newTestTUIDeploy(t *testing.T, dir string, api workflow.DeployAPI, engine workflow.BuildEngine) *tuiDeploy {
	t.Helper()

	return &tuiDeploy{
		dir: dir, cfg: config.Load(), api: api, engine: engine,
		tune: func(opts *workflow.DeployOptions) { opts.Watch = false },
	}
}

func TestTUIDeployDefaultsAndBuildingDeploy(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	testutil.WriteTree(t, dir, projecttest.App("web"))

	api := projecttest.Settled()
	builder := &projecttest.Builder{Events: []core.Event{{Kind: core.EventLog, Message: "step"}}}
	svc := newTestTUIDeploy(t, dir, api, builder.Engine())

	defaults := svc.DeployDefaults(t.Context())
	if defaults.Name != "web" || !defaults.Project || defaults.Recipe != "Dockerfile Dockerfile" || defaults.Image != "" {
		t.Errorf("defaults = %+v", defaults)
	}

	sizes, err := svc.ComputeProfiles(t.Context())
	if err != nil || len(sizes) != 1 {
		t.Errorf("ComputeProfiles() = %v, %v", sizes, err)
	}

	rep := &recordingReporter{}

	outcome, err := svc.Deploy(t.Context(), &tui.DeployRequest{Name: "web", Replicas: 1}, rep)
	if err != nil {
		t.Fatalf("Deploy() error = %v", err)
	}

	if outcome == nil || outcome.DeploymentID != "dep-1" || !strings.HasSuffix(outcome.BuiltRef, projecttest.Digest) {
		t.Errorf("outcome = %+v", outcome)
	}

	if rep.events == 0 || !strings.Contains(strings.Join(rep.steps, ","), workflow.StepBuild+":"+workflow.StateRunning) {
		t.Errorf("expected build events and the build step, got %v (%d events)", rep.steps, rep.events)
	}

	if api.Component == nil {
		t.Fatal("expected a component to be created")
	}
}

func TestTUIDeployImageAndFailures(t *testing.T) {
	t.Parallel()

	svc := newTestTUIDeploy(t, t.TempDir(), projecttest.Settled(), nil)

	if defaults := svc.DeployDefaults(t.Context()); defaults.Path != "" || defaults.Recipe != "" {
		t.Errorf("defaults = %+v", defaults)
	}

	outcome, err := svc.Deploy(t.Context(), &tui.DeployRequest{Name: "api", Image: "ghcr.io/acme/api:v1.4.2", Port: 8080}, &recordingReporter{})
	if err != nil || outcome == nil {
		t.Fatalf("Deploy() = %+v, %v", outcome, err)
	}

	failing := newTestTUIDeploy(t, t.TempDir(), &projecttest.Platform{ComponentErr: errors.New("boom")}, nil)

	_, err = failing.Deploy(t.Context(), &tui.DeployRequest{Name: "api", Image: "ghcr.io/acme/api:v1.4.2"}, &recordingReporter{})

	var cliErr *clierrors.CLIError
	if !errors.As(err, &cliErr) {
		t.Errorf("error = %T %v, want a CLIError with a hint", err, err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	canceled := newTestTUIDeploy(t, t.TempDir(), &projecttest.Platform{ComponentErr: context.Canceled}, nil)
	if _, err := canceled.Deploy(ctx, &tui.DeployRequest{Name: "api", Image: "ghcr.io/acme/api:v1.4.2"}, &recordingReporter{}); !errors.Is(err, context.Canceled) {
		t.Errorf("a canceled run should say so, got %v", err)
	}

	dir := t.TempDir()
	testutil.WriteTree(t, dir, map[string]string{".musher/config.yaml": "a: ["})

	if defaults := newTestTUIDeploy(t, dir, projecttest.Settled(), nil).DeployDefaults(t.Context()); defaults.Err == nil {
		t.Error("an invalid project should be reported")
	}
}

func TestDeployStepsHaveTUILabels(t *testing.T) {
	t.Parallel()

	for _, step := range []string{
		workflow.StepValidate, workflow.StepBuild, workflow.StepPush, workflow.StepResolve, workflow.StepVerify,
		workflow.StepComponent, workflow.StepBlueprint, workflow.StepDeploy, workflow.StepWatch, workflow.StepEndpoint,
	} {
		if _, ok := tui.DeployStepLabel(step); !ok {
			t.Errorf("workflow step %q has no TUI label", step)
		}
	}
}

func TestNewTUIServices(t *testing.T) {
	t.Parallel()

	deps := &tui.HomeDeps{}
	testHome().addServices(deps, config.Load(), t.TempDir(), nil)

	if deps.Build == nil || deps.Init == nil {
		t.Error("build and init need no credential")
	}

	if deps.Deployments != nil || deps.Logs != nil || deps.Deploy != nil {
		t.Error("platform screens need a client")
	}

	testHome().addServices(deps, config.Load(), t.TempDir(), client.New("https://api.example.dev", "mush_x"))

	if deps.Deployments == nil || deps.Logs == nil || deps.Deploy == nil {
		t.Error("a client should enable the platform screens")
	}
}
