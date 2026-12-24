package workflow_test

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/platform"
	"github.com/musher-dev/musher-cli/internal/workflow"
)

func (f *fakeAPI) DeployListing(
	_ context.Context, _ string, input client.DeployListingInput,
) (*client.Deployment, error) {
	f.record("DeployListing")

	f.mu.Lock()
	f.listings = append(f.listings, input)
	f.mu.Unlock()

	if f.createDeploymentErr != nil {
		return nil, f.createDeploymentErr
	}

	return &client.Deployment{
		Metadata: client.DeploymentMetadata{ID: "dep-1", Name: input.Name},
		Spec:     client.DeploymentSpec{BlueprintID: "bp-9", BlueprintVersion: 3},
		Status:   client.DeploymentStatus{Phase: platform.PhaseProvisioning},
	}, nil
}

func listingInput() workflow.DeployInput {
	return workflow.DeployInput{
		Name: "n8n",
		App: &workflow.AppInput{
			ListingID: "listing-1", Name: "n8n", Parameters: map[string]any{"adminEmail": "a@example.com"},
		},
	}
}

func TestDeployListingCreatesAndSettles(t *testing.T) {
	t.Parallel()

	api := baseAPI()
	api.states = []*client.Deployment{deployment(platform.PhaseActive, platform.ReadinessReady)}
	api.endpoints = [][]client.Endpoint{liveEndpoints()}

	result, err := workflow.Deploy(t.Context(), api, nil, listingInput(), pollOptions(newFakeClock()))
	if err != nil {
		t.Fatalf("Deploy() error = %v", err)
	}

	if result.Outcome != platform.OutcomeSucceeded || result.URL == "" || result.Revision != 3 {
		t.Errorf("result = %+v", result)
	}

	if len(api.listings) != 1 || api.listings[0].ListingID != "listing-1" ||
		api.listings[0].EnvironmentID != "env-prod" || api.listings[0].Parameters["adminEmail"] != "a@example.com" {
		t.Errorf("sent = %+v", api.listings)
	}

	// It publishes nothing of its own.
	for _, call := range api.recorded() {
		if strings.Contains(call, "Component") || strings.Contains(call, "Blueprint") {
			t.Errorf("called %s", call)
		}
	}
}

func TestDeployListingRefusesANameInUse(t *testing.T) {
	t.Parallel()

	var taken *workflow.NameTakenError

	api := baseAPI()
	api.existing = deployment(platform.PhaseActive, platform.ReadinessReady)

	_, err := workflow.Deploy(t.Context(), api, nil, listingInput(), pollOptions(newFakeClock()))
	if !errors.As(err, &taken) || slices.Contains(api.recorded(), "DeployListing") {
		t.Errorf("err = %v, calls = %v, want a refusal before any write", err, api.recorded())
	}

	raced := baseAPI()
	raced.createDeploymentErr = problemError(http.StatusConflict, client.SlugResourceConflict, nil)

	_, err = workflow.Deploy(t.Context(), raced, nil, listingInput(), pollOptions(newFakeClock()))
	if !errors.As(err, &taken) {
		t.Errorf("err = %v, want the name taken by another deploy", err)
	}
}

func TestDeployListingNamesTheFlagOfARefusedValue(t *testing.T) {
	t.Parallel()

	api := baseAPI()
	api.createDeploymentErr = &client.HTTPStatusError{
		Status: http.StatusUnprocessableEntity,
		Problem: &client.Problem{
			Type: "/errors/" + client.SlugResolutionInvalid,
			Errors: []client.ProblemItem{
				{Pointer: "/spec/parameters/adminEmail", Code: "ERR_VALUE_CONSTRAINT", Message: "is not an email"},
				{Pointer: "/spec/parameters", Code: "ERR_UNKNOWN_PARAMETER", Message: "names no declared parameter"},
				{Pointer: "/spec/nodes/web/bindings/llm", Code: "ERR_UNBOUND", Message: "no connection answers"},
			},
		},
	}

	_, err := workflow.Deploy(t.Context(), api, nil, listingInput(), pollOptions(newFakeClock()))

	var specErr *workflow.SpecError
	if !errors.As(err, &specErr) || specErr.Document != workflow.DocumentValues {
		t.Fatalf("err = %v, want a SpecError about the listing", err)
	}

	lines := strings.Join(specErr.Lines(), "\n")
	for _, want := range []string{
		"--param adminEmail: is not an email", "--param: names no declared parameter",
		"blueprint /spec/nodes/web/bindings/llm: no connection answers",
	} {
		if !strings.Contains(lines, want) {
			t.Errorf("lines = %s, want %q", lines, want)
		}
	}
}

func TestDeployBlueprintCreatesFromTheOrganizationsOwn(t *testing.T) {
	t.Parallel()

	api := baseAPI()
	api.states = []*client.Deployment{deployment(platform.PhaseActive, platform.ReadinessReady)}
	api.endpoints = [][]client.Endpoint{liveEndpoints()}

	input := workflow.DeployInput{Name: "shop-2", App: &workflow.AppInput{
		BlueprintID: "bp-1", Revision: 4, Name: "shop", Parameters: map[string]any{"size": 2},
	}}

	if _, err := workflow.Deploy(t.Context(), api, nil, input, pollOptions(newFakeClock())); err != nil {
		t.Fatalf("Deploy() error = %v", err)
	}

	if len(api.listings) != 0 || len(api.deployedInputs) != 1 {
		t.Fatalf("listings = %+v, blueprints = %+v", api.listings, api.deployedInputs)
	}

	sent := api.deployedInputs[0]
	if sent.BlueprintID != "bp-1" || sent.Revision != 4 || sent.Name != "shop-2" || sent.EnvironmentID != "env-prod" ||
		sent.Parameters["size"] != 2 {
		t.Errorf("sent = %+v", sent)
	}
}
