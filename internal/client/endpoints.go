package client

import (
	"context"
	"net/http"
	"strings"
)

// Stable route templates for the endpoint operations.
const (
	routeDeploymentEndpoints = "/v1/organizations/{org}/deployments/{id}/endpoints"
	routeEndpoint            = "/v1/organizations/{org}/endpoints/{id}"
	routeEndpointAccess      = "/v1/organizations/{org}/endpoints/{id}:setAccessPolicy"
	routeEndpointPreview     = "/v1/organizations/{org}/endpoints/{id}:setPreviewCapture"
)

// Endpoint states.
const (
	EndpointStatePending  = "PENDING"
	EndpointStateActive   = "ACTIVE"
	EndpointStateDisabled = "DISABLED"
)

// Endpoint visibilities.
const (
	VisibilityPublic  = "PUBLIC"
	VisibilityPrivate = "PRIVATE"
)

// Endpoint is a published network address for a deployment.
//
// This — not the Deployment document — is where a deployment's URL comes from.
// A deployment can be ACTIVE and READY for a beat before its endpoint reaches
// ACTIVE, which is exactly why `--wait-for url` exists.
type Endpoint struct {
	ID        string `json:"id,omitempty"`
	PublicURL string `json:"publicUrl,omitempty"`
	Protocol  string `json:"publicProtocol,omitempty"`
	// PublicScheme goes in front of PublicURL. TCP and UDP have none.
	PublicScheme  string `json:"publicScheme,omitempty"`
	ContainerPort int    `json:"containerPort,omitempty"`
	Visibility    string `json:"visibility,omitempty"`
	State         string `json:"state,omitempty"`

	// Name is the component's word for it, and Node the part of the app it is of.
	Name           string `json:"endpointName,omitempty"`
	Node           string `json:"nodeName,omitempty"`
	DeploymentID   string `json:"deploymentId,omitempty"`
	PrivateAddress string `json:"privateAddress,omitempty"`
	// ServingStatus is NOT_PUBLISHED, PROPAGATING, SERVING, NOT_SERVING or BLOCKED,
	// or empty for one that is not public.
	ServingStatus        string `json:"servingStatus,omitempty"`
	ServingStatusMessage string `json:"servingStatusMessage,omitempty"`
	// Access is who may open a public endpoint, and nil for a private one.
	Access *EndpointAccess `json:"access,omitempty"`
}

// EndpointAccess is who may open a public endpoint.
type EndpointAccess struct {
	// Mode is AccessOpen or AccessRestricted.
	Mode string `json:"mode"`
	// AllowedViewers is ViewersManagers or ViewersMembers, or empty for an open one.
	AllowedViewers string `json:"allowedViewers"`
}

// Who may open an endpoint: anyone, or people who sign in to Musher.
const (
	AccessOpen       = "OPEN"
	AccessRestricted = "RESTRICTED"
)

// Who a restricted endpoint admits: members who may change the deployment, or
// every member who may see it.
const (
	ViewersManagers = "DEPLOYMENT_MANAGERS"
	ViewersMembers  = "ORGANIZATION_MEMBERS"
)

type endpointAccessInput struct {
	AllowedViewers string `json:"allowedViewers"`
}

type endpointPreviewInput struct {
	IsCaptureEnabled bool `json:"isCaptureEnabled"`
}

// EndpointPreview says whether Musher takes screenshots of an endpoint's page.
type EndpointPreview struct {
	IsCaptureEnabled bool   `json:"isCaptureEnabled"`
	Status           string `json:"status"`
	StatusReason     string `json:"statusReason"`
}

// IsLive reports whether the endpoint is publicly reachable right now.
func (e *Endpoint) IsLive() bool {
	return e.PublicURL != "" && e.Visibility == VisibilityPublic && e.State == EndpointStateActive
}

// ListEndpoints returns the endpoints published for a deployment.
func (c *Client) ListEndpoints(ctx context.Context, orgID, deploymentID string) ([]Endpoint, error) {
	page, _, err := do[Page[Endpoint]](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "organizations", orgID, "deployments", deploymentID, "endpoints"},
		op:     routeDeploymentEndpoints,
	})
	if err != nil {
		return nil, err
	}

	return page.Data, nil
}

// GetEndpoint reads one endpoint of an organization.
func (c *Client) GetEndpoint(ctx context.Context, orgID, endpointID string) (*Endpoint, error) {
	endpoint, _, err := do[Endpoint](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "organizations", orgID, "endpoints", endpointID},
		op:     routeEndpoint,
	})

	return endpoint, err
}

// SetEndpointViewers chooses who a restricted endpoint admits.
func (c *Client) SetEndpointViewers(ctx context.Context, orgID, endpointID, viewers string) (*Endpoint, error) {
	endpoint, _, err := do[Endpoint](ctx, c, request{
		method: http.MethodPost,
		path:   []string{"v1", "organizations", orgID, "endpoints", endpointID + ":setAccessPolicy"},
		body:   endpointAccessInput{AllowedViewers: viewers},
		op:     routeEndpointAccess,
	})

	return endpoint, err
}

// SetEndpointPreview allows or stops screenshots of an endpoint's page. Stopping
// deletes the last one.
func (c *Client) SetEndpointPreview(
	ctx context.Context, orgID, endpointID string, enabled bool,
) (*EndpointPreview, error) {
	preview, _, err := do[EndpointPreview](ctx, c, request{
		method: http.MethodPost,
		path:   []string{"v1", "organizations", orgID, "endpoints", endpointID + ":setPreviewCapture"},
		body:   endpointPreviewInput{IsCaptureEnabled: enabled},
		op:     routeEndpointPreview,
	})

	return preview, err
}

// URL is the public address as a browser takes it, or "" without one. A TCP or UDP
// address has no scheme.
func (e *Endpoint) URL() string {
	if e.PublicURL == "" || e.PublicScheme == "" || strings.Contains(e.PublicURL, "://") {
		return e.PublicURL
	}

	return e.PublicScheme + "://" + e.PublicURL
}

// PublicURL returns the first live public URL among endpoints, or "".
//
// Ordering is the server's; the CLI does not try to rank endpoints, because a
// workload with several public ports has no single "main" one and inventing a
// preference would make the printed URL unstable across deploys.
func PublicURL(endpoints []Endpoint) string {
	for i := range endpoints {
		if endpoints[i].IsLive() {
			return endpoints[i].URL()
		}
	}

	return ""
}
