package workflow

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/musher-dev/musher-cli/internal/client"
	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
)

// AppInput deploys something that is published as it is: an app from the catalog, or
// a blueprint of the organization's own.
type AppInput struct {
	// ListingID is the listing to deploy, or empty for a blueprint.
	ListingID string
	// BlueprintID and Revision are the blueprint to deploy when there is no listing.
	BlueprintID string
	Revision    int
	// Name is what the catalog or the organization calls it.
	Name string
	// Parameters are the values its deploy form asks for. They can be secret,
	// so they go into no message.
	Parameters map[string]any
}

// NameTakenError means the organization has a deployment of this name.
type NameTakenError struct {
	Name string
}

func (e *NameTakenError) Error() string {
	return "a deployment named " + strconv.Quote(e.Name) + " exists"
}

// valueLocator finds a finding about a submitted value in the flag that gives
// it. The platform points into the app's blueprint, which the user is not
// changing, so anything else is shown as that.
type valueLocator struct{}

func (valueLocator) lookup(pointer string) (string, bool) {
	if rest, ok := strings.CutPrefix(pointer, "/spec/parameters"); ok {
		name, _, _ := strings.Cut(strings.TrimPrefix(rest, "/"), "/")

		return strings.TrimSpace("--param " + name), true
	}

	return strings.TrimSpace("blueprint " + pointer), true
}

// executeApp deploys what is published as it is. It only creates: a name in use
// is refused, since the platform makes a new deployment of it.
func (r *deployRun) executeApp(ctx context.Context, input *DeployInput) (*DeployResult, error) {
	environment, err := r.resolveTarget(ctx, input)
	if err != nil {
		return nil, err
	}

	r.rep.Step(StepResolve, StateDone, r.where(environment))
	r.rep.Step(StepDeploy, StateRunning, "creating the deployment")

	existing, err := r.lookup(ctx, input.Name)
	if err != nil {
		r.rep.Step(StepDeploy, StateFailed, "could not look the name up")

		return nil, err
	}

	if existing != nil {
		r.rep.Step(StepDeploy, StateFailed, "the name is in use")

		return nil, &NameTakenError{Name: input.Name}
	}

	deployment, err := r.createApp(ctx, input, environment.ID)
	if err != nil {
		r.rep.Step(StepDeploy, StateFailed, "could not create the deployment")

		return nil, appFailure(err, input.Name)
	}

	r.rep.Step(StepDeploy, StateDone, input.App.Name)

	r.revision = deployment.Spec.BlueprintVersion

	return r.conclude(ctx, &DeployResult{Replicas: input.Replicas}, deployment, environment)
}

// createApp returns the platform's own error, for appFailure to read.
//
//nolint:wrapcheck // appFailure says what failed
func (r *deployRun) createApp(ctx context.Context, input *DeployInput, environmentID string) (*client.Deployment, error) {
	app := input.App

	if app.ListingID != "" {
		return r.api.DeployListing(ctx, r.orgID, client.DeployListingInput{
			ListingID: app.ListingID, Name: input.Name, EnvironmentID: environmentID,
			Replicas: input.Replicas, Parameters: app.Parameters,
		})
	}

	return r.api.DeployBlueprint(ctx, r.orgID, client.DeployBlueprintInput{
		BlueprintID: app.BlueprintID, Revision: app.Revision, Name: input.Name, EnvironmentID: environmentID,
		Replicas: input.Replicas, Parameters: app.Parameters,
	})
}

// appFailure classifies a refused deployment.
func appFailure(err error, name string) error {
	if specErr := specErrorFrom(err, DocumentValues, valueLocator{}); specErr != nil {
		return specErr
	}

	// Someone else took the name after it was looked up.
	if isStatus(err, http.StatusConflict) && client.ProblemOf(err).Slug() == client.SlugResourceConflict {
		return &NameTakenError{Name: name}
	}

	return repoerrors.Errorf("deploy the app: %w", err)
}
