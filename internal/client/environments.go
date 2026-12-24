package client

import (
	"context"
	"net/http"
)

// Stable route templates for the environment operations.
const (
	routeOrgEnvironments    = "/v1/organizations/{org}/environments"
	routeEnvironment        = "/v1/environments/{id}"
	routeEnvironmentDefault = "/v1/environments/{id}:markAsDefault"
	routeEnvironmentArchive = "/v1/environments/{id}:archive"
)

// EnvironmentStatusActive is the only status a deploy may target.
const EnvironmentStatusActive = "ACTIVE"

// EnvironmentStatusAll lists archived environments beside the active ones.
const EnvironmentStatusAll = "ALL"

// Environment is a deployment target within an organization.
type Environment struct {
	ID             string `json:"id"`
	Slug           string `json:"slug"`
	Name           string `json:"name"`
	IsDefault      bool   `json:"isDefault"`
	Status         string `json:"status"`
	OrganizationID string `json:"organizationId"`
	// DeploymentCount is how many live deployments run in it.
	DeploymentCount int     `json:"deploymentCount"`
	CreatedAt       APITime `json:"createdAt,omitzero"`
}

// CreateEnvironmentInput makes an environment. Its slug never changes.
type CreateEnvironmentInput struct {
	Slug      string `json:"slug"`
	Name      string `json:"name"`
	IsDefault bool   `json:"isDefault,omitempty"`
}

type renameEnvironmentInput struct {
	Name string `json:"name"`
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

// GetEnvironment reads one environment.
func (c *Client) GetEnvironment(ctx context.Context, environmentID string) (*Environment, error) {
	environment, _, err := do[Environment](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "environments", environmentID},
		op:     routeEnvironment,
	})

	return environment, err
}

// CreateEnvironment makes an environment in an organization.
func (c *Client) CreateEnvironment(
	ctx context.Context, orgID string, input CreateEnvironmentInput,
) (*Environment, error) {
	environment, _, err := do[Environment](ctx, c, request{
		method: http.MethodPost,
		path:   []string{"v1", "organizations", orgID, "environments"},
		body:   input,
		op:     routeOrgEnvironments,
	})

	return environment, err
}

// RenameEnvironment changes the name of an environment, and never its slug.
func (c *Client) RenameEnvironment(ctx context.Context, environmentID, name string) (*Environment, error) {
	environment, _, err := do[Environment](ctx, c, request{
		method: http.MethodPatch,
		path:   []string{"v1", "environments", environmentID},
		body:   renameEnvironmentInput{Name: name},
		op:     routeEnvironment,
	})

	return environment, err
}

// MarkEnvironmentAsDefault makes an environment the one a new deployment goes to.
func (c *Client) MarkEnvironmentAsDefault(ctx context.Context, environmentID string) (*Environment, error) {
	environment, _, err := do[Environment](ctx, c, request{
		method: http.MethodPost,
		path:   []string{"v1", "environments", environmentID + ":markAsDefault"},
		op:     routeEnvironmentDefault,
	})

	return environment, err
}

// ArchiveEnvironment retires an environment for good.
func (c *Client) ArchiveEnvironment(ctx context.Context, environmentID, reason string) (*Environment, error) {
	environment, _, err := do[Environment](ctx, c, request{
		method: http.MethodPost,
		path:   []string{"v1", "environments", environmentID + ":archive"},
		body:   requiredReasonInput{Reason: reason},
		op:     routeEnvironmentArchive,
	})

	return environment, err
}
