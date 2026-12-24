package platform_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/platform"
)

// libraryAPI is an organization whose blueprint and component shop have a withdrawn
// version 1, a published version 2 and a draft version 3. The one named fresh has a
// draft only. Reads fail with broken, and changes with refused.
type libraryAPI struct {
	platform.API

	broken   error
	refused  error
	problems []client.SpecDiagnostic
	sent     []string
}

func (a *libraryAPI) send(format string, args ...any) error {
	if a.refused == nil {
		a.sent = append(a.sent, fmt.Sprintf(format, args...))
	}

	return a.refused
}

func kindOf(lib client.Library) platform.LibraryKind {
	if lib == client.ComponentLibrary {
		return platform.KindComponent
	}

	return platform.KindBlueprint
}

func (a *libraryAPI) ListOrganizations(context.Context) ([]client.Organization, error) {
	return []client.Organization{{ID: "org-1", Handle: "acme", Name: "Acme"}}, nil
}

func (a *libraryAPI) ListLibrary(
	_ context.Context, _ client.Library, _ string, filter client.LibraryFilter, _ int, _ string,
) (*client.Page[client.LibraryItem], error) {
	draft, published := &client.VersionSummary{Revision: 3}, &client.VersionSummary{Revision: 2}
	page := &client.Page[client.LibraryItem]{}

	switch filter.Slug {
	case "shop":
		page.Data = []client.LibraryItem{{
			ID: "it-1", OrganizationID: "org-1", Slug: "shop", LatestPublishedVersion: published, DraftVersion: draft,
		}}
	case "fresh":
		page.Data = []client.LibraryItem{{ID: "it-2", OrganizationID: "org-1", Slug: "fresh", DraftVersion: draft}}
	case "retired":
		page.Data = []client.LibraryItem{{ID: "it-3", OrganizationID: "org-1", Slug: "retired"}}
	}

	return page, a.broken
}

func (a *libraryAPI) RenameLibraryItem(_ context.Context, lib client.Library, id, slug string) (*client.LibraryItem, error) {
	return &client.LibraryItem{ID: id, Slug: slug, DraftVersion: &client.VersionSummary{Revision: 3}},
		a.send("rename %s %s %s", kindOf(lib), id, slug)
}

func (a *libraryAPI) DeleteLibraryItem(_ context.Context, lib client.Library, id string) error {
	return a.send("delete %s %s", kindOf(lib), id)
}

func (a *libraryAPI) ListLibraryVersions(
	context.Context, client.Library, string, int, string,
) (*client.Page[client.VersionSummary], error) {
	return &client.Page[client.VersionSummary]{Data: []client.VersionSummary{{Revision: 3}, {Revision: 2}}}, nil
}

func (a *libraryAPI) WithdrawLibraryVersion(_ context.Context, lib client.Library, id string, revision int, reason string) error {
	return a.send("withdraw %s %s %d %s", kindOf(lib), id, revision, reason)
}

func (a *libraryAPI) status(revision int) (string, error) {
	statuses := []string{client.VersionStatusWithdrawn, client.VersionStatusPublished, client.VersionStatusDraft}
	if revision > len(statuses) {
		return "", &client.HTTPStatusError{Status: http.StatusNotFound}
	}

	return statuses[revision-1], nil
}

func (a *libraryAPI) GetBlueprintVersion(_ context.Context, id string, revision int) (*client.BlueprintVersion, error) {
	status, err := a.status(revision)

	return &client.BlueprintVersion{
		BlueprintID: id, Revision: revision, Status: status, RowVersion: 7,
		Document:   json.RawMessage(`{"metadata":{"slug":"old"},"spec":{"n":12345678901234567890}}`),
		Validation: &client.SpecValidationResult{Diagnostics: a.problems},
	}, err
}

func (a *libraryAPI) GetComponentVersion(_ context.Context, id string, revision int) (*client.ComponentVersion, error) {
	status, err := a.status(revision)

	return &client.ComponentVersion{
		ComponentID: id, Revision: revision, Status: status,
		PublicationValidation: &client.SpecValidationResult{
			Diagnostics: a.problems, Deferred: []client.SpecDeferredObligation{},
		},
	}, err
}

func (a *libraryAPI) GetBlueprintUsage(context.Context, string, int) (*client.BlueprintUsage, error) {
	return &client.BlueprintUsage{
		Deployments: []client.UsingDeployment{{Name: "shop-prod"}}, Listings: []client.UsingListing{{Slug: "shop-app"}},
	}, nil
}

func (a *libraryAPI) GetComponentUsage(context.Context, string, int) (*client.ComponentUsage, error) {
	return &client.ComponentUsage{Blueprints: []client.UsingBlueprint{{Slug: "store", Revision: 4}}}, nil
}

func (a *libraryAPI) ReplaceBlueprintVersion(
	_ context.Context, id string, revision int, doc any, expected *int,
) (*client.BlueprintVersion, error) {
	written, err := json.Marshal(doc)
	if err != nil {
		return nil, clierrors.Errorf("write the document: %w", err)
	}

	return &client.BlueprintVersion{}, a.send("replace %s %d %s row %d", id, revision, written, *expected)
}

func (a *libraryAPI) PublishBlueprintVersion(_ context.Context, id string, revision int) (*client.BlueprintVersion, error) {
	return &client.BlueprintVersion{Revision: revision}, a.send("publish blueprint %s %d", id, revision)
}

func (a *libraryAPI) PublishComponentVersion(_ context.Context, id string, revision int) (*client.ComponentVersion, error) {
	return &client.ComponentVersion{Revision: revision}, a.send("publish component %s %d", id, revision)
}

func (a *libraryAPI) CreateBlueprint(_ context.Context, _, slug string, _ any) (*client.BlueprintVersion, error) {
	return &client.BlueprintVersion{Revision: 1}, a.send("create blueprint %s", slug)
}

func (a *libraryAPI) CreateComponent(_ context.Context, _, slug string, _ any) (*client.ComponentVersion, error) {
	return &client.ComponentVersion{Revision: 1}, a.send("create component %s", slug)
}

func (a *libraryAPI) CloneBlueprint(_ context.Context, _, listingID, slug string) (*client.BlueprintVersion, error) {
	return &client.BlueprintVersion{Revision: 1}, a.send("clone blueprint %s %s", listingID, slug)
}

func (a *libraryAPI) CloneComponent(_ context.Context, _, listingID, slug string) (*client.ComponentVersion, error) {
	return &client.ComponentVersion{Revision: 1}, a.send("clone component %s %s", listingID, slug)
}

func (a *libraryAPI) ListListings(
	_ context.Context, filter client.ListingFilter, _ int, _ string,
) (*client.Page[client.Listing], error) {
	return &client.Page[client.Listing]{Data: []client.Listing{{ItemType: filter.ItemType}}}, a.broken
}

func (a *libraryAPI) GetListingBySlug(_ context.Context, slug string) (*client.Listing, error) {
	switch slug {
	case "app":
		return &client.Listing{ID: "li-1", Slug: slug, DisplayName: "App", ItemType: client.ListingBlueprint, BlueprintID: "bp-1"}, a.broken
	case "part":
		return &client.Listing{ID: "li-2", Slug: slug, DisplayName: "Part", ItemType: client.ListingComponent}, a.broken
	default:
		return nil, &client.HTTPStatusError{Status: http.StatusNotFound}
	}
}

func (a *libraryAPI) GetListingCost(context.Context, string) (*client.ListingCost, error) {
	return &client.ListingCost{HourlyRate: "0.01"}, a.refused
}

func (a *libraryAPI) GetDeployForm(context.Context, string, int) (*client.DeployForm, error) {
	return &client.DeployForm{Fields: []client.DeployField{{Name: "title"}}}, nil
}

func inLibrary(api *libraryAPI) *platform.Service { return platform.New(api, platform.Scope{}) }

// wantFailure checks how a use case failed, and returns the lines it lists.
func wantFailure(t *testing.T, err error, code int, message string) string {
	t.Helper()

	var failure *clierrors.CLIError
	if !clierrors.As(err, &failure) {
		t.Fatalf("err = %v, want a CLIError with %q", err, message)
	}

	if failure.Code != code || !strings.Contains(failure.Message, message) {
		t.Errorf("err = %d %q, want %d and %q", failure.Code, failure.Message, code, message)
	}

	return strings.Join(failure.Details, "\n")
}

func refusal(status int, slug string, extensions map[string]json.RawMessage) error {
	return &client.HTTPStatusError{Status: status, Problem: &client.Problem{Type: "/errors/" + slug, Extensions: extensions}}
}

func TestRenameWritesTheNameIntoABlueprintsDraft(t *testing.T) {
	t.Parallel()

	api := &libraryAPI{}
	if _, err := inLibrary(api).RenameLibraryItem(t.Context(), platform.KindBlueprint, "fresh", "newer"); err != nil {
		t.Fatal(err)
	}

	want := []string{
		"rename blueprint it-2 newer", `replace it-2 3 {"metadata":{"slug":"newer"},"spec":{"n":12345678901234567890}} row 7`,
	}
	if !slices.Equal(api.sent, want) {
		t.Errorf("sent = %q, want %q", api.sent, want)
	}

	api = &libraryAPI{}
	if _, err := inLibrary(api).RenameLibraryItem(t.Context(), platform.KindComponent, "fresh", "newer"); err != nil || len(api.sent) != 1 {
		t.Errorf("sent = %q, err = %v, want the rename only", api.sent, err)
	}

	api = &libraryAPI{}
	_, err := inLibrary(api).RenameLibraryItem(t.Context(), platform.KindBlueprint, "shop", "newer")
	wantFailure(t, err, clierrors.ExitConflict, "keeps its name")

	_, err = inLibrary(api).RenameLibraryItem(t.Context(), platform.KindBlueprint, "fresh", "shop")
	wantFailure(t, err, clierrors.ExitConflict, "has a blueprint named shop")

	api.refused = refusal(http.StatusConflict, client.SlugManagementLocked, nil)
	_, err = inLibrary(api).RenameLibraryItem(t.Context(), platform.KindBlueprint, "fresh", "newer")
	wantFailure(t, err, clierrors.ExitConflict, "Could not rename fresh")
}

func TestCreateAndCopy(t *testing.T) {
	t.Parallel()

	api := &libraryAPI{}
	service := inLibrary(api)

	for _, kind := range []platform.LibraryKind{platform.KindBlueprint, platform.KindComponent} {
		made, err := service.CreateLibraryItem(t.Context(), kind, "notes", map[string]any{})
		if err != nil || made.Slug != "notes" || made.Kind() != kind {
			t.Errorf("made = %+v, err = %v", made, err)
		}
	}

	if _, err := service.CopyListing(t.Context(), platform.KindBlueprint, "mine", "app"); err != nil {
		t.Error(err)
	}

	if _, err := service.CopyListing(t.Context(), platform.KindComponent, "mine", "part"); err != nil {
		t.Error(err)
	}

	want := []string{"create blueprint notes", "create component notes", "clone blueprint li-1 mine", "clone component li-2 mine"}
	if !slices.Equal(api.sent, want) {
		t.Errorf("sent = %q, want %q", api.sent, want)
	}

	_, err := service.CopyListing(t.Context(), platform.KindComponent, "mine", "app")
	wantFailure(t, err, clierrors.ExitUsage, "App is not a component")

	// The platform would add a draft to the one that has the name.
	_, err = service.CopyListing(t.Context(), platform.KindBlueprint, "shop", "app")
	wantFailure(t, err, clierrors.ExitConflict, "has a blueprint named shop")

	_, err = service.CreateLibraryItem(t.Context(), platform.KindBlueprint, "Shop", nil)
	wantFailure(t, err, clierrors.ExitUsage, "cannot be the name")

	api.refused = &client.HTTPStatusError{Status: http.StatusUnprocessableEntity, Problem: &client.Problem{
		Type:     "/errors/" + client.SlugSpecDocumentInvalid,
		Errors:   []client.ProblemItem{{Pointer: "/spec", Message: "is empty", Code: "ERR_X"}},
		Deferred: []client.SpecDeferredObligation{{Rule: "R1", Missing: "a component"}},
	}}
	_, err = service.CreateLibraryItem(t.Context(), platform.KindBlueprint, "notes", nil)

	details := wantFailure(t, err, clierrors.ExitInvalidSpec, "Could not create the blueprint notes")
	if details != "/spec: is empty [ERR_X]\nthe document: needs a component [R1]" {
		t.Errorf("details = %q", details)
	}
}

func TestDeleteSaysWhatUsesIt(t *testing.T) {
	t.Parallel()

	api := &libraryAPI{}
	item := &client.LibraryItem{ID: "it-1", Slug: "shop"}

	if err := inLibrary(api).DeleteLibraryItem(t.Context(), platform.KindComponent, item); err != nil {
		t.Fatal(err)
	}

	api.refused = refusal(http.StatusConflict, client.SlugResourceConflict, map[string]json.RawMessage{
		"referencingBlueprints": json.RawMessage(`[{"slug": "store", "revision": 4}]`),
	})

	err := inLibrary(api).DeleteLibraryItem(t.Context(), platform.KindComponent, item)
	if details := wantFailure(t, err, clierrors.ExitConflict, "in use"); details != "blueprint store, version 4" {
		t.Errorf("details = %q", details)
	}

	api.refused = refusal(http.StatusConflict, client.SlugManagementLocked, nil)
	err = inLibrary(api).DeleteLibraryItem(t.Context(), platform.KindBlueprint, item)
	wantFailure(t, err, clierrors.ExitConflict, "Could not delete shop")
}

func TestVersionsArePublishedAndWithdrawn(t *testing.T) {
	t.Parallel()

	for _, kind := range []platform.LibraryKind{platform.KindBlueprint, platform.KindComponent} {
		api := &libraryAPI{}
		service := inLibrary(api)

		draft, err := service.PublishableVersion(t.Context(), kind, "shop", 3)
		if err != nil {
			t.Fatal(err)
		}

		if _, err = service.PublishVersion(t.Context(), draft); err != nil {
			t.Error(err)
		}

		published, err := service.WithdrawableVersion(t.Context(), kind, "shop", 2)
		if err != nil {
			t.Fatal(err)
		}

		if len(published.Usage.Lines()) == 0 {
			t.Error("nothing says what uses the version")
		}

		withdrawn, err := service.WithdrawVersion(t.Context(), published, "broken")
		if err != nil || withdrawn.Status != client.VersionStatusWithdrawn || published.Status != client.VersionStatusPublished {
			t.Errorf("withdrawn = %+v, err = %v", withdrawn, err)
		}

		want := []string{"publish " + string(kind) + " it-1 3", "withdraw " + string(kind) + " it-1 2 broken"}
		if !slices.Equal(api.sent, want) {
			t.Errorf("sent = %q, want %q", api.sent, want)
		}

		_, err = service.PublishableVersion(t.Context(), kind, "shop", 2)
		wantFailure(t, err, clierrors.ExitConflict, "not a draft")

		_, err = service.WithdrawableVersion(t.Context(), kind, "shop", 1)
		wantFailure(t, err, clierrors.ExitConflict, "withdrawn already")

		_, err = service.WithdrawableVersion(t.Context(), kind, "shop", 3)
		wantFailure(t, err, clierrors.ExitConflict, "is a draft")

		_, err = service.GetLibraryVersion(t.Context(), kind, "shop", 9)
		wantFailure(t, err, clierrors.ExitNotFound, "has no version 9")

		api.refused = clierrors.Errorf("down")
		_, err = service.PublishVersion(t.Context(), draft)
		wantFailure(t, err, clierrors.ExitGeneral, "Could not publish version 3 of the "+string(kind)+" shop")

		_, err = service.WithdrawVersion(t.Context(), published, "")
		wantFailure(t, err, clierrors.ExitGeneral, "Could not withdraw")

		api.problems = []client.SpecDiagnostic{{Severity: "ERROR", Pointer: "/spec", Message: "is empty", Code: "ERR_X"}}
		_, err = service.PublishableVersion(t.Context(), kind, "shop", 3)

		if details := wantFailure(t, err, clierrors.ExitInvalidSpec, "cannot be published yet"); details != "/spec: is empty [ERR_X]" {
			t.Errorf("details = %q", details)
		}
	}
}

func TestOnlyAPublishedVersionIsDeployed(t *testing.T) {
	t.Parallel()

	service := inLibrary(&libraryAPI{})

	version, err := service.DeployableVersion(t.Context(), "shop", 0)
	if err != nil || version.Revision != 2 || version.ItemID() != "it-1" {
		t.Errorf("version = %+v, err = %v, want the newest published one", version, err)
	}

	for _, revision := range []int{1, 3} {
		_, err = service.DeployableVersion(t.Context(), "shop", revision)
		wantFailure(t, err, clierrors.ExitConflict, "only a published one can be deployed")
	}

	for _, name := range []string{"fresh", "retired"} {
		_, err = service.DeployableVersion(t.Context(), name, 0)
		wantFailure(t, err, clierrors.ExitConflict, "no published version")
	}

	_, err = service.DeployableVersion(t.Context(), "nothing", 0)
	wantFailure(t, err, clierrors.ExitNotFound, "nothing")
}

func TestLibraryLists(t *testing.T) {
	t.Parallel()

	api := &libraryAPI{}
	service := inLibrary(api)

	versions, err := service.ListLibraryVersions(t.Context(), platform.KindBlueprint, "shop", platform.PageInput{})
	if err != nil || len(versions.Data) != 2 {
		t.Errorf("versions = %+v, err = %v", versions, err)
	}

	if _, err = service.ListLibrary(t.Context(), platform.KindBlueprint, platform.ListLibraryInput{}); err != nil {
		t.Error(err)
	}

	api.broken = clierrors.Errorf("down")
	_, err = service.ListLibrary(t.Context(), platform.KindComponent, platform.ListLibraryInput{})
	wantFailure(t, err, clierrors.ExitGeneral, "Could not list the components")

	_, err = service.ListListings(t.Context(), platform.ListListingsInput{})
	wantFailure(t, err, clierrors.ExitGeneral, "Could not list the catalog")

	_, err = service.GetListing(t.Context(), "app")
	wantFailure(t, err, clierrors.ExitGeneral, "Could not read the listing app")
}

func TestCatalog(t *testing.T) {
	t.Parallel()

	api := &libraryAPI{}
	service := inLibrary(api)

	for components, want := range map[bool]string{false: client.ListingBlueprint, true: client.ListingComponent} {
		page, err := service.ListListings(t.Context(), platform.ListListingsInput{Components: components})
		if err != nil || page.Data[0].ItemType != want {
			t.Errorf("page = %+v, err = %v, want %s", page, err, want)
		}
	}

	app, err := service.DescribeListing(t.Context(), "APP")
	if err != nil || app.Cost == nil || len(app.Values) != 1 {
		t.Errorf("app = %+v, err = %v", app, err)
	}

	part, err := service.DescribeListing(t.Context(), "part")
	if err != nil || part.Cost != nil || part.Values == nil {
		t.Errorf("part = %+v, err = %v, want no cost and an empty list", part, err)
	}

	if _, err = service.DeployableListing(t.Context(), "app"); err != nil {
		t.Error(err)
	}

	_, err = service.DeployableListing(t.Context(), "part")
	wantFailure(t, err, clierrors.ExitUsage, "a component, not an app")

	_, err = service.GetListing(t.Context(), "nothing")
	wantFailure(t, err, clierrors.ExitNotFound, "no listing nothing")

	// An estimate that is out of reach hides nothing else.
	api.refused = clierrors.Errorf("down")
	if app, err = service.DescribeListing(t.Context(), "app"); err != nil || app.Cost != nil {
		t.Errorf("app = %+v, err = %v", app, err)
	}
}
