package project

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/build/core"
	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/cli/source"
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/config"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/testutil"
	"github.com/musher-dev/musher-cli/internal/testutil/projecttest"
	"github.com/musher-dev/musher-cli/internal/workflow"
)

// recordingAPI captures the component document and lists registry credentials.
type recordingAPI struct {
	*projecttest.Platform

	component   any
	credentials []client.RegistryCredential
}

func (r *recordingAPI) CreateComponent(
	ctx context.Context, orgID, slug string, doc any,
) (*client.ComponentVersion, error) {
	r.component = doc

	return r.Platform.CreateComponent(ctx, orgID, slug, doc) //nolint:wrapcheck // a test's own fake
}

func (r *recordingAPI) ListRegistryCredentials(context.Context, string) ([]client.RegistryCredential, error) {
	return r.credentials, nil
}

func buildDeployInput(t *testing.T) *workflow.DeployInput {
	t.Helper()

	dir := t.TempDir()
	testutil.WriteTree(t, dir, projecttest.App("api"))

	loaded, err := source.LoadProject(filepath.Join(dir, ".musher"))
	if err != nil {
		t.Fatal(err)
	}

	return workflow.NewProjectInput(loaded, config.Load())
}

func TestDeployBuildsAndDeploysTheBuiltImage(t *testing.T) {
	t.Parallel()

	api := &recordingAPI{Platform: projecttest.Settled()}
	out, stdout, stderr := clitest.Writer(false, true)

	opts := watchOptions()
	opts.Build = &workflow.DeployBuild{Engine: (&projecttest.Builder{}).Engine(), Tag: "v7"}

	if err := executeDeploy(t.Context(), out, api, buildDeployInput(t), opts); err != nil {
		t.Fatalf("executeDeploy() error = %v", err)
	}

	want := "ghcr.io/acme/api:v7@" + projecttest.Digest

	encoded, err := json.Marshal(api.component)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(string(encoded), want) {
		t.Errorf("component = %s, want image %s", encoded, want)
	}

	var payload map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &payload); err != nil || payload["image"] != want {
		t.Errorf("stdout = %q, want the built image in the answer (%v)", stdout.String(), err)
	}

	if stderr.Len() != 0 {
		t.Errorf("stderr = %q, want silence in JSON mode", stderr.String())
	}
}

func TestDeployBuildNarratesOnStderr(t *testing.T) {
	t.Parallel()

	api := &recordingAPI{Platform: projecttest.Settled()}
	out, stdout, stderr := clitest.Writer(false, false)

	builder := &projecttest.Builder{Events: []core.Event{
		{Kind: core.EventVertexStarted, Name: "[1/3] FROM alpine"},
		{Kind: core.EventVertexStarted, Name: "exporting to image"},
	}}

	opts := watchOptions()
	opts.Build = &workflow.DeployBuild{Engine: builder.Engine(), Tag: "v7"}
	opts.ImageIsPublic = func(context.Context, string) (bool, error) { return false, nil }

	if err := executeDeploy(t.Context(), out, api, buildDeployInput(t), opts); err != nil {
		t.Fatalf("executeDeploy() error = %v", err)
	}

	for _, want := range []string{
		"Building the image", "[1/3] FROM alpine", "Pushing the image: ghcr.io/acme/api:v7@sha256:",
		"musher registry-credential create ghcr.io",
	} {
		if !strings.Contains(stderr.String(), want) {
			t.Errorf("stderr missing %q:\n%s", want, stderr.String())
		}
	}

	if strings.Contains(stdout.String(), "Building") {
		t.Errorf("stdout = %q, want only the answer", stdout.String())
	}
}

func TestDeployRegistryWarningSuppressedByACredential(t *testing.T) {
	t.Parallel()

	api := &recordingAPI{Platform: projecttest.Settled(), credentials: []client.RegistryCredential{{RegistryHost: "ghcr.io"}}}
	out, _, stderr := clitest.Writer(false, false)

	opts := watchOptions()
	opts.ImageIsPublic = func(context.Context, string) (bool, error) { return false, nil }

	if err := executeDeploy(t.Context(), out, api, deployInput(), opts); err != nil {
		t.Fatalf("executeDeploy() error = %v", err)
	}

	if strings.Contains(stderr.String(), "musher registry-credential create ghcr.io") {
		t.Errorf("stderr = %q, want no registry warning", stderr.String())
	}
}

func TestDeployBuildFailureIsAnExecutionError(t *testing.T) {
	t.Parallel()

	out, _, _ := clitest.Writer(false, false)

	opts := watchOptions()
	opts.Build = &workflow.DeployBuild{
		Engine: (&projecttest.Builder{Err: clierrors.Errorf("connect to buildkitd at tcp://x: refused")}).Engine(),
		Tag:    "v1",
	}

	err := executeDeploy(t.Context(), out, projecttest.Settled(), buildDeployInput(t), opts)

	var cliErr *clierrors.CLIError
	if !clierrors.As(err, &cliErr) || cliErr.Code != clierrors.ExitExecution || !strings.Contains(cliErr.Hint, "musher doctor") {
		t.Fatalf("error = %#v, want ExitExecution hinting musher doctor", err)
	}
}

func TestDeployRecipeWithoutABuilderIsAUsageError(t *testing.T) {
	t.Parallel()

	out, _, _ := clitest.Writer(false, false)

	err := executeDeploy(t.Context(), out, projecttest.Settled(), buildDeployInput(t), watchOptions())

	var cliErr *clierrors.CLIError
	if !clierrors.As(err, &cliErr) || cliErr.Code != clierrors.ExitUsage {
		t.Fatalf("error = %v, want a usage error", err)
	}
}

func TestDeployBuildOptions(t *testing.T) {
	t.Parallel()

	opts := deployBuildOptions(&deployFlags{tag: "v3"}, config.Load())
	if opts.Tag != "v3" || opts.Platform != config.DefaultBuildPlatform || opts.Engine == nil {
		t.Errorf("build options = %+v", opts)
	}
}

func TestDeployInterruptDuringABuildCancels(t *testing.T) {
	t.Parallel()

	guard := &kit.DeployInterrupt{}
	if guard.CancelBuild() {
		t.Fatal("cancelBuild() with no build running reported a cancel")
	}

	reporter := &buildAwareReporter{Reporter: workflow.NopReporter{}, guard: guard}

	reporter.Step(workflow.StepBuild, workflow.StateRunning, "")

	if !guard.CancelBuild() || !guard.Aborted() {
		t.Fatal("an interrupt during the build must abort, not detach")
	}

	guard = &kit.DeployInterrupt{}
	reporter.guard = guard

	reporter.Step(workflow.StepBuild, workflow.StateRunning, "")
	reporter.Step(workflow.StepPush, workflow.StateRunning, "")
	reporter.Step(workflow.StepPush, workflow.StateDone, "ref")

	if guard.CancelBuild() {
		t.Error("the build window must close once the push is done")
	}
}
