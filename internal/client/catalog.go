package client

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
)

// Stable route templates for deploying an app from the catalog.
const (
	routeListingBySlug = "/v1/catalog/listings:bySlug"
	routeListingCost   = "/v1/catalog/listings/{listing}/cost-estimate"
	routeDeployForm    = "/v1/blueprints/{blueprint}/versions/{revision}/deploy-form"
	routeDeployListing = "/v1/organizations/{org}/deployments:cloneFromListing"
)

const (
	// ListingBlueprint is the item type of a listing that deploys as an app.
	ListingBlueprint = "BLUEPRINT"

	// FieldSubmitted is the kind of a deploy form field that takes a value;
	// any other kind chooses a connection.
	FieldSubmitted = "SUBMITTED"

	// RatePlaceholder marks an estimate that is not a settled price.
	RatePlaceholder = "PLACEHOLDER"
)

// Listing is an app or component in the catalog. A component's has no
// blueprint.
type Listing struct {
	ID               string `json:"id"`
	Slug             string `json:"slug"`
	DisplayName      string `json:"displayName"`
	Summary          string `json:"summary"`
	ItemType         string `json:"itemType"`
	BlueprintID      string `json:"blueprintId"`
	BlueprintVersion int    `json:"blueprintVersion"`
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
}

// DeployListingInput is the body of deployments:cloneFromListing.
type DeployListingInput struct {
	ListingID     string         `json:"listingId"`
	Name          string         `json:"name"`
	EnvironmentID string         `json:"environmentId,omitempty"`
	Replicas      int            `json:"replicas,omitempty"`
	Parameters    map[string]any `json:"parameters,omitempty"`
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
		method:     http.MethodPost,
		path:       []string{"v1", "organizations", orgID, "deployments:cloneFromListing"},
		body:       input,
		idempotent: true,
		op:         routeDeployListing,
	})

	return deployment, err
}
