package client

import (
	"context"
	"net/http"
)

// routeOrgEnvironments is the stable route template for the environment list.
const routeOrgEnvironments = "/v1/organizations/{org}/environments"

// EnvironmentStatusActive is the only status a deploy may target.
const EnvironmentStatusActive = "ACTIVE"

// EnvironmentStatusAll lists archived environments beside the active ones.
const EnvironmentStatusAll = "ALL"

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

// ListEnvironments returns every environment of the organization with this
// status. An empty status is the server's default, the active ones.
func (c *Client) ListEnvironments(ctx context.Context, orgID, status string) ([]Environment, error) {
	all, err := Collect(ctx, 0, "", func(ctx context.Context, limit int, cursor string) (*Page[Environment], error) {
		return c.ListEnvironmentsPage(ctx, orgID, status, limit, cursor)
	})
	if err != nil {
		return nil, err
	}

	return all.Data, nil
}

// ListEnvironmentsPage returns one page of an organization's environments.
func (c *Client) ListEnvironmentsPage(
	ctx context.Context, orgID, status string, limit int, cursor string,
) (*Page[Environment], error) {
	query := pageQuery(limit, cursor)
	if status != "" {
		query.Set("status", status)
	}

	page, _, err := do[Page[Environment]](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "organizations", orgID, "environments"},
		query:  query,
		op:     routeOrgEnvironments,
	})

	return page, err
}
