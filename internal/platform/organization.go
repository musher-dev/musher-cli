package platform

import (
	"context"
	"strings"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// OrganizationAPI reads the organizations a credential can act in.
type OrganizationAPI interface {
	ListOrganizations(ctx context.Context) ([]client.Organization, error)
}

// Organization returns the organization of the scope.
func (s *Service) Organization(ctx context.Context) (*client.Organization, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.organization != nil {
		return s.organization, nil
	}

	organization, err := ResolveOrganization(ctx, s.api, s.scope.Organization)
	if err != nil {
		return nil, err
	}

	s.organization = organization

	return organization, nil
}

// ResolveOrganization finds an organization by ID, handle or name.
//
// With none asked for it is the credential's first, which is the answer for the
// overwhelmingly common single-organization case.
func ResolveOrganization(ctx context.Context, api OrganizationAPI, wanted string) (*client.Organization, error) {
	organizations, err := api.ListOrganizations(ctx)
	if err != nil {
		return nil, Failure("Could not resolve the organization", err)
	}

	if len(organizations) == 0 {
		return nil, &clierrors.CLIError{
			Message: "This credential can act in no organization",
			Hint:    "Check the key with 'musher auth status'",
			Code:    clierrors.ExitPermission,
		}
	}

	wanted = strings.TrimSpace(wanted)
	if wanted == "" {
		return &organizations[0], nil
	}

	found, err := lookup("organization", wanted, organizations, func(item *client.Organization) named {
		return named{id: item.ID, names: []string{item.Handle, item.Name}}
	})
	if err != nil || found != nil {
		return found, err
	}

	return nil, &clierrors.CLIError{
		Message: "Organization " + wanted + " is not visible to this credential",
		Hint:    "List what the credential can see with 'musher auth status'",
		Code:    clierrors.ExitNotFound,
	}
}
