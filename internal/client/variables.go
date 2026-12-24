package client

import (
	"cmp"
	"context"
	"net/http"
)

// Stable route templates for the variable operations.
const (
	routeVariables        = "/v1/organizations/{org}/variables"
	routeVariable         = "/v1/organizations/{org}/variables/{id}"
	routeVariableOverride = "/v1/organizations/{org}/variables/{id}/overrides/{environment}"
	routeResolution       = "/v1/deployments/{id}/resolution"
)

// JSON is any one JSON value, as it is written. Empty is null, or absent where a
// field may be.
type JSON string

// JSONNull is null, sent. An empty JSON is left out where a field may be.
const JSONNull JSON = "null"

// MarshalJSON writes the value as it is.
func (j JSON) MarshalJSON() ([]byte, error) { return []byte(cmp.Or(j, JSONNull)), nil }

// UnmarshalJSON keeps the value as it was written.
func (j *JSON) UnmarshalJSON(data []byte) error {
	*j = JSON(data)
	if *j == JSONNull {
		*j = ""
	}

	return nil
}

// Which environments may read a variable.
const (
	EnvironmentAccessAll    = "ALL"
	EnvironmentAccessListed = "LISTED"
)

// Variable is a value an organization keeps for its deployments to read.
type Variable struct {
	ID          string `json:"id"`
	Path        string `json:"path"`
	Description string `json:"description"`
	// IsSensitive says that the value is secret. The platform never returns one.
	IsSensitive bool `json:"isSensitive"`
	// OrganizationValue is what an environment without a value of its own reads, or
	// nil when only environments have one.
	OrganizationValue *VariableValue     `json:"organizationValue"`
	Overrides         []VariableOverride `json:"overrides"`
	// EnvironmentAccess is EnvironmentAccessAll, or EnvironmentAccessListed for the
	// ones in EnvironmentIDs only.
	EnvironmentAccess string   `json:"environmentAccess"`
	EnvironmentIDs    []string `json:"environmentIds"`
	CreatedAt         APITime  `json:"createdAt,omitzero"`
	UpdatedAt         APITime  `json:"updatedAt,omitzero"`
}

// VariableValue is one stored value: any JSON, and null when it is secret.
type VariableValue struct {
	ID      string `json:"id"`
	Value   JSON   `json:"value"`
	Version int    `json:"version"`
}

// VariableOverride is the value one environment reads instead.
type VariableOverride struct {
	EnvironmentID string `json:"environmentId"`
	ID            string `json:"id"`
	Value         JSON   `json:"value"`
	Version       int    `json:"version"`
}

// VariableOverrideInput is a value for one environment, for a new variable.
type VariableOverrideInput struct {
	EnvironmentID string `json:"environmentId"`
	Value         JSON   `json:"value"`
}

// CreateVariableInput makes a variable with a value, overrides or both.
type CreateVariableInput struct {
	Path              string                  `json:"path"`
	Value             JSON                    `json:"value,omitempty"`
	Overrides         []VariableOverrideInput `json:"overrides,omitempty"`
	IsSensitive       bool                    `json:"isSensitive,omitempty"`
	Description       string                  `json:"description,omitempty"`
	EnvironmentAccess string                  `json:"environmentAccess,omitempty"`
	EnvironmentIDs    []string                `json:"environmentIds,omitempty"`
}

// UpdateVariableInput changes what is set and leaves the rest.
type UpdateVariableInput struct {
	// Value is the new organization value. JSON null removes it.
	Value       JSON    `json:"value,omitempty"`
	IsSensitive bool    `json:"isSensitive,omitempty"`
	Description *string `json:"description,omitempty"`
	// EnvironmentAccess and EnvironmentIDs are sent together. The IDs are sent when
	// they are empty too: that is what EnvironmentAccessAll takes.
	EnvironmentAccess string    `json:"environmentAccess,omitempty"`
	EnvironmentIDs    *[]string `json:"environmentIds,omitempty"`
}

type variableOverrideInput struct {
	Value JSON `json:"value"`
}

// DeploymentResolution is what a deployment pinned when it was last resolved.
type DeploymentResolution struct {
	Record map[string]any `json:"record"`
}

// PinnedValue names the value of a variable that a deployment runs with.
type PinnedValue struct {
	// ID is a VariableValue's or a VariableOverride's.
	ID      string
	Version string
}

// PinnedVariable is the value of a variable the deployment runs with, or nil when
// it does not read the variable.
func (r *DeploymentResolution) PinnedVariable(path string) *PinnedValue {
	variables, _ := r.Record["variables"].(map[string]any) //nolint:errcheck // a record without variables reads none

	pinned, ok := variables[path].(map[string]any)
	if !ok {
		return nil
	}

	id, _ := pinned["identity"].(string)     //nolint:errcheck // an empty ID matches no value
	version, _ := pinned["version"].(string) //nolint:errcheck // and so does an empty version

	return &PinnedValue{ID: id, Version: version}
}

// ListVariables returns one page of an organization's variables, by path: the ones
// whose path contains search, or all.
func (c *Client) ListVariables(
	ctx context.Context, orgID, search string, limit int, cursor string,
) (*Page[Variable], error) {
	page, _, err := do[Page[Variable]](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "organizations", orgID, "variables"},
		query:  searchQuery(search, limit, cursor),
		op:     routeVariables,
	})

	return page, err
}

// GetVariable reads one variable.
func (c *Client) GetVariable(ctx context.Context, orgID, variableID string) (*Variable, error) {
	variable, _, err := do[Variable](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "organizations", orgID, "variables", variableID},
		op:     routeVariable,
	})

	return variable, err
}

// CreateVariable makes a variable.
func (c *Client) CreateVariable(ctx context.Context, orgID string, input *CreateVariableInput) (*Variable, error) {
	variable, _, err := do[Variable](ctx, c, request{
		method: http.MethodPost,
		path:   []string{"v1", "organizations", orgID, "variables"},
		body:   input,
		op:     routeVariables,
	})

	return variable, err
}

// UpdateVariable changes a variable.
func (c *Client) UpdateVariable(
	ctx context.Context, orgID, variableID string, input *UpdateVariableInput,
) (*Variable, error) {
	variable, _, err := do[Variable](ctx, c, request{
		method: http.MethodPatch,
		path:   []string{"v1", "organizations", orgID, "variables", variableID},
		body:   input,
		op:     routeVariable,
	})

	return variable, err
}

// SetVariableOverride gives a variable a value for one environment.
func (c *Client) SetVariableOverride(
	ctx context.Context, orgID, variableID, environmentID string, value JSON,
) (*Variable, error) {
	variable, _, err := do[Variable](ctx, c, request{
		method: http.MethodPut,
		path:   []string{"v1", "organizations", orgID, "variables", variableID, "overrides", environmentID},
		body:   variableOverrideInput{Value: value},
		op:     routeVariableOverride,
	})

	return variable, err
}

// DeleteVariableOverride removes the value one environment has. It reads the
// organization value again.
func (c *Client) DeleteVariableOverride(ctx context.Context, orgID, variableID, environmentID string) error {
	_, err := doNoContent(ctx, c, request{
		method: http.MethodDelete,
		path:   []string{"v1", "organizations", orgID, "variables", variableID, "overrides", environmentID},
		op:     routeVariableOverride,
	})

	return err
}

// DeleteVariable deletes a variable and all its values.
func (c *Client) DeleteVariable(ctx context.Context, orgID, variableID string) error {
	_, err := doNoContent(ctx, c, request{
		method: http.MethodDelete,
		path:   []string{"v1", "organizations", orgID, "variables", variableID},
		op:     routeVariable,
	})

	return err
}

// GetResolution reads what a deployment pinned. No value of a secret is in it.
func (c *Client) GetResolution(ctx context.Context, deploymentID string) (*DeploymentResolution, error) {
	resolution, _, err := do[DeploymentResolution](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "deployments", deploymentID, "resolution"},
		op:     routeResolution,
	})

	return resolution, err
}
