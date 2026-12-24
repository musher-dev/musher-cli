package workflow

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/musher-dev/musher-cli/internal/client"
	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
)

// ListingInput deploys an app from the catalog as it is.
type ListingInput struct {
	ID string
	// Name is what the catalog calls it.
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

// listingLocator finds a finding about a submitted value in the flag that
// gives it. The platform points into the listing's blueprint, which the user
// did not write, so anything else is shown as that.
type listingLocator struct{}

func (listingLocator) lookup(pointer string) (string, bool) {
	if rest, ok := strings.CutPrefix(pointer, "/spec/parameters"); ok {
		name, _, _ := strings.Cut(strings.TrimPrefix(rest, "/"), "/")

		return strings.TrimSpace("--param " + name), true
	}

	return strings.TrimSpace("listing " + pointer), true
}

// executeListing deploys an app from the catalog. It only creates: a name in
// use is refused, since the platform clones a listing into a new deployment.
func (r *deployRun) executeListing(ctx context.Context, input *DeployInput) (*DeployResult, error) {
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

	deployment, err := r.api.DeployListing(ctx, r.orgID, client.DeployListingInput{
		ListingID:     input.Listing.ID,
		Name:          input.Name,
		EnvironmentID: environment.ID,
		Replicas:      input.Replicas,
		Parameters:    input.Listing.Parameters,
	})
	if err != nil {
		r.rep.Step(StepDeploy, StateFailed, "could not create the deployment")

		return nil, listingFailure(err, input.Name)
	}

	r.rep.Step(StepDeploy, StateDone, input.Listing.Name)

	r.revision = deployment.Spec.BlueprintVersion

	return r.conclude(ctx, &DeployResult{Replicas: input.Replicas}, deployment, environment)
}

// listingFailure classifies a refused clone.
func listingFailure(err error, name string) error {
	if specErr := specErrorFrom(err, DocumentListing, listingLocator{}); specErr != nil {
		return specErr
	}

	// Someone else took the name after it was looked up.
	if isStatus(err, http.StatusConflict) && client.ProblemOf(err).Slug() == client.SlugResourceConflict {
		return &NameTakenError{Name: name}
	}

	return repoerrors.Errorf("deploy the listing: %w", err)
}
