package platform

import (
	"context"
	"strings"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// RegistryCredentialAPI reads and changes an organization's registry logins.
type RegistryCredentialAPI interface {
	ListRegistryCredentialsPage(ctx context.Context, orgID, search string, limit int, cursor string) (*client.Page[client.RegistryCredential], error)
	GetRegistryCredential(ctx context.Context, orgID, credentialID string) (*client.RegistryCredential, error)
	CreateRegistryCredential(ctx context.Context, orgID string, input *client.CreateRegistryCredentialInput) (*client.RegistryCredential, error)
	UpdateRegistryCredential(ctx context.Context, orgID, credentialID string, input client.UpdateRegistryCredentialInput) (*client.RegistryCredential, error)
	VerifyRegistryCredential(ctx context.Context, orgID, credentialID string) (*client.RegistryCredential, error)
	DeleteRegistryCredential(ctx context.Context, orgID, credentialID string) error
}

// ListRegistryCredentialsInput selects registry credentials of the organization.
type ListRegistryCredentialsInput struct {
	PageInput

	// Search keeps the ones whose registry or name contains it.
	Search string
}

// ListRegistryCredentials lists the organization's registry credentials, newest
// first and without a secret.
func (s *Service) ListRegistryCredentials(
	ctx context.Context, input ListRegistryCredentialsInput,
) (*client.Page[client.RegistryCredential], error) {
	organization, err := s.Organization(ctx)
	if err != nil {
		return nil, err
	}

	page, err := client.Collect(ctx, input.Limit, input.Cursor,
		func(ctx context.Context, limit int, cursor string) (*client.Page[client.RegistryCredential], error) {
			return s.api.ListRegistryCredentialsPage(ctx, organization.ID, input.Search, limit, cursor)
		})
	if err != nil {
		return nil, Failure("Could not list the registry credentials", err)
	}

	return page, nil
}

// GetRegistryCredential finds a registry credential by its registry, name or ID.
func (s *Service) GetRegistryCredential(ctx context.Context, wanted string) (*client.RegistryCredential, error) {
	return find(ctx, s, wanted, &resource[client.RegistryCredential]{
		kind:  "registry credential",
		hint:  "See what exists with 'musher registry-credential list'",
		read:  s.api.GetRegistryCredential,
		owner: func(item *client.RegistryCredential) string { return item.OrganizationID },
		list: func(ctx context.Context, orgID, wanted string) ([]client.RegistryCredential, error) {
			return all(ctx, func(ctx context.Context, limit int, cursor string) (*client.Page[client.RegistryCredential], error) {
				return s.api.ListRegistryCredentialsPage(ctx, orgID, wanted, limit, cursor)
			})
		},
		describe: func(item *client.RegistryCredential) named {
			return named{id: item.ID, names: []string{item.RegistryHost, item.DisplayName}}
		},
	})
}

// CreateRegistryCredential stores a login for a registry, which has one at most.
// The platform tries it, and the answer says how that went.
func (s *Service) CreateRegistryCredential(
	ctx context.Context, input *client.CreateRegistryCredentialInput,
) (*client.RegistryCredential, error) {
	organization, err := s.Organization(ctx)
	if err != nil {
		return nil, err
	}

	credential, err := s.api.CreateRegistryCredential(ctx, organization.ID, input)
	if err == nil {
		return credential, nil
	}

	failure := Failure("Could not store the credential for "+input.RegistryHost, err)

	var cliErr *clierrors.CLIError
	if client.ProblemOf(err).Slug() == client.SlugResourceConflict && clierrors.As(failure, &cliErr) {
		return nil, cliErr.WithHint("A registry has one credential. Change it with 'musher registry-credential update " + input.RegistryHost + "'")
	}

	return nil, failure
}

// UpdateRegistryCredential changes what is not empty of a login. The platform tries
// a new username or secret, and the answer says how that went.
func (s *Service) UpdateRegistryCredential(
	ctx context.Context, credential *client.RegistryCredential, input client.UpdateRegistryCredentialInput,
) (*client.RegistryCredential, error) {
	changed, err := s.api.UpdateRegistryCredential(ctx, credential.OrganizationID, credential.ID, input)
	if err != nil {
		return nil, Failure("Could not change the credential for "+credential.RegistryHost, err)
	}

	return changed, nil
}

// VerifyRegistryCredential signs in to the registry with a stored login, and fails
// when the registry does not take it.
func (s *Service) VerifyRegistryCredential(ctx context.Context, wanted string) (*client.RegistryCredential, error) {
	credential, err := s.GetRegistryCredential(ctx, wanted)
	if err != nil {
		return nil, err
	}

	verified, err := s.api.VerifyRegistryCredential(ctx, credential.OrganizationID, credential.ID)
	if err != nil {
		return nil, Failure("Could not verify the credential for "+credential.RegistryHost, err)
	}

	if verified.VerificationStatus == client.RegistryVerified {
		return verified, nil
	}

	reason, hint := RegistryProblem(verified)

	return nil, &clierrors.CLIError{
		Message:   "The credential for " + verified.RegistryHost + " does not work: " + reason,
		Hint:      hint,
		Code:      clierrors.ExitGeneral,
		ErrorCode: "ERR-REGISTRY-" + strings.ToUpper(strings.ReplaceAll(messageOr(verified.LastVerificationErrorCode, "unknown"), "_", "-")),
	}
}

// RegistryProblem says why the last sign-in with a credential failed, and what to
// do about it.
func RegistryProblem(credential *client.RegistryCredential) (reason, hint string) {
	host := credential.RegistryHost
	again := "Try again with 'musher registry-credential verify " + host + "'"

	switch credential.LastVerificationErrorCode {
	case "unauthorized":
		return "the registry refuses the username or password",
			"Give it new ones with 'musher registry-credential update " + host + " --password'"
	case "forbidden":
		return "the registry knows the account and does not let it in", "Give the account, or its token, the right to pull images"
	case "timeout", "network":
		return "Musher could not reach the registry", "Check that " + host + " can be reached from the internet. " + again
	case "upstream_5xx":
		return "the registry has a problem of its own", again
	case "blocked_url":
		return "Musher does not connect to this address", "Use a registry with a public address"
	case "unsupported_auth":
		return "the registry has a way of signing in that Musher does not know", "Use a registry that takes a username and a password or token"
	case "auth_host_refused":
		return "the registry sends the sign-in to a host that is not its own, so Musher sent nothing",
			"Give the credential for the host that signs in"
	default:
		return "the platform does not say why", again
	}
}

// DeleteRegistryCredential deletes a login.
func (s *Service) DeleteRegistryCredential(
	ctx context.Context, credential *client.RegistryCredential,
) (*client.RegistryCredential, error) {
	if err := s.api.DeleteRegistryCredential(ctx, credential.OrganizationID, credential.ID); err != nil {
		return nil, Failure("Could not delete the credential for "+credential.RegistryHost, err)
	}

	return credential, nil
}
