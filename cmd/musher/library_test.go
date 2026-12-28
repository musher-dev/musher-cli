package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/platform"
)

// fakeLibrary is an organization with a blueprint and a component named shop, each
// with a withdrawn version 1, a published version 2 and a draft version 3, and one of
// each named fresh with a draft only.
type fakeLibrary struct {
	clitest.Acme
	clitest.Recorder

	problems []client.SpecDiagnostic
	fails    error
}

func aLibrary() *fakeLibrary { return &fakeLibrary{} }

func libraryItems() []client.LibraryItem {
	return []client.LibraryItem{
		{
			ID: "it-1", OrganizationID: "org-1", Slug: "shop", VersionCount: 3, ManagedBy: client.ManagedByConsole,
			CurrentVersion:         &client.VersionSummary{Revision: 2, Description: "Sells things"},
			LatestPublishedVersion: &client.VersionSummary{Revision: 2}, DraftVersion: &client.VersionSummary{Revision: 3},
		},
		{
			ID: "it-2", OrganizationID: "org-1", Slug: "fresh", VersionCount: 1, ManagedBy: client.ManagedByConsole,
			DraftVersion: &client.VersionSummary{Revision: 3},
		},
	}
}

func statusOf(revision int) string {
	return []string{client.VersionStatusWithdrawn, client.VersionStatusPublished, client.VersionStatusDraft}[revision-1]
}

func collection(lib client.Library) string {
	if lib == client.ComponentLibrary {
		return "component"
	}

	return "blueprint"
}

func (f *fakeLibrary) ListLibrary(
	_ context.Context, _ client.Library, _ string, filter client.LibraryFilter, _ int, _ string,
) (*client.Page[client.LibraryItem], error) {
	page := &client.Page[client.LibraryItem]{}

	items := libraryItems()
	for index := range items {
		if item := &items[index]; (filter.Slug == "" || filter.Slug == item.Slug) && strings.Contains(item.Slug, filter.Search) {
			page.Data = append(page.Data, *item)
		}
	}

	return page, nil
}

func (f *fakeLibrary) RenameLibraryItem(_ context.Context, lib client.Library, id, slug string) (*client.LibraryItem, error) {
	item := libraryItems()[1]
	item.Slug = slug

	f.Record("rename %s %s %s", collection(lib), id, slug)

	return &item, f.Refuse
}

func (f *fakeLibrary) DeleteLibraryItem(_ context.Context, lib client.Library, id string) error {
	if f.fails != nil {
		return f.fails
	}

	f.Record("delete %s %s", collection(lib), id)

	return f.Refuse
}

func (f *fakeLibrary) ListLibraryVersions(
	context.Context, client.Library, string, int, string,
) (*client.Page[client.VersionSummary], error) {
	return &client.Page[client.VersionSummary]{Data: []client.VersionSummary{
		{Revision: 3, Status: statusOf(3)}, {Revision: 2, Status: statusOf(2), Description: "Sells things"},
	}}, nil
}

func (f *fakeLibrary) WithdrawLibraryVersion(_ context.Context, lib client.Library, id string, revision int, reason string) error {
	f.Record("withdraw %s %s %d %s", collection(lib), id, revision, reason)

	return f.Refuse
}

func missingVersion() error { return &client.HTTPStatusError{Status: 404} }

func (f *fakeLibrary) blueprint(revision int) *client.BlueprintVersion {
	return &client.BlueprintVersion{
		BlueprintID: "it-1", Revision: revision, Status: statusOf(revision), RowVersion: 7,
		Document:   json.RawMessage(`{"metadata":{"slug":"fresh","size":12345678901234567890}}`),
		Validation: &client.SpecValidationResult{Diagnostics: f.problems},
	}
}

func (f *fakeLibrary) component(revision int) *client.ComponentVersion {
	return &client.ComponentVersion{
		ComponentID: "it-1", Revision: revision, Status: statusOf(revision),
		PublicationValidation: &client.SpecValidationResult{Diagnostics: f.problems},
	}
}

func (f *fakeLibrary) GetBlueprintVersion(_ context.Context, _ string, revision int) (*client.BlueprintVersion, error) {
	if revision > 3 {
		return nil, missingVersion()
	}

	return f.blueprint(revision), nil
}

func (f *fakeLibrary) GetComponentVersion(_ context.Context, _ string, revision int) (*client.ComponentVersion, error) {
	if revision > 3 {
		return nil, missingVersion()
	}

	return f.component(revision), nil
}

func (f *fakeLibrary) GetBlueprintUsage(context.Context, string, int) (*client.BlueprintUsage, error) {
	return &client.BlueprintUsage{Deployments: []client.UsingDeployment{{Name: "shop-prod"}}}, nil
}

func (f *fakeLibrary) GetComponentUsage(context.Context, string, int) (*client.ComponentUsage, error) {
	return &client.ComponentUsage{Blueprints: []client.UsingBlueprint{{Slug: "store", Revision: 4}}}, nil
}

func (f *fakeLibrary) ReplaceBlueprintVersion(
	_ context.Context, id string, revision int, doc any, expected *int,
) (*client.BlueprintVersion, error) {
	written, err := json.Marshal(doc)
	if err != nil {
		return nil, clierrors.Errorf("write the document: %w", err)
	}

	f.Record("replace %s %d %s %d", id, revision, written, *expected)

	return f.blueprint(revision), f.Refuse
}

func (f *fakeLibrary) PublishBlueprintVersion(_ context.Context, id string, revision int) (*client.BlueprintVersion, error) {
	if f.fails != nil {
		return nil, f.fails
	}

	f.Record("publish blueprint %s %d", id, revision)

	return f.blueprint(2), f.Refuse
}

func (f *fakeLibrary) PublishComponentVersion(_ context.Context, id string, revision int) (*client.ComponentVersion, error) {
	f.Record("publish component %s %d", id, revision)

	return f.component(2), f.Refuse
}

func (f *fakeLibrary) CreateBlueprint(_ context.Context, orgID, slug string, _ any) (*client.BlueprintVersion, error) {
	f.Record("create blueprint %s %s", orgID, slug)

	return f.blueprint(3), f.Refuse
}

func (f *fakeLibrary) CreateComponent(_ context.Context, orgID, slug string, _ any) (*client.ComponentVersion, error) {
	f.Record("create component %s %s", orgID, slug)

	return f.component(3), f.Refuse
}

func (f *fakeLibrary) CloneBlueprint(_ context.Context, orgID, listingID, slug string) (*client.BlueprintVersion, error) {
	f.Record("clone blueprint %s %s %s", orgID, listingID, slug)

	return f.blueprint(3), f.Refuse
}

func (f *fakeLibrary) CloneComponent(_ context.Context, orgID, listingID, slug string) (*client.ComponentVersion, error) {
	f.Record("clone component %s %s %s", orgID, listingID, slug)

	return f.component(3), f.Refuse
}

func (f *fakeLibrary) ListListings(
	_ context.Context, filter client.ListingFilter, _ int, _ string,
) (*client.Page[client.Listing], error) {
	listing := aListing(filter.ItemType)
	listing.Summary = strings.TrimSpace(filter.Search + " " + filter.Category)

	return &client.Page[client.Listing]{Data: []client.Listing{*listing}}, nil
}

func aListing(itemType string) *client.Listing {
	listing := &client.Listing{
		ID: "li-1", Slug: "memos", DisplayName: "Memos", ItemType: itemType, Summary: "Keeps notes", Category: "DATABASES",
	}
	if itemType == client.ListingBlueprint {
		listing.BlueprintID, listing.BlueprintVersion = "bp-1", 5
	}

	return listing
}

func (f *fakeLibrary) GetListing(ctx context.Context, _ string) (*client.Listing, error) {
	return f.GetListingBySlug(ctx, "memos")
}

func (f *fakeLibrary) GetListingBySlug(_ context.Context, slug string) (*client.Listing, error) {
	switch slug {
	case "memos":
		return aListing(client.ListingBlueprint), nil
	case "redis-part":
		return aListing(client.ListingComponent), nil
	default:
		return nil, missingVersion()
	}
}

func (f *fakeLibrary) GetListingCost(context.Context, string) (*client.ListingCost, error) {
	if f.fails != nil {
		return nil, f.fails
	}

	return &client.ListingCost{
		HourlyRate: "0.01", EstimatedMonthlyRate: "7.30", Currency: "usd", Complete: true, Nodes: []client.NodeCost{{Node: "web"}},
	}, nil
}

func (f *fakeLibrary) GetDeployForm(context.Context, string, int) (*client.DeployForm, error) {
	return &client.DeployForm{Fields: []client.DeployField{
		{Name: "title", Label: "Title", Kind: client.FieldSubmitted, Required: true, Schema: map[string]any{"type": "string"}},
		{Name: "password", Kind: client.FieldSubmitted, Required: true, Sensitive: true, Default: "hidden-default"},
		{
			Name: "level", Kind: client.FieldSubmitted, Default: "info", Description: "How much it logs",
			Options: []client.DeployOption{{Value: "info"}, {Value: "debug"}},
		},
		{Name: "llm", Kind: "CONNECTION", Required: true},
	}}, nil
}

func TestLibraryReads(t *testing.T) {
	for args, wants := range map[string][]string{
		"blueprint list":                                   {"shop", "Sells things", "fresh"},
		"component list --search fre":                      {"fresh"},
		"blueprint get shop":                               {"it-1", "Sells things"},
		"component get shop --json":                        {`"slug":"shop"`},
		"blueprint version list --blueprint shop":          {"draft", "published", "Sells things"},
		"blueprint version get 2 --blueprint shop":         {"published", "deployment shop-prod"},
		"component version get 2 --component shop":         {"blueprint store, version 4"},
		"component version get 2 --component shop --json":  {`"usage":{"blueprints":[`, `"problems":[]`},
		"listing list --search Notes --category databases": {"memos", "Notes DATABASES"},
		"listing list --components --json":                 {`"itemType":"` + client.ListingComponent + `"`},
		"listing get memos":                                {"about 7.30 USD", "password", "required, secret", "one of info | debug", "a connection of your organization"},
		"listing get memos --json":                         {`"slug":"memos"`, `"cost":{`, `"values":[`},
		"listing get redis-part --json":                    {`"cost":null`, `"values":[]`},
	} {
		t.Run(args, func(t *testing.T) {
			stdout, _, err := runAgainst(t, aLibrary(), strings.Fields(args)...)
			if err != nil {
				t.Fatal(err)
			}

			wantAll(t, stdout, wants...)
		})
	}
}

func TestListingGetSaysHowToDeploy(t *testing.T) {
	api := aLibrary()
	api.fails = clierrors.Errorf("no estimate")

	stdout, stderr, err := runAgainst(t, api, "listing", "get", "memos")
	if err != nil {
		t.Fatal(err)
	}

	wantAll(t, stdout, "could not be read")
	clitest.WantNone(t, stdout, "hidden-default")
	wantAll(t, stderr, "musher deploy --listing memos --param title=VALUE --param-file password=PATH'")
}

func TestLibraryChanges(t *testing.T) {
	clitest.WantChanges(t, runAgainst, aLibrary, map[string]string{
		"blueprint create notes --listing memos":                              "clone blueprint org-1 li-1 notes",
		"component create cache --listing redis-part":                         "clone component org-1 li-1 cache",
		"component update fresh --name newer":                                 "rename component it-2 newer",
		"blueprint update fresh --name newer":                                 `rename blueprint it-2 newer; replace it-2 3 {"metadata":{"size":12345678901234567890,"slug":"newer"}} 7`,
		"blueprint delete shop --yes":                                         "delete blueprint it-1",
		"component delete shop --yes":                                         "delete component it-1",
		"blueprint version publish 3 --blueprint shop --yes":                  "publish blueprint it-1 3",
		"component version publish 3 --component shop --yes":                  "publish component it-1 3",
		"component version withdraw 2 --component shop --yes --reason broken": "withdraw component it-1 2 broken",
	})
}

func TestLibraryRefusals(t *testing.T) {
	clitest.WantRefusals(t, runAgainst, aLibrary, map[string]int{
		"listing get nothing":                                 clierrors.ExitNotFound,
		"listing list --category toys":                        clierrors.ExitUsage,
		"blueprint get nothing":                               clierrors.ExitNotFound,
		"blueprint get Not_A_Slug":                            clierrors.ExitNotFound,
		"blueprint create notes":                              clierrors.ExitUsage,
		"blueprint create notes --listing memos --file x":     clierrors.ExitUsage,
		"blueprint create Notes --listing memos":              clierrors.ExitUsage,
		"blueprint create shop --listing memos":               clierrors.ExitConflict,
		"blueprint create notes --listing redis-part":         clierrors.ExitUsage,
		"component create notes --listing memos":              clierrors.ExitUsage,
		"blueprint update shop --name store":                  clierrors.ExitConflict,
		"blueprint update fresh --name shop":                  clierrors.ExitConflict,
		"blueprint update fresh":                              clierrors.ExitUsage,
		"blueprint delete shop":                               clierrors.ExitConfirmation,
		"blueprint version list":                              clierrors.ExitUsage,
		"blueprint version get x --blueprint shop":            clierrors.ExitUsage,
		"blueprint version get 9 --blueprint shop":            clierrors.ExitNotFound,
		"blueprint version publish 2 --blueprint shop --yes":  clierrors.ExitConflict,
		"blueprint version publish 3 --blueprint shop":        clierrors.ExitConfirmation,
		"blueprint version withdraw 1 --blueprint shop --yes": clierrors.ExitConflict,
		"blueprint version withdraw 3 --blueprint shop --yes": clierrors.ExitConflict,
		"component version withdraw 2 --component shop":       clierrors.ExitConfirmation,
	})
}

func TestPublishSaysWhatIsWrongWithTheDraft(t *testing.T) {
	broken := client.SpecDiagnostic{Severity: "ERROR", Pointer: "/spec", Message: "is empty", Code: "ERR_X"}

	for _, kind := range []string{"blueprint", "component"} {
		api := aLibrary()
		api.problems = []client.SpecDiagnostic{broken}

		_, _, err := runAgainst(t, api, kind, "version", "publish", "3", "--"+kind, "shop", "--yes")
		if failure := exitError(t, err, clierrors.ExitInvalidSpec); !slices.Contains(failure.Details, "/spec: is empty [ERR_X]") {
			t.Errorf("details = %q", failure.Details)
		}
	}

	// The platform can find more than it said before.
	api := aLibrary()
	api.fails = &client.HTTPStatusError{Status: 422, Problem: &client.Problem{
		Type:     "/errors/" + client.SlugSpecDocumentInvalid,
		Errors:   []client.ProblemItem{{Pointer: "/spec/nodes", Message: "names no component", Code: "ERR_Y"}},
		Deferred: []client.SpecDeferredObligation{{Rule: "R1", Pointer: "/spec/nodes/web", Missing: "a published component"}},
	}}

	_, _, err := runAgainst(t, api, "blueprint", "version", "publish", "3", "--blueprint", "shop", "--yes")

	var failure *clierrors.CLIError
	if !clierrors.As(err, &failure) {
		t.Fatalf("err = %v", err)
	}

	wantAll(t, strings.Join(failure.Details, "\n"), "/spec/nodes: names no component [ERR_Y]", "needs a published component [R1]")
}

func TestDeleteNamesWhatUsesIt(t *testing.T) {
	api := aLibrary()
	api.fails = &client.HTTPStatusError{Status: 409, Problem: &client.Problem{Extensions: map[string]json.RawMessage{
		"referencingDeployments": json.RawMessage(`[{"name": "shop-prod"}]`),
		"referencingListings":    json.RawMessage(`[{"slug": "shop-app"}]`),
	}}}

	_, _, err := runAgainst(t, api, "blueprint", "delete", "shop", "--yes")

	failure := exitError(t, err, clierrors.ExitConflict)
	if got := strings.Join(failure.Details, "; "); got != "deployment shop-prod; listing shop-app" {
		t.Errorf("details = %q", got)
	}
}

func TestQuestionsSayWhoIsAffected(t *testing.T) {
	for args, wants := range map[string][]string{
		"blueprint delete shop":                         {"3 versions", "cannot be undone"},
		"blueprint version publish 3 --blueprint shop":  {"never change", "New deployments use it"},
		"blueprint version withdraw 2 --blueprint shop": {"for good", "deployment shop-prod", "go on running"},
		"component version withdraw 2 --component shop": {"blueprint store, version 4"},
	} {
		_, stderr, err := runAgainst(t, aLibrary(), strings.Fields(args)...)
		wantAll(t, stderr+err.Error(), wants...)
	}
}

func TestCreateFromAFile(t *testing.T) {
	directory := t.TempDir()
	write := func(name, text string) string {
		path := filepath.Join(directory, name)
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}

		return path
	}

	valid := write("valid.yaml", validBlueprint)

	api := aLibrary()
	api.problems = []client.SpecDiagnostic{{Severity: "ERROR", Pointer: "/spec", Message: "is empty", Code: "ERR_X"}}

	_, stderr, err := runAgainst(t, api, "blueprint", "create", "notes", "--file", valid)
	if err != nil {
		t.Fatal(err)
	}

	wantAll(t, stderr, "version 3 as a draft", "cannot be published yet", "/spec: is empty [ERR_X]")

	if got := strings.Join(api.Recorded(), ""); got != "create blueprint org-1 notes" {
		t.Errorf("sent = %q", got)
	}

	for name, code := range map[string]int{
		valid:                              clierrors.ExitUsage,
		write("broken.yaml", "a: [1"):      clierrors.ExitInvalidSpec,
		write("empty.yaml", "nothing: 1"):  clierrors.ExitInvalidSpec,
		filepath.Join(directory, "absent"): clierrors.ExitUsage,
	} {
		_, _, err = runAgainst(t, aLibrary(), "blueprint", "create", "other", "--file", name)

		exitError(t, err, code)
	}
}

func TestPrepareApp(t *testing.T) {
	secret := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(secret, []byte("hunter2\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	out, _, stderr := testWriter(false, false)
	service := platform.New(aLibrary(), platform.Scope{})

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

const validBlueprint = `specVersion: v2
kind: BLUEPRINT
metadata:
  slug: notes
  revision: 1
spec:
  nodes: {}
`
