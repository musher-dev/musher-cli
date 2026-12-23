package client

import (
	"context"
	"net/http"
	"net/url"
)

// routeOrgEnvironments is the stable route template for the environment list.
const routeOrgEnvironments = "/v1/organizations/{org}/environments"

// EnvironmentStatusActive is the only status a deploy may target.
const EnvironmentStatusActive = "ACTIVE"

// Environment is a deployment target within an organization.
type Environment struct {
	ID             string `json:"id"`
	Slug           string `json:"slug,omitempty"`
	Name           string `json:"name"`
	IsDefault      bool   `json:"isDefault,omitempty"`
	Status         string `json:"status,omitempty"`
	OrganizationID string `json:"organizationId,omitempty"`
}

// Label returns the friendliest name the environment carries.
func (e *Environment) Label() string {
	if e.Name != "" {
		return e.Name
	}

	return e.Slug
}

// ListEnvironments returns the organization's environments filtered by status.
// An empty status requests every environment.
func (c *Client) ListEnvironments(ctx context.Context, orgID, status string) ([]Environment, error) {
	query := url.Values{}
	if status != "" {
		query.Set("status", status)
	}

	page, _, err := do[Page[Environment]](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "organizations", orgID, "environments"},
		query:  query,
		op:     routeOrgEnvironments,
	})
	if err != nil {
		return nil, err
	}

	return page.Data, nil
}
