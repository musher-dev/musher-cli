package home

import (
	"context"
	"errors"

	"github.com/musher-dev/musher-cli/internal/auth"
	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/tui"
)

// organizationLister is the slice of the API client the identity lookup uses.
type organizationLister interface {
	ListOrganizations(ctx context.Context) ([]client.Organization, error)
}

// identityLoader adapts the identity endpoint (GET /v1/organizations) to the
// home screen's tui.IdentityLoader.
type identityLoader struct {
	api    organizationLister
	source auth.CredentialSource
}

// LoadIdentity implements tui.IdentityLoader.
func (l identityLoader) LoadIdentity(ctx context.Context) (tui.Identity, error) {
	identity := tui.Identity{Credential: string(l.source)}

	orgs, err := l.api.ListOrganizations(ctx)

	switch {
	case err == nil:
	case errors.Is(err, client.ErrUnauthenticated):
		return tui.Identity{}, tui.ErrNotAuthenticated
	case errors.Is(err, client.ErrForbidden):
		// The credential authenticated; it just may not list organizations.
		return identity, nil
	default:
		return tui.Identity{}, clierrors.Errorf("load identity: %w", err)
	}

	if len(orgs) > 0 {
		identity.Organization = orgs[0].Name
		identity.Handle = orgs[0].Handle
	}

	return identity, nil
}
