package platform

import (
	"context"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// EndpointAPI reads and changes one address of a deployment.
type EndpointAPI interface {
	GetEndpoint(ctx context.Context, orgID, endpointID string) (*client.Endpoint, error)
	SetEndpointViewers(ctx context.Context, orgID, endpointID, viewers string) (*client.Endpoint, error)
	SetEndpointPreview(ctx context.Context, orgID, endpointID string, enabled bool) (*client.EndpointPreview, error)
}

// EndpointInfo is an address of a deployment.
type EndpointInfo struct {
	ID string `json:"id"`
	// Name is its part of the app and its own name, such as web/http.
	Name         string `json:"name"`
	DeploymentID string `json:"deploymentId"`
	// URL is the whole public address, or empty for a private one.
	URL            string `json:"url"`
	PrivateAddress string `json:"privateAddress"`
	Protocol       string `json:"protocol"`
	Visibility     string `json:"visibility"`
	State          string `json:"state"`
	// ServingStatus says whether the URL answers, and ServingMessage why not.
	ServingStatus  string `json:"servingStatus"`
	ServingMessage string `json:"servingMessage"`
	// Access is who may open the URL, and null for a private one.
	Access *client.EndpointAccess `json:"access"`
	// Preview is the new setting, for a change of it.
	Preview *client.EndpointPreview `json:"preview,omitempty"`
}

func endpointInfo(endpoint *client.Endpoint) *EndpointInfo {
	info := &EndpointInfo{
		ID: endpoint.ID, Name: endpoint.Node + "/" + endpoint.Name, DeploymentID: endpoint.DeploymentID, URL: endpoint.PublicURL,
		PrivateAddress: endpoint.PrivateAddress, Protocol: endpoint.Protocol, Visibility: endpoint.Visibility, State: endpoint.State,
		ServingStatus: endpoint.ServingStatus, ServingMessage: endpoint.ServingStatusMessage, Access: endpoint.Access,
	}

	if info.URL != "" && endpoint.PublicScheme != "" {
		info.URL = endpoint.PublicScheme + "://" + info.URL
	}

	return info
}

// ListEndpoints lists the addresses of a deployment.
func (s *Service) ListEndpoints(ctx context.Context, target *DeploymentTarget) (*client.Page[*EndpointInfo], error) {
	endpoints, err := s.endpoints(ctx, target)
	if err != nil {
		return nil, err
	}

	page := &client.Page[*EndpointInfo]{Data: make([]*EndpointInfo, 0, len(endpoints))}
	for index := range endpoints {
		page.Data = append(page.Data, endpointInfo(&endpoints[index]))
	}

	return page, nil
}

func (s *Service) endpoints(ctx context.Context, target *DeploymentTarget) ([]client.Endpoint, error) {
	endpoints, err := s.api.ListEndpoints(ctx, target.Deployment.Metadata.OrganizationID, target.ID())
	if err != nil {
		return nil, Failure("Could not list the endpoints of "+target.Name(), err)
	}

	return endpoints, nil
}

// GetEndpoint finds an endpoint of a deployment by its name, or any of the
// organization by its ID when target is nil.
func (s *Service) GetEndpoint(ctx context.Context, target *DeploymentTarget, wanted string) (*EndpointInfo, error) {
	if target == nil {
		return s.endpointByID(ctx, wanted)
	}

	endpoints, err := s.endpoints(ctx, target)
	if err != nil {
		return nil, err
	}

	// Its full name, its own, the part of the app, or where it is reached: each
	// names one in most apps, and more than one match is an error.
	found, err := lookup("endpoint", wanted, endpoints, func(item *client.Endpoint) named {
		return named{id: item.ID, names: []string{item.Node + "/" + item.Name, item.Name, item.Node, item.PublicURL, endpointInfo(item).URL}}
	})
	if err != nil {
		return nil, err
	}

	if found == nil {
		return nil, &clierrors.CLIError{
			Message: target.Name() + " has no endpoint named " + wanted,
			Hint:    "See them with 'musher endpoint list --deployment " + target.Name() + "'",
			Code:    clierrors.ExitNotFound,
		}
	}

	return endpointInfo(found), nil
}

func (s *Service) endpointByID(ctx context.Context, endpointID string) (*EndpointInfo, error) {
	organization, err := s.Organization(ctx)
	if err != nil {
		return nil, err
	}

	endpoint, err := s.api.GetEndpoint(ctx, organization.ID, endpointID)

	switch {
	case err == nil:
		return endpointInfo(endpoint), nil
	case IsNotFound(err):
		return nil, &clierrors.CLIError{
			Message: "No endpoint with the ID " + endpointID + " in the organization " + organization.Label(),
			Hint:    "See a deployment's with 'musher endpoint list --deployment <name>'",
			Code:    clierrors.ExitNotFound,
		}
	default:
		return nil, Failure("Could not read the endpoint", err)
	}
}

// SetEndpointViewers chooses who may open an endpoint that asks for a sign-in:
// client.ViewersManagers or client.ViewersMembers.
func (s *Service) SetEndpointViewers(ctx context.Context, endpoint *EndpointInfo, viewers string) (*EndpointInfo, error) {
	switch {
	case endpoint.Access == nil:
		return nil, refuse(endpoint.Name+" is private, so nobody opens it from outside", "Only a public endpoint that asks for a sign-in takes --allow")
	case endpoint.Access.Mode != client.AccessRestricted:
		return nil, refuse(endpoint.Name+" is open to everybody and asks for no sign-in",
			"The app's component decides whether an endpoint asks for a sign-in. Change it there, and deploy again")
	}

	organization, err := s.Organization(ctx)
	if err != nil {
		return nil, err
	}

	changed, err := s.api.SetEndpointViewers(ctx, organization.ID, endpoint.ID, viewers)
	if err != nil {
		return nil, Failure("Could not change who may open "+endpoint.Name, err)
	}

	return endpointInfo(changed), nil
}

// SetEndpointPreview allows or stops screenshots of an endpoint's page.
func (s *Service) SetEndpointPreview(ctx context.Context, endpoint *EndpointInfo, enabled bool) (*EndpointInfo, error) {
	organization, err := s.Organization(ctx)
	if err != nil {
		return nil, err
	}

	preview, err := s.api.SetEndpointPreview(ctx, organization.ID, endpoint.ID, enabled)
	if err != nil {
		return nil, Failure("Could not change the preview of "+endpoint.Name, err)
	}

	changed := *endpoint
	changed.Preview = preview

	return &changed, nil
}
