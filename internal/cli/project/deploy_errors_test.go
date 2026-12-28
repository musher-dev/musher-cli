package project

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/config"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/testutil/projecttest"
	"github.com/musher-dev/musher-cli/internal/workflow"
)

func TestDeployOptionsCarriesForce(t *testing.T) {
	t.Parallel()

	cmd := NewDeploy()
	flags := &deployFlags{waitFor: "ready", force: true}

	opts, err := deployOptions(cmd, flags, config.Load())
	if err != nil || !opts.Force {
		t.Fatalf("deployOptions() = %+v, %v; want Force", opts, err)
	}
}

func TestExecuteDeployRendersLocatedSpecDiagnostics(t *testing.T) {
	t.Parallel()

	api := projecttest.Settled()
	api.Validation = &client.SpecValidationResult{
		Status: client.ValidationInvalid,
		Diagnostics: []client.SpecDiagnostic{{
			Pointer: "/spec/workload/endpoints/http/targetPort", Code: "ERR_INVALID_VALUE",
			Message: "must be at most 65535", Severity: client.SeverityError,
		}},
	}

	out, stdout, _ := clitest.Writer(false, false)

	err := executeDeploy(t.Context(), out, api, deployInput(), watchOptions())

	var cliErr *clierrors.CLIError
	if !errors.As(err, &cliErr) || cliErr.Code != clierrors.ExitInvalidSpec {
		t.Fatalf("error = %v, want ExitInvalidSpec", err)
	}

	if details := strings.Join(cliErr.Details, "\n"); !strings.Contains(details, "--port: must be at most 65535 [ERR_INVALID_VALUE]") {
		t.Errorf("details = %q, want the located diagnostic", details)
	}

	if stdout.Len() != 0 {
		t.Errorf("stdout = %q, want nothing on a failed deploy", stdout.String())
	}
}

func TestExecuteDeployRefusesAForeignDeployment(t *testing.T) {
	t.Parallel()

	api := projecttest.Settled()
	api.Existing = &client.Deployment{
		Metadata: client.DeploymentMetadata{ID: "dep-9", Name: "api"},
		Spec:     client.DeploymentSpec{BlueprintID: "bp-other"},
	}

	out, _, _ := clitest.Writer(false, false)

	err := executeDeploy(t.Context(), out, api, deployInput(), watchOptions())

	var cliErr *clierrors.CLIError
	if !errors.As(err, &cliErr) || cliErr.Code != clierrors.ExitConflict ||
		cliErr.ErrorCode != "ERR-DEPLOY-FOREIGN-BLUEPRINT" || !strings.Contains(cliErr.Hint, "another name") {
		t.Fatalf("error = %+v, want a foreign-blueprint conflict with a hint", err)
	}
}

func TestDeployPayloadCarriesTheRevision(t *testing.T) {
	t.Parallel()

	out, stdout, _ := clitest.Writer(false, true)

	if err := writeDeployAnswer(out, &workflow.DeployResult{
		DeploymentID: "dep-1", Name: "api", Revision: 4, Unchanged: true,
	}); err != nil {
		t.Fatalf("writeDeployAnswer() error = %v", err)
	}

	var payload map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &payload); err != nil {
		t.Fatalf("stdout is not JSON: %v", err)
	}

	if payload["revision"] != float64(4) || payload["unchanged"] != true {
		t.Errorf("payload = %v", payload)
	}
}

func TestStepLabelsCoverTheBuildSteps(t *testing.T) {
	t.Parallel()

	for _, step := range []string{workflow.StepBuild, workflow.StepPush, workflow.StepVerify} {
		if stepLabels[step] == "" {
			t.Errorf("step %q has no label", step)
		}
	}
}
