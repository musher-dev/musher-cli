package client

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
)

// Library path segments. Components and blueprints share one route family —
// lineage by slug, numbered versions, a single open draft, publish by revision
// — so the transport for both lives here once.
const (
	collectionComponents = "components"
	collectionBlueprints = "blueprints"

	// actionPublish and actionValidate are verb suffixes. The colon is part of
	// the path and must reach the server unescaped; url.PathEscape leaves it
	// alone inside a segment.
	actionPublish  = ":publish"
	actionWithdraw = ":withdraw"
	actionValidate = ":validate"
	actionClone    = ":cloneFromListing"
)

// ManagedByConsole is the origin of a component or blueprint that people and this
// CLI manage. One of another origin refuses their changes.
const ManagedByConsole = "CONSOLE"

// Library is one of the two collections of an organization's library.
type Library struct {
	collection string
}

// The two collections.
var (
	ComponentLibrary = Library{collection: collectionComponents}
	BlueprintLibrary = Library{collection: collectionBlueprints}
)

// LibraryItem is one component or blueprint: its slug and its versions.
type LibraryItem struct {
	ID             string `json:"id"`
	OrganizationID string `json:"organizationId,omitempty"`
	Slug           string `json:"slug"`
	VersionCount   int    `json:"versionCount,omitempty"`
	// CurrentVersion is the highest published version, or else the draft.
	CurrentVersion         *VersionSummary `json:"currentVersion,omitempty"`
	LatestPublishedVersion *VersionSummary `json:"latestPublishedVersion,omitempty"`
	DraftVersion           *VersionSummary `json:"draftVersion,omitempty"`
	RowVersion             int             `json:"rowVersion,omitempty"`
	// ManagedBy is where changes come from: see [ManagedByConsole].
	ManagedBy string  `json:"managedBy,omitempty"`
	CreatedAt APITime `json:"createdAt"`
	UpdatedAt APITime `json:"updatedAt"`
}

// LibraryFilter selects components or blueprints: the one with exactly this slug, or
// those whose slug contains Search.
type LibraryFilter struct {
	Slug   string
	Search string
}

// VersionSummary is the compact form of one revision, as embedded in a
// component or blueprint listing and returned by the versions page.
type VersionSummary struct {
	Revision         int    `json:"revision"`
	Status           string `json:"status"`
	ValidationStatus string `json:"validationStatus,omitempty"`
	DocumentSHA256   string `json:"documentSha256,omitempty"`
	Description      string `json:"description,omitempty"`
	// StatusReason says why the version was withdrawn or deprecated.
	StatusReason string  `json:"statusReason,omitempty"`
	CreatedAt    APITime `json:"createdAt"`
	PublishedAt  APITime `json:"publishedAt"`
}

// createLineageRequest is the body of POST /v1/organizations/{org}/{collection}.
type createLineageRequest struct {
	Document any    `json:"document"`
	Slug     string `json:"slug,omitempty"`
}

// createVersionRequest is the body of POST /v1/{collection}/{id}/versions.
type createVersionRequest struct {
	Document any `json:"document"`
}

// replaceVersionRequest is the body of PUT /v1/{collection}/{id}/versions/{rev}.
type replaceVersionRequest struct {
	Document        any  `json:"document"`
	ExpectedVersion *int `json:"expectedVersion,omitempty"`
}

// cloneListingRequest is the body of POST /v1/organizations/{org}/{collection}:cloneFromListing.
type cloneListingRequest struct {
	ListingID string `json:"listingId"`
	Slug      string `json:"slug"`
}

// renameLibraryItemRequest is the body of PATCH /v1/{collection}/{id}.
type renameLibraryItemRequest struct {
	Slug string `json:"slug"`
}

func (l Library) routeOrg() string { return "/v1/organizations/{org}/" + l.collection }

func (l Library) routeOne() string { return "/v1/" + l.collection + "/{id}" }

func (l Library) routeVersions() string { return "/v1/" + l.collection + "/{id}/versions" }

func (l Library) routeVersion() string { return l.routeVersions() + "/{revision}" }

func (l Library) routePublish() string { return l.routeVersion() + actionPublish }

func (l Library) routeValidate() string { return l.routeOrg() + actionValidate }

func (l Library) versionPath(id string, revision int, suffix string) []string {
	return []string{"v1", l.collection, id, "versions", strconv.Itoa(revision) + suffix}
}

// ListLibrary lists one page of an organization's components or blueprints. Those
// the platform made for a deployment are not among them.
func (c *Client) ListLibrary(
	ctx context.Context, lib Library, orgID string, filter LibraryFilter, limit int, cursor string,
) (*Page[LibraryItem], error) {
	query := searchQuery(filter.Search, limit, cursor)
	if filter.Slug != "" {
		query.Set("slug", filter.Slug)
	}

	page, _, err := do[Page[LibraryItem]](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "organizations", orgID, lib.collection},
		query:  query,
		op:     lib.routeOrg(),
	})

	return page, err
}

// GetLibraryItem reads one component or blueprint by its ID.
func (c *Client) GetLibraryItem(ctx context.Context, lib Library, id string) (*LibraryItem, error) {
	item, _, err := do[LibraryItem](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", lib.collection, id},
		op:     lib.routeOne(),
	})

	return item, err
}

// RenameLibraryItem changes the slug of one that has published nothing yet. The
// document of a blueprint's draft keeps the old one.
func (c *Client) RenameLibraryItem(ctx context.Context, lib Library, id, slug string) (*LibraryItem, error) {
	item, _, err := do[LibraryItem](ctx, c, request{
		method: http.MethodPatch,
		path:   []string{"v1", lib.collection, id},
		body:   renameLibraryItemRequest{Slug: slug},
		op:     lib.routeOne(),
	})

	return item, err
}

// DeleteLibraryItem deletes one with all its versions. A 409 names what uses it.
func (c *Client) DeleteLibraryItem(ctx context.Context, lib Library, id string) error {
	_, err := doNoContent(ctx, c, request{
		method: http.MethodDelete,
		path:   []string{"v1", lib.collection, id},
		op:     lib.routeOne(),
	})

	return err
}

// ListLibraryVersions lists one page of the versions of one, newest first.
func (c *Client) ListLibraryVersions(
	ctx context.Context, lib Library, id string, limit int, cursor string,
) (*Page[VersionSummary], error) {
	page, _, err := do[Page[VersionSummary]](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", lib.collection, id, "versions"},
		query:  pageQuery(limit, cursor),
		op:     lib.routeVersions(),
	})

	return page, err
}

// WithdrawLibraryVersion takes a published version out of use for good. The platform
// asks for a reason.
func (c *Client) WithdrawLibraryVersion(ctx context.Context, lib Library, id string, revision int, reason string) error {
	_, err := doNoContent(ctx, c, request{
		method: http.MethodPost,
		path:   lib.versionPath(id, revision, actionWithdraw),
		body:   requiredReasonInput{Reason: reason},
		op:     lib.routeVersion() + actionWithdraw,
	})

	return err
}

// listBySlug returns the lineages holding slug in an organization's library.
// The slug filter is exact, so the answer is zero or one entry.
func listBySlug[T any](ctx context.Context, c *Client, lib Library, orgID, slug string) ([]T, error) {
	query := url.Values{}
	query.Set("slug", slug)

	page, _, err := do[Page[T]](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "organizations", orgID, lib.collection},
		query:  query,
		op:     lib.routeOrg(),
	})
	if err != nil {
		return nil, err
	}

	return page.Data, nil
}

// createLineage creates a new lineage whose first draft holds document.
func createLineage[V any](ctx context.Context, c *Client, lib Library, orgID, slug string, document any) (*V, error) {
	version, _, err := do[V](ctx, c, request{
		method: http.MethodPost,
		path:   []string{"v1", "organizations", orgID, lib.collection},
		body:   createLineageRequest{Document: document, Slug: slug},
		op:     lib.routeOrg(),
	})

	return version, err
}

// cloneListing copies what a listing offers into the library, as a draft. When slug
// is taken by a lineage that exists, the copy becomes its next draft.
func cloneListing[V any](ctx context.Context, c *Client, lib Library, orgID, listingID, slug string) (*V, error) {
	version, _, err := do[V](ctx, c, request{
		method: http.MethodPost,
		path:   []string{"v1", "organizations", orgID, lib.collection + actionClone},
		body:   cloneListingRequest{ListingID: listingID, Slug: slug},
		op:     lib.routeOrg() + actionClone,
	})

	return version, err
}

// latestRevision returns the newest revision of a lineage, or nil when it has
// none. Versions are listed newest first, and an open draft always outranks
// every released revision, so one row answers both "is a draft open" and
// "what number comes next".
func latestRevision(ctx context.Context, c *Client, lib Library, id string) (*VersionSummary, error) {
	query := url.Values{}
	query.Set("limit", "1")

	page, _, err := do[Page[VersionSummary]](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", lib.collection, id, "versions"},
		query:  query,
		op:     lib.routeVersions(),
	})
	if err != nil {
		return nil, err
	}

	if len(page.Data) == 0 {
		return nil, nil //nolint:nilnil // "no revisions yet" is a valid answer
	}

	return &page.Data[0], nil
}

// getVersion reads one revision, document included.
func getVersion[V any](ctx context.Context, c *Client, lib Library, id string, revision int) (*V, error) {
	version, _, err := do[V](ctx, c, request{
		method: http.MethodGet,
		path:   lib.versionPath(id, revision, ""),
		op:     lib.routeVersion(),
	})

	return version, err
}

// createVersion opens a new draft revision holding document.
func createVersion[V any](ctx context.Context, c *Client, lib Library, id string, document any) (*V, error) {
	version, _, err := do[V](ctx, c, request{
		method: http.MethodPost,
		path:   []string{"v1", lib.collection, id, "versions"},
		body:   createVersionRequest{Document: document},
		op:     lib.routeVersions(),
	})

	return version, err
}

// replaceVersion overwrites the open draft at revision with document.
func replaceVersion[V any](
	ctx context.Context, c *Client, lib Library, id string, revision int, document any, expected *int,
) (*V, error) {
	version, _, err := do[V](ctx, c, request{
		method: http.MethodPut,
		path:   lib.versionPath(id, revision, ""),
		body:   replaceVersionRequest{Document: document, ExpectedVersion: expected},
		op:     lib.routeVersion(),
	})

	return version, err
}

// publishVersion releases the draft at revision.
func publishVersion[V any](ctx context.Context, c *Client, lib Library, id string, revision int) (*V, error) {
	version, _, err := do[V](ctx, c, request{
		method: http.MethodPost,
		path:   lib.versionPath(id, revision, actionPublish),
		op:     lib.routePublish(),
	})

	return version, err
}

// validateDocument judges document under scope without storing anything.
func validateDocument(
	ctx context.Context, c *Client, lib Library, orgID string, document any, scope string,
) (*SpecValidationResult, error) {
	result, _, err := do[SpecValidationResult](ctx, c, request{
		method: http.MethodPost,
		path:   []string{"v1", "organizations", orgID, lib.collection + actionValidate},
		body:   validateRequest{Document: document, Scope: scope},
		op:     lib.routeValidate(),
	})

	return result, err
}
