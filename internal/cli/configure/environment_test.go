package configure

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// fakeEnvironments is an organization with environments.
type fakeEnvironments struct {
	clitest.Acme
	clitest.Recorder

	all []client.Environment
}

func someEnvironments() *fakeEnvironments {
	return &fakeEnvironments{all: []client.Environment{
		{ID: "env-1", Slug: "production", Name: "Production", IsDefault: true, Status: "ACTIVE", OrganizationID: "org-1"},
		{ID: "env-2", Slug: "staging", Name: "Staging", Status: "ACTIVE", DeploymentCount: 2, OrganizationID: "org-1"},
		{ID: "env-3", Slug: "preview", Name: "Preview", Status: "ACTIVE", OrganizationID: "org-1"},
		{ID: "env-4", Slug: "old", Name: "Preview", Status: "ARCHIVED", OrganizationID: "org-1"},
		{ID: clitest.DeploymentID, Slug: "elsewhere", Name: "Elsewhere", Status: "ACTIVE", OrganizationID: "org-2"},
	}}
}

func (f *fakeEnvironments) ListEnvironments(_ context.Context, orgID, status string) ([]client.Environment, error) {
	return slices.DeleteFunc(slices.Clone(f.all), func(e client.Environment) bool {
		return e.OrganizationID != orgID || (status == client.EnvironmentStatusActive && e.Status != status)
	}), nil
}

func (f *fakeEnvironments) ListEnvironmentsPage(
	ctx context.Context, orgID, status string, _ int, _ string,
) (*client.Page[client.Environment], error) {
	all, err := f.ListEnvironments(ctx, orgID, status)

	return &client.Page[client.Environment]{Data: all}, err
}

func (f *fakeEnvironments) GetEnvironment(_ context.Context, id string) (*client.Environment, error) {
	index := slices.IndexFunc(f.all, func(e client.Environment) bool { return e.ID == id })
	if index < 0 {
		return nil, &client.HTTPStatusError{Operation: "test", Status: 404}
	}

	return &f.all[index], nil
}

func (f *fakeEnvironments) change(id, format string, args ...any) (*client.Environment, error) {
	f.Record(id+" "+format, args...)

	if f.Refuse != nil {
		return nil, f.Refuse
	}

	return f.GetEnvironment(context.Background(), id)
}

func (f *fakeEnvironments) CreateEnvironment(
	_ context.Context, orgID string, input client.CreateEnvironmentInput,
) (*client.Environment, error) {
	f.Record("%s create %+v", orgID, input)

	return &client.Environment{ID: "env-9", Slug: input.Slug, Name: input.Name, IsDefault: input.IsDefault}, f.Refuse
}

func (f *fakeEnvironments) RenameEnvironment(_ context.Context, id, name string) (*client.Environment, error) {
	return f.change(id, "rename %s", name)
}

func (f *fakeEnvironments) MarkEnvironmentAsDefault(_ context.Context, id string) (*client.Environment, error) {
	return f.change(id, "default")
}

func (f *fakeEnvironments) ArchiveEnvironment(_ context.Context, id, reason string) (*client.Environment, error) {
	return f.change(id, "archive %q", reason)
}

func TestEnvironmentList(t *testing.T) {
	stdout, _, err := runAgainst(t, someEnvironments(), "environment", "list")
	if err != nil {
		t.Fatal(err)
	}

	clitest.WantAll(t, stdout, "SLUG", "production  Production  yes", "staging     Staging     no       2")
	clitest.WantNone(t, stdout, "old")

	stdout, _, err = runAgainst(t, someEnvironments(), "environment", "list", "--archived", "--json")
	if err != nil {
		t.Fatal(err)
	}

	clitest.WantAll(t, stdout, `{"data":[{"id":"env-1","slug":"production"`, `"slug":"old"`, `"meta":`)
}

func TestEnvironmentGet(t *testing.T) {
	stdout, _, err := runAgainst(t, someEnvironments(), "environment", "get", "staging")
	if err != nil {
		t.Fatal(err)
	}

	clitest.WantAll(t, stdout, "Slug:", "staging", "env-2")

	// The active one wins over an archived one of the same name.
	stdout, _, err = runAgainst(t, someEnvironments(), "environment", "get", "Preview", "--json")
	if err != nil {
		t.Fatal(err)
	}

	clitest.WantAll(t, stdout, `"id":"env-3"`)

	// An archived one can still be read, and one of another organization cannot.
	if _, _, err = runAgainst(t, someEnvironments(), "environment", "get", "old"); err != nil {
		t.Error(err)
	}

	_, _, err = runAgainst(t, someEnvironments(), "environment", "get", clitest.DeploymentID)
	clitest.ExitError(t, err, clierrors.ExitNotFound)
}

func TestEnvironmentChanges(t *testing.T) {
	clitest.WantChanges(t, runAgainst, someEnvironments, map[string]string{
		"environment create qa":                             "org-1 create {Slug:qa Name:qa IsDefault:false}",
		"environment create qa --name Tests --default":      "org-1 create {Slug:qa Name:Tests IsDefault:true}",
		"environment update staging --name Live":            "env-2 rename Live",
		"environment update Staging --default":              "env-2 default",
		"environment archive preview --yes":                 `env-3 archive "Asked for with the musher CLI"`,
		"environment archive preview --yes --reason Unused": `env-3 archive "Unused"`,
	})
}

func TestEnvironmentRefusals(t *testing.T) {
	clitest.WantRefusals(t, runAgainst, someEnvironments, map[string]int{
		"environment create Staging!":                   clierrors.ExitUsage,
		"environment update staging":                    clierrors.ExitUsage,
		"environment update staging --default --name x": clierrors.ExitUsage,
		"environment update old --name x":               clierrors.ExitConflict,
		"environment update nothing --name x":           clierrors.ExitNotFound,
		"environment archive staging --yes":             clierrors.ExitConflict,
		"environment archive old --yes":                 clierrors.ExitConflict,
		"environment archive preview":                   clierrors.ExitConfirmation,
		"environment archive":                           clierrors.ExitUsage,
	})
}

func TestEnvironmentArchiveOfTheLastOne(t *testing.T) {
	api := someEnvironments()
	api.Refuse = &client.HTTPStatusError{Operation: "test", Status: 409}

	_, _, err := runAgainst(t, api, "environment", "archive", "production", "--yes")
	if cliErr := clitest.ExitError(t, err, clierrors.ExitConflict); !strings.Contains(cliErr.Hint, "Another one must exist first") {
		t.Errorf("hint = %q", cliErr.Hint)
	}
}
