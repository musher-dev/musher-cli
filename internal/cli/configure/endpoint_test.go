package configure

import (
	"context"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// fakeEndpoints is the deployment api with a few endpoints.
type fakeEndpoints struct {
	*clitest.Deployed
	clitest.Recorder
}

func someEndpoints() *fakeEndpoints { return &fakeEndpoints{Deployed: clitest.Running()} }

func (*fakeEndpoints) ListEndpoints(context.Context, string, string) ([]client.Endpoint, error) {
	return []client.Endpoint{
		{
			ID: "ep-1", Node: "web", Name: "http", PublicURL: "web.example.app", PublicScheme: "https", Protocol: "HTTPS",
			Visibility: "PUBLIC", State: "ACTIVE", ServingStatus: "SERVING",
			Access: &client.EndpointAccess{Mode: "RESTRICTED", AllowedViewers: "DEPLOYMENT_MANAGERS"},
		},
		{ID: "ep-2", Node: "site", Name: "http", PublicURL: "site.example.app", PublicScheme: "https", Access: &client.EndpointAccess{Mode: "OPEN"}},
		{ID: "ep-3", Node: "db", Name: "postgres", PrivateAddress: "db.internal:5432", Protocol: "TCP", Visibility: "PRIVATE"},
	}, nil
}

func (f *fakeEndpoints) GetEndpoint(ctx context.Context, _, id string) (*client.Endpoint, error) {
	if id != clitest.ReplicaID {
		return nil, &client.HTTPStatusError{Operation: "test", Status: 404}
	}

	all, _ := f.ListEndpoints(ctx, "", "")

	return &all[0], nil
}

func (f *fakeEndpoints) SetEndpointViewers(ctx context.Context, _, id, viewers string) (*client.Endpoint, error) {
	endpoint, _ := f.GetEndpoint(ctx, "", clitest.ReplicaID)
	endpoint.Access.AllowedViewers = viewers

	f.Record("%s viewers %s", id, viewers)

	return endpoint, f.Refuse
}

func (f *fakeEndpoints) SetEndpointPreview(_ context.Context, _, id string, enabled bool) (*client.EndpointPreview, error) {
	f.Record("%s preview %v", id, enabled)

	return &client.EndpointPreview{IsCaptureEnabled: enabled, StatusReason: "SignInRequired"}, f.Refuse
}

func TestEndpointRead(t *testing.T) {
	clitest.InProject(t, "api")

	stdout, _, err := runAgainst(t, someEndpoints(), "endpoint", "list")
	if err != nil {
		t.Fatal(err)
	}

	clitest.WantAll(t, stdout,
		"web/http", "https://web.example.app", "its managers, who sign in", "SERVING",
		"everybody", "db.internal:5432", "only the app")

	for _, name := range []string{"web", "web/http", "web.example.app", "https://web.example.app", "ep-1"} {
		stdout, _, err = runAgainst(t, someEndpoints(), "endpoint", "get", name, "--deployment", "api", "--json")
		if err != nil {
			t.Fatal(err)
		}

		clitest.WantAll(t, stdout, `"id":"ep-1","name":"web/http"`, `"url":"https://web.example.app"`)
	}

	stdout, _, err = runAgainst(t, someEndpoints(), "endpoint", "get", "postgres")
	if err != nil {
		t.Fatal(err)
	}

	clitest.WantAll(t, stdout, "db/postgres", "db.internal:5432")
}

func TestEndpointByIDNeedsNoDeployment(t *testing.T) {
	t.Chdir(t.TempDir())

	stdout, _, err := runAgainst(t, someEndpoints(), "endpoint", "get", clitest.ReplicaID)
	if err != nil {
		t.Fatal(err)
	}

	clitest.WantAll(t, stdout, "web/http")

	_, _, err = runAgainst(t, someEndpoints(), "endpoint", "get", clitest.DeploymentID)
	clitest.ExitError(t, err, clierrors.ExitNotFound)
}

func TestEndpointChanges(t *testing.T) {
	clitest.WantChanges(t, runAgainst, someEndpoints, map[string]string{
		"endpoint update web --deployment api --allow members":   "ep-1 viewers ORGANIZATION_MEMBERS",
		"endpoint update web --deployment api --allow managers":  "ep-1 viewers DEPLOYMENT_MANAGERS",
		"endpoint update site --deployment api --preview off":    "ep-2 preview false",
		"endpoint update " + clitest.ReplicaID + " --preview on": "ep-1 preview true",
	})
}

func TestEndpointRefusals(t *testing.T) {
	clitest.WantRefusals(t, runAgainst, someEndpoints, map[string]int{
		"endpoint update web --deployment api":                              clierrors.ExitUsage,
		"endpoint update web --deployment api --allow everybody":            clierrors.ExitUsage,
		"endpoint update web --deployment api --preview maybe":              clierrors.ExitUsage,
		"endpoint update web --deployment api --preview on --allow members": clierrors.ExitUsage,
		"endpoint update site --deployment api --allow members":             clierrors.ExitConflict,
		"endpoint update db --deployment api --allow members":               clierrors.ExitConflict,
		"endpoint update http --deployment api --allow members":             clierrors.ExitUsage,
		"endpoint update nothing --deployment api --allow members":          clierrors.ExitNotFound,
	})
}

func TestEndpointChangeSaysWhatItMeans(t *testing.T) {
	for args, want := range map[string]string{
		"--allow members": "web/http can now be opened by members who sign in",
		"--preview off":   "deleted the last one",
		"--preview on":    "It takes none now: the endpoint asks for a sign-in",
	} {
		_, stderr, err := runAgainst(t, someEndpoints(), append([]string{"endpoint", "update", "web", "--deployment", "api"}, strings.Fields(args)...)...)
		if err != nil {
			t.Fatal(err)
		}

		clitest.WantAll(t, stderr, want)
	}
}
