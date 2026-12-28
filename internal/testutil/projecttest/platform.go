package projecttest

import (
	"context"

	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/client/stream"
	"github.com/musher-dev/musher-cli/internal/testutil"
)

// The platform's words for how a deployment is, spelled out because test support may
// not import the use cases that name them.
const (
	phaseActive       = "ACTIVE"
	phaseProvisioning = "PROVISIONING"
	readinessReady    = "READY"
)

// Platform is the smallest workflow.DeployAPI that drives a deploy to a settled state.
//
// The command layer is tested against this rather than against an httptest
// server on purpose: cmd/ may not import net/http, and a command's job is to
// translate flags and render results, not to speak HTTP.
type Platform struct {
	Phase        string
	Readiness    string
	Endpoints    []client.Endpoint
	Failure      *client.DeploymentError
	Existing     *client.Deployment
	Validation   *client.SpecValidationResult
	ComponentErr error

	// Component is the last one that was sent.
	Component any
}

// ListOrganizations implements workflow.DeployAPI.
func (s *Platform) ListOrganizations(context.Context) ([]client.Organization, error) {
	return []client.Organization{{ID: "org-1", Name: "Acme", Handle: "acme"}}, nil
}

// ListEnvironments implements workflow.DeployAPI.
func (s *Platform) ListEnvironments(context.Context, string, string) ([]client.Environment, error) {
	return []client.Environment{{
		ID: "env-1", Slug: "production", Name: "Production",
		IsDefault: true,
	}}, nil
}

// ListComputeProfiles implements workflow.DeployAPI.
func (s *Platform) ListComputeProfiles(context.Context) ([]client.ComputeProfile, error) {
	return []client.ComputeProfile{{Slug: "general.standard.small", IsRecommended: true}}, nil
}

// GetDeploymentByName implements workflow.DeployAPI.
func (s *Platform) GetDeploymentByName(context.Context, string, string) (*client.Deployment, error) {
	if s.Existing != nil {
		return s.Existing, nil
	}

	return nil, &client.HTTPStatusError{Operation: "test", Status: 404}
}

// ValidateComponent implements workflow.DeployAPI.
func (s *Platform) ValidateComponent(context.Context, string, any, string) (*client.SpecValidationResult, error) {
	if s.Validation != nil {
		return s.Validation, nil
	}

	return &client.SpecValidationResult{Status: client.ValidationValid}, nil
}

// ComponentVersion is the one version of the one component, in a status.
func ComponentVersion(status string) *client.ComponentVersion {
	return &client.ComponentVersion{ComponentID: "cmp-1", Revision: 1, Status: status}
}

// BlueprintVersion is the one version of the one blueprint, in a status.
func BlueprintVersion(status string) *client.BlueprintVersion {
	return &client.BlueprintVersion{BlueprintID: "bp-1", Revision: 1, Status: status}
}

// ListComponentsBySlug implements workflow.DeployAPI.
func (s *Platform) ListComponentsBySlug(context.Context, string, string) ([]client.Component, error) {
	return nil, nil
}

// CreateComponent implements workflow.DeployAPI.
func (s *Platform) CreateComponent(
	_ context.Context, _, _ string, doc any,
) (*client.ComponentVersion, error) {
	if s.ComponentErr != nil {
		return nil, s.ComponentErr
	}

	s.Component = doc

	return ComponentVersion(client.VersionStatusDraft), nil
}

// LatestComponentRevision implements workflow.DeployAPI.
func (s *Platform) LatestComponentRevision(context.Context, string) (*client.VersionSummary, error) {
	return nil, nil //nolint:nilnil // "no revisions yet" is the contract's answer for an empty lineage
}

// GetComponentVersion implements workflow.DeployAPI.
func (s *Platform) GetComponentVersion(context.Context, string, int) (*client.ComponentVersion, error) {
	return ComponentVersion(client.VersionStatusPublished), nil
}

// CreateComponentVersion implements workflow.DeployAPI.
func (s *Platform) CreateComponentVersion(
	context.Context, string, any,
) (*client.ComponentVersion, error) {
	return ComponentVersion(client.VersionStatusDraft), nil
}

// ReplaceComponentVersion implements workflow.DeployAPI.
func (s *Platform) ReplaceComponentVersion(
	context.Context, string, int, any, *int,
) (*client.ComponentVersion, error) {
	return ComponentVersion(client.VersionStatusDraft), nil
}

// PublishComponentVersion implements workflow.DeployAPI.
func (s *Platform) PublishComponentVersion(context.Context, string, int) (*client.ComponentVersion, error) {
	return ComponentVersion(client.VersionStatusPublished), nil
}

// ListBlueprintsBySlug implements workflow.DeployAPI.
func (s *Platform) ListBlueprintsBySlug(context.Context, string, string) ([]client.Blueprint, error) {
	return nil, nil
}

// statusUnprocessable is HTTP 422, spelled out as [404] is.
const statusUnprocessable = 422

// CreateBlueprint refuses a public endpoint without a readiness probe, as the
// platform does when the blueprint is published.
func (s *Platform) CreateBlueprint(
	_ context.Context, _, _ string, doc any,
) (*client.BlueprintVersion, error) {
	if pointer := testutil.UnreadyExposure(doc, func(string, int) any { return s.Component }); pointer != "" {
		return nil, &client.HTTPStatusError{Operation: "test", Status: statusUnprocessable, Problem: &client.Problem{
			Type: "/errors/" + client.SlugSpecDocumentInvalid, Status: statusUnprocessable,
			Errors: []client.ProblemItem{{Pointer: pointer, Code: testutil.ReadinessRequired, Severity: "ERROR"}},
		}}
	}

	return BlueprintVersion(client.VersionStatusDraft), nil
}

// LatestBlueprintRevision implements workflow.DeployAPI.
func (s *Platform) LatestBlueprintRevision(context.Context, string) (*client.VersionSummary, error) {
	return nil, nil //nolint:nilnil // "no revisions yet" is the contract's answer for an empty lineage
}

// GetBlueprintVersion implements workflow.DeployAPI.
func (s *Platform) GetBlueprintVersion(context.Context, string, int) (*client.BlueprintVersion, error) {
	return BlueprintVersion(client.VersionStatusPublished), nil
}

// CreateBlueprintVersion implements workflow.DeployAPI.
func (s *Platform) CreateBlueprintVersion(
	context.Context, string, any,
) (*client.BlueprintVersion, error) {
	return BlueprintVersion(client.VersionStatusDraft), nil
}

// ReplaceBlueprintVersion implements workflow.DeployAPI.
func (s *Platform) ReplaceBlueprintVersion(
	context.Context, string, int, any, *int,
) (*client.BlueprintVersion, error) {
	return BlueprintVersion(client.VersionStatusDraft), nil
}

// PublishBlueprintVersion implements workflow.DeployAPI.
func (s *Platform) PublishBlueprintVersion(context.Context, string, int) (*client.BlueprintVersion, error) {
	return BlueprintVersion(client.VersionStatusPublished), nil
}

// DeployBlueprint implements workflow.DeployAPI.
func (s *Platform) DeployBlueprint(
	_ context.Context, _ string, input client.DeployBlueprintInput,
) (*client.Deployment, error) {
	return &client.Deployment{
		Metadata: client.DeploymentMetadata{ID: "dep-1", Name: input.Name},
		Status:   client.DeploymentStatus{Phase: phaseProvisioning},
	}, nil
}

// DeployListing implements workflow.DeployAPI.
func (s *Platform) DeployListing(
	_ context.Context, _ string, input client.DeployListingInput,
) (*client.Deployment, error) {
	return &client.Deployment{
		Metadata: client.DeploymentMetadata{ID: "dep-1", Name: input.Name},
		Status:   client.DeploymentStatus{Phase: phaseProvisioning},
	}, nil
}

// UpdateDeployment implements workflow.DeployAPI.
func (s *Platform) UpdateDeployment(
	_ context.Context, id string, _ client.DeploymentUpdateInput,
) (*client.Deployment, error) {
	return &client.Deployment{Metadata: client.DeploymentMetadata{ID: id, Name: "api"}}, nil
}

// ListReplicas implements workflow.DeployAPI.
func (s *Platform) ListReplicas(context.Context, string) ([]client.ReplicaGroup, error) {
	return nil, nil
}

// DeploymentAction implements workflow.DeployAPI.
func (s *Platform) DeploymentAction(
	_ context.Context, id, _, _ string,
) (*client.Deployment, error) {
	return &client.Deployment{Metadata: client.DeploymentMetadata{ID: id, Name: "api"}}, nil
}

// GetDeployment implements workflow.DeployAPI.
func (s *Platform) GetDeployment(context.Context, string) (*client.Deployment, error) {
	return &client.Deployment{
		Metadata: client.DeploymentMetadata{ID: "dep-1", Name: "api"},
		Status: client.DeploymentStatus{
			Phase: s.Phase, Readiness: s.Readiness, Health: "HEALTHY",
			Error:          s.Failure,
			AllowedActions: client.AllowedActions{{Action: "RETRY", IsAllowed: true}},
		},
	}, nil
}

// ListEndpoints implements workflow.DeployAPI.
func (s *Platform) ListEndpoints(context.Context, string, string) ([]client.Endpoint, error) {
	return s.Endpoints, nil
}

// ListActivity implements workflow.DeployAPI.
func (s *Platform) ListActivity(
	context.Context, string, int, string,
) (*client.Page[client.Activity], error) {
	return &client.Page[client.Activity]{}, nil
}

// DeploymentEvents implements workflow.DeployAPI.
func (s *Platform) DeploymentEvents(string) (stream.Minter, stream.Opener) { return nil, nil }

// Settled is a platform where a deploy ends with everything running.
func Settled() *Platform {
	return &Platform{
		Phase:     phaseActive,
		Readiness: readinessReady,
		Endpoints: LiveEndpoint(),
	}
}

// LiveEndpoint is the one public endpoint of a deployment that serves.
func LiveEndpoint() []client.Endpoint {
	return []client.Endpoint{{
		PublicURL:  "https://api.acme.dev",
		Visibility: client.VisibilityPublic,
		State:      client.EndpointStateActive,
	}}
}
