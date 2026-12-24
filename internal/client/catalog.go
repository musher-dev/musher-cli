package client

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
)

// Stable route templates for deploying an app from the catalog.
const (
	routeListings      = "/v1/catalog/listings"
	routeListing       = routeListings + "/{listing}"
	routeListingBySlug = routeListings + ":bySlug"
	routeListingCost   = routeListing + "/cost-estimate"
	routeDeployForm    = "/v1/blueprints/{blueprint}/versions/{revision}/deploy-form"
	routeDeployListing = "/v1/organizations/{org}/deployments:cloneFromListing"
)

const (
	// ListingBlueprint is the item type of a listing that deploys as an app.
	ListingBlueprint = "BLUEPRINT"
	// ListingComponent is the item type of a listing that is a part to build with.
	ListingComponent = "COMPONENT"

	// FieldSubmitted is the kind of a deploy form field that takes a value;
	// any other kind chooses a connection.
	FieldSubmitted = "SUBMITTED"

	// RatePlaceholder marks an estimate that is not a settled price.
	RatePlaceholder = "PLACEHOLDER"
)

// ListingCategories are the categories of the catalog.
var ListingCategories = []string{
	"AGENTS", "AUTOMATION", "COMMUNICATION", "DATABASES", "DEVELOPER_TOOLS", "INFRASTRUCTURE", "MEDIA",
	"MODELS", "NETWORKING", "OBSERVABILITY", "PRODUCTIVITY", "SECURITY", "STORAGE",
}

// Listing is an app or component in the catalog. A component's has no
// blueprint.
type Listing struct {
	ID               string `json:"id"`
	Slug             string `json:"slug"`
	DisplayName      string `json:"displayName"`
	Summary          string `json:"summary"`
	ItemType         string `json:"itemType"`
	Category         string `json:"category"`
	LifecycleStage   string `json:"lifecycleStage"`
	License          string `json:"license"`
	HomepageURL      string `json:"homepageURL"`
	BlueprintID      string `json:"blueprintId"`
	BlueprintVersion int    `json:"blueprintVersion"`
	// RequiredParameterCount is how many values it cannot be deployed without.
	RequiredParameterCount *int `json:"requiredParameterCount"`
	// Hardware is nil for a component.
	Hardware  *ListingHardware  `json:"hardwareSummary"`
	Publisher *ListingPublisher `json:"publisher"`
}

// ListingHardware is what an app needs to run on.
type ListingHardware struct {
	RequiresGPU bool `json:"requiresGpu"`
}

// ListingPublisher is who put a listing into the catalog.
type ListingPublisher struct {
	DisplayName string `json:"displayName"`
}

// ListingFilter selects listings. Search looks in their names and summaries.
type ListingFilter struct {
	Search   string
	ItemType string
	Category string
}

// ListingCost is what running one replica of each part of a listing costs.
// Rates are decimal strings. Only compute is in them.
type ListingCost struct {
	HourlyRate           string     `json:"hourlyRate"`
	EstimatedMonthlyRate string     `json:"estimatedMonthlyRate"`
	Currency             string     `json:"currency"`
	RateStatus           string     `json:"rateStatus"`
	Complete             bool       `json:"complete"`
	Nodes                []NodeCost `json:"nodes"`
}

// NodeCost is one part of a listing. An external one runs nothing.
type NodeCost struct {
	Node           string `json:"node"`
	ComputeProfile string `json:"computeProfile"`
	External       bool   `json:"external"`
}

// DeployForm is what deploying a blueprint revision asks for.
type DeployForm struct {
	Fields []DeployField `json:"fields"`
}

// DeployField is one value, or connection, a deploy form asks for. Schema is
// the JSON Schema the value has to satisfy.
type DeployField struct {
	Name        string         `json:"name"`
	Label       string         `json:"label"`
	Description string         `json:"description"`
	Kind        string         `json:"kind"`
	Sensitive   bool           `json:"sensitive"`
	Required    bool           `json:"required"`
	Schema      map[string]any `json:"schema"`
	// Default is what it is when it is not given.
	Default any `json:"default,omitempty"`
	// Options are the values to choose from, when there are such.
	Options []DeployOption `json:"options,omitempty"`
}

// DeployOption is one value a field offers.
type DeployOption struct {
	Label string `json:"label"`
	Value any    `json:"value"`
}

// DeployListingInput is the body of deployments:cloneFromListing.
type DeployListingInput struct {
	ListingID     string         `json:"listingId"`
	Name          string         `json:"name"`
	EnvironmentID string         `json:"environmentId,omitempty"`
	Replicas      int            `json:"replicas,omitempty"`
	Parameters    map[string]any `json:"parameters,omitempty"`
}

// ListListings lists one page of the catalog, those Musher recommends first. Those
// that match a search have no order.
func (c *Client) ListListings(ctx context.Context, filter ListingFilter, limit int, cursor string) (*Page[Listing], error) {
	path, route, query := "listings", routeListings, pageQuery(limit, cursor)
	if filter.Search != "" {
		path, route = path+":search", route+":search"

		query.Set("q", filter.Search)
	}

	if filter.ItemType != "" {
		query.Set("item_type", filter.ItemType)
	}

	if filter.Category != "" {
		query.Set("category", filter.Category)
	}

	page, _, err := do[Page[Listing]](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "catalog", path},
		query:  query,
		op:     route,
	})

	return page, err
}

// GetListing reads a listing by its ID.
func (c *Client) GetListing(ctx context.Context, listingID string) (*Listing, error) {
	listing, _, err := do[Listing](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "catalog", "listings", listingID},
		op:     routeListing,
	})

	return listing, err
}

// GetListingBySlug reads the published listing with this slug.
func (c *Client) GetListingBySlug(ctx context.Context, slug string) (*Listing, error) {
	listing, _, err := do[Listing](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "catalog", "listings:bySlug"},
		query:  url.Values{"slug": {slug}},
		op:     routeListingBySlug,
	})

	return listing, err
}

// GetListingCost estimates what an app from the catalog costs to run.
func (c *Client) GetListingCost(ctx context.Context, listingID string) (*ListingCost, error) {
	cost, _, err := do[ListingCost](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "catalog", "listings", listingID, "cost-estimate"},
		op:     routeListingCost,
	})

	return cost, err
}

// GetDeployForm reads what deploying a blueprint revision asks for.
func (c *Client) GetDeployForm(ctx context.Context, blueprintID string, revision int) (*DeployForm, error) {
	form, _, err := do[DeployForm](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "blueprints", blueprintID, "versions", strconv.Itoa(revision), "deploy-form"},
		op:     routeDeployForm,
	})

	return form, err
}

// DeployListing deploys an app from the catalog as it is. The returned
// deployment is already on its way: there is no second request to make.
func (c *Client) DeployListing(ctx context.Context, orgID string, input DeployListingInput) (*Deployment, error) {
	deployment, _, err := do[Deployment](ctx, c, request{
		method: http.MethodPost,
		path:   []string{"v1", "organizations", orgID, "deployments:cloneFromListing"},
		body:   input,
		op:     routeDeployListing,
	})

	return deployment, err
}
