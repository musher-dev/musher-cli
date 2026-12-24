package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/client/stream"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// fakeReader scripts the platform API's reads.
//
// The read commands are tested against this rather than an httptest server
// because cmd/ may not import net/http: what a command owns is the translation
// from an API answer to an exit code and a rendering, not the HTTP itself.
type fakeReader struct {
	orgs         []client.Organization
	environments []client.Environment
	deployments  []client.Deployment
	byName       *client.Deployment
	byNameErr    error
	endpoints    []client.Endpoint
	replicas     []client.ReplicaGroup
	logs         []client.LogEntry

	orgsErr        error
	environmentErr error
	listErr        error
	replicasErr    error
	logsErr        error

	nameLookups int
	// states, when set, is served one entry per byName lookup after the first.
	states []*client.Deployment
}

func (f *fakeReader) ListOrganizations(context.Context) ([]client.Organization, error) {
	return f.orgs, f.orgsErr
}

func (f *fakeReader) ListEnvironments(context.Context, string, string) ([]client.Environment, error) {
	return f.environments, f.environmentErr
}

func (f *fakeReader) ListDeployments(
	context.Context, string, client.DeploymentFilter, int, string,
) (*client.Page[client.Deployment], error) {
	if f.listErr != nil {
		return nil, f.listErr
	}

	return &client.Page[client.Deployment]{Data: f.deployments}, nil
}

func (f *fakeReader) GetDeploymentByName(context.Context, string, string) (*client.Deployment, error) {
	if f.byNameErr != nil {
		return nil, f.byNameErr
	}

	if len(f.states) > 0 {
		index := min(f.nameLookups, len(f.states)-1)
		f.nameLookups++

		return f.states[index], nil
	}

	return f.byName, nil
}

func (f *fakeReader) ListEndpoints(context.Context, string, string) ([]client.Endpoint, error) {
	return f.endpoints, nil
}

func (f *fakeReader) ListReplicas(context.Context, string) ([]client.ReplicaGroup, error) {
	return f.replicas, f.replicasErr
}

func (f *fakeReader) ListLogEntries(
	context.Context, string, string, int,
) (*client.Page[client.LogEntry], error) {
	if f.logsErr != nil {
		return nil, f.logsErr
	}

	return &client.Page[client.LogEntry]{Data: f.logs}, nil
}

func (f *fakeReader) DeploymentLogs(string) (stream.Minter, stream.Opener) { return nil, nil }

func oneOrg() []client.Organization {
	return []client.Organization{{ID: "org-1", Name: "Acme", Handle: "acme"}}
}

func TestOrDashAndFormatTimestamp(t *testing.T) {
	t.Parallel()

	if orDash("  ") != emptyCell || orDash("x") != "x" {
		t.Error("orDash is wrong")
	}

	if formatTimestamp(time.Time{}) != "" {
		t.Error("the zero time must render as empty")
	}

	when := time.Date(2026, 4, 1, 10, 0, 0, 0, time.UTC)
	if formatTimestamp(when) != "2026-04-01T10:00:00Z" {
		t.Errorf("formatTimestamp() = %q", formatTimestamp(when))
	}
}

// TestReadCommandsRequireCredentials pins the first thing every read command
// does: without a credential it must fail with the auth exit code rather than
// with a confusing network error.
func TestReadCommandsRequireCredentials(t *testing.T) {
	for _, args := range [][]string{
		{"deployment", "list"},
		{"deployment", "status", "api"},
		{"deployment", "logs", "api"},
		{"status", "api"},
		{"logs", "api"},
		{"deploy", "api", "--image", "ghcr.io/acme/api:v1", "--yes"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			t.Setenv("MUSHER_API_URL", "http://127.0.0.1:1")
			t.Setenv("MUSHER_API_KEY", "")
			t.Setenv("MUSHER_CONFIG_HOME", t.TempDir())

			root := newRootCmd()
			root.SilenceErrors = true
			root.SilenceUsage = true
			root.SetOut(&bytes.Buffer{})
			root.SetErr(&bytes.Buffer{})
			root.SetArgs(args)

			err := root.Execute()
			if err == nil {
				t.Fatalf("%v without credentials should fail", args)
			}

			var cliErr *clierrors.CLIError
			if !clierrors.As(err, &cliErr) || cliErr.Code != clierrors.ExitAuth {
				t.Fatalf("err = %v, want an auth CLIError", err)
			}
		})
	}
}
