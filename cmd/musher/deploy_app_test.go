package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/platform"
	"github.com/musher-dev/musher-cli/internal/testutil/projecttest"
	"github.com/musher-dev/musher-cli/internal/workflow"
)

// fakeApps has the blueprint shop with a published version 2 and a draft version 3,
// the blueprint fresh with a draft only, the app memos, and redis-part, which is not
// an app.
type fakeApps struct{ clitest.Acme }

func (fakeApps) ListLibrary(
	_ context.Context, _ client.Library, _ string, filter client.LibraryFilter, _ int, _ string,
) (*client.Page[client.LibraryItem], error) {
	page := &client.Page[client.LibraryItem]{}

	switch filter.Slug {
	case "shop":
		page.Data = []client.LibraryItem{{
			ID: "it-1", OrganizationID: "org-1", Slug: "shop",
			LatestPublishedVersion: &client.VersionSummary{Revision: 2}, DraftVersion: &client.VersionSummary{Revision: 3},
		}}
	case "fresh":
		page.Data = []client.LibraryItem{{
			ID: "it-2", OrganizationID: "org-1", Slug: "fresh", DraftVersion: &client.VersionSummary{Revision: 3},
		}}
	}

	return page, nil
}

func (fakeApps) GetBlueprintVersion(_ context.Context, id string, revision int) (*client.BlueprintVersion, error) {
	status := client.VersionStatusPublished
	if revision == 3 {
		status = client.VersionStatusDraft
	}

	return &client.BlueprintVersion{BlueprintID: id, Revision: revision, Status: status}, nil
}

func (fakeApps) GetListingBySlug(_ context.Context, slug string) (*client.Listing, error) {
	if slug == "redis-part" {
		return &client.Listing{ID: "li-2", Slug: slug, ItemType: client.ListingComponent}, nil
	}

	return &client.Listing{
		ID: "li-1", Slug: slug, ItemType: client.ListingBlueprint, BlueprintID: "bp-1", BlueprintVersion: 5,
	}, nil
}

func (fakeApps) GetListingCost(context.Context, string) (*client.ListingCost, error) {
	return &client.ListingCost{}, nil
}

func (fakeApps) GetDeployForm(context.Context, string, int) (*client.DeployForm, error) {
	return &client.DeployForm{Fields: []client.DeployField{
		{Name: "title", Label: "Title", Kind: client.FieldSubmitted, Required: true, Schema: map[string]any{"type": "string"}},
		{Name: "password", Kind: client.FieldSubmitted, Required: true, Sensitive: true},
	}}, nil
}

func TestPrepareApp(t *testing.T) {
	secret := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(secret, []byte("hunter2\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	out, _, stderr := testWriter(false, false)
	service := platform.New(fakeApps{}, platform.Scope{})

	flags := func(listing, blueprint string, params ...string) *deployFlags {
		made := &deployFlags{listing: listing, blueprint: blueprint, Params: params, ParamFiles: []string{"password=" + secret}}
		if err := made.Check(); err != nil {
			t.Fatal(err)
		}

		return made
	}

	input, err := prepareApp(t.Context(), out, service, nil, flags("", "shop", "title=Hi", "typo=1"))
	if err != nil {
		t.Fatal(err)
	}

	app := input.App
	if input.Name != "shop" || app.BlueprintID != "it-1" || app.Revision != 2 || app.ListingID != "" ||
		app.Parameters["title"] != "Hi" || app.Parameters["password"] != "hunter2" {
		t.Errorf("input = %+v, app = %+v", input, app)
	}

	wantAll(t, stderr.String(), "does not ask for typo")

	input, err = prepareApp(t.Context(), out, service, []string{"mine"}, flags("memos", "", "title=Hi"))
	if err != nil || input.Name != "mine" || input.App.ListingID != "li-1" {
		t.Errorf("input = %+v, err = %v", input, err)
	}

	_, err = prepareApp(t.Context(), out, service, nil, &deployFlags{
		listing: "memos", Given: map[string]string{"password": "hunter2"},
	})
	if failure := exitError(t, err, clierrors.ExitUsage); strings.Contains(failure.Error()+failure.Hint, "hunter2") {
		t.Errorf("err = %v repeats the secret", err)
	}

	for want, refused := range map[string]*deployFlags{
		"component, not an app":         {listing: "redis-part"},
		"fresh has no published":        {blueprint: "fresh"},
		"only a published one can be":   {blueprint: "shop", revision: 3},
		"needs a value for title, pass": {blueprint: "shop"},
	} {
		if _, err = prepareApp(t.Context(), out, service, nil, refused); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want %q", err, want)
		}
	}
}

func TestCostLines(t *testing.T) {
	t.Parallel()

	cost := &client.ListingCost{
		HourlyRate: "0.072000", EstimatedMonthlyRate: "52.56", Currency: "usd", Complete: true, RateStatus: "FINAL",
		Nodes: []client.NodeCost{{Node: "app"}, {Node: "store", External: true}, {Node: "worker"}},
	}

	lines := strings.Join(costLines(cost), "\n")
	if !strings.Contains(lines, "app, worker") || !strings.Contains(lines, "about 52.56 USD a month") {
		t.Errorf("lines = %s", lines)
	}

	cost.Complete = false

	lines = strings.Join(costLines(cost), "\n")
	if !strings.Contains(lines, "at least 52.56 USD") {
		t.Errorf("lines = %s", lines)
	}

	lines = strings.Join(costLines(nil), "\n")
	if !strings.Contains(lines, "could not be read") {
		t.Errorf("lines = %s", lines)
	}
}

func TestExecuteDeployOfAnApp(t *testing.T) {
	t.Parallel()

	out, stdout, _ := testWriter(false, false)
	input := &workflow.DeployInput{Name: "api", App: &workflow.AppInput{ListingID: "listing-1", Name: "n8n"}}

	if err := executeDeploy(t.Context(), out, projecttest.Settled(), input, watchOptions()); err != nil {
		t.Fatal(err)
	}

	if stdout.String() != "https://api.acme.dev\n" {
		t.Errorf("stdout = %q", stdout.String())
	}

	api := projecttest.Settled()
	api.Existing = &client.Deployment{Metadata: client.DeploymentMetadata{ID: "dep-0", Name: "api"}}

	err := executeDeploy(t.Context(), out, api, input, watchOptions())
	wantExit(t, err, clierrors.ExitConflict, `A deployment named "api" exists already`)
}

func TestDeployAppRefusesABadCommandLine(t *testing.T) {
	t.Setenv("MUSHER_API_KEY", "")
	t.Setenv("MUSHER_API_URL", "http://127.0.0.1:1")

	for _, args := range [][]string{
		{"deploy", "--listing", "n8n", "--image", "ghcr.io/acme/api:v1"},
		{"deploy", "--listing", "n8n", "--env", "KEY=VALUE"},
		{"deploy", "--listing", "n8n", "--param", "novalue"},
		{"deploy", "--param", "a=b"},
		{"deploy", "--param-file", "a=b"},
		{"deploy", "--revision", "2"},
		{"deploy", "--blueprint", "shop", "--revision", "-1"},
		{"deploy", "--blueprint", "shop", "--listing", "n8n"},
		{"deploy", "--blueprint", "shop", "--size", "small"},
		{"deploy", "--blueprint", "shop", "--param", "a=b", "--param-file", "a=c"},
	} {
		_, _, err := executeCmd(t, args...)
		wantExit(t, err, clierrors.ExitUsage, "")
	}
}
