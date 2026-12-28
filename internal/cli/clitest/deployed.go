package clitest

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/platform"
	"github.com/musher-dev/musher-cli/internal/safeio"
)

const (
	// DeploymentID is the ID of the deployment of a Deployed.
	DeploymentID = "0192f3a4-5b6c-7d8e-9fa0-b1c2d3e4f5a6"
	// ReplicaID is the ID of its replica.
	ReplicaID = "0192f3a4-5b6c-7d8e-9fa0-000000000001"
)

// Deployed is an organization with one deployment, api.
type Deployed struct {
	platform.API

	Status client.DeploymentStatus
}

// Running is a Deployed whose deployment is up.
func Running() *Deployed {
	return &Deployed{Status: client.DeploymentStatus{
		Phase: platform.PhaseActive, Readiness: platform.ReadinessReady,
		AllowedActions: client.AllowedActions{{Action: "CANCEL", Reason: "It is live"}, {Action: "SUSPEND", IsAllowed: true}},
	}}
}

// ListOrganizations is Acme alone.
func (*Deployed) ListOrganizations(context.Context) ([]client.Organization, error) {
	return []client.Organization{{ID: "org-1", Handle: "acme", Name: "Acme"}}, nil
}

// ListEnvironments is Production alone.
func (*Deployed) ListEnvironments(context.Context, string, string) ([]client.Environment, error) {
	return []client.Environment{{ID: "env-1", Name: "Production"}}, nil
}

// GetDeployment is api, whatever is asked for.
func (d *Deployed) GetDeployment(context.Context, string) (*client.Deployment, error) {
	return &client.Deployment{
		Metadata: client.DeploymentMetadata{ID: DeploymentID, Name: "api", OrganizationID: "org-1"},
		Spec:     client.DeploymentSpec{EnvironmentID: "env-1", BlueprintID: "bp-1", BlueprintVersion: 3},
		Status:   d.Status,
	}, nil
}

// GetDeploymentByName is api, whatever is asked for.
func (d *Deployed) GetDeploymentByName(ctx context.Context, _, _ string) (*client.Deployment, error) {
	return d.GetDeployment(ctx, DeploymentID)
}

// InProject runs the test in a project whose deployment is slug.
func InProject(t *testing.T, slug string) {
	t.Helper()

	root := t.TempDir()

	for name, content := range map[string]string{
		".git/HEAD":           "ref",
		".musher/config.yaml": "specVersion: v2\nkind: PROJECT\nmetadata: {slug: " + slug + "}\nspec: {}\n",
	} {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := safeio.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := safeio.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	t.Chdir(root)
}

// LiveEndpoint is the one public endpoint of a deployment that serves.
func LiveEndpoint() []client.Endpoint {
	return []client.Endpoint{{
		PublicURL:  "https://api.acme.dev",
		Visibility: client.VisibilityPublic,
		State:      client.EndpointStateActive,
	}}
}
