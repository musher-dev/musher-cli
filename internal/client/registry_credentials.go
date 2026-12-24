package client

import (
	"context"
	"net/http"
)

// Stable route templates for the registry credential operations.
const (
	routeRegistryCredentials      = "/v1/organizations/{org}/registry-credentials"
	routeRegistryCredential       = "/v1/organizations/{org}/registry-credentials/{id}"
	routeRegistryCredentialVerify = "/v1/organizations/{org}/registry-credentials/{id}:verify"
)

// What the last sign-in to a registry with a credential showed.
const (
	RegistryVerified   = "VERIFIED"
	RegistryFailed     = "FAILED"
	RegistryUnverified = "UNVERIFIED"
)

// RegistryCredential is a container-registry login an organization stored so
// the platform can pull private images. The secret itself is never returned. The
// platform sends its last four characters, and this leaves them out.
type RegistryCredential struct {
	ID                        string  `json:"id"`
	OrganizationID            string  `json:"organizationId"`
	DisplayName               string  `json:"displayName"`
	RegistryHost              string  `json:"registryHost"`
	Username                  string  `json:"username"`
	VerificationStatus        string  `json:"verificationStatus"`
	LastVerifiedAt            APITime `json:"lastVerifiedAt,omitzero"`
	LastVerificationErrorCode string  `json:"lastVerificationErrorCode"`
	CreatedAt                 APITime `json:"createdAt,omitzero"`
	UpdatedAt                 APITime `json:"updatedAt,omitzero"`
}

// CreateRegistryCredentialInput stores a login for a registry.
type CreateRegistryCredentialInput struct {
	DisplayName  string `json:"displayName"`
	RegistryHost string `json:"registryHost"`
	Username     string `json:"username"`
	Secret       string `json:"secret"`
}

// UpdateRegistryCredentialInput changes what is not empty. The registry never
// changes.
type UpdateRegistryCredentialInput struct {
	DisplayName string `json:"displayName,omitempty"`
	Username    string `json:"username,omitempty"`
	Secret      string `json:"secret,omitempty"`
}

// ListRegistryCredentials returns every registry credential an organization
// holds, following pagination.
func (c *Client) ListRegistryCredentials(ctx context.Context, orgID string) ([]RegistryCredential, error) {
	all, err := Collect(ctx, 0, "", func(ctx context.Context, limit int, cursor string) (*Page[RegistryCredential], error) {
		return c.ListRegistryCredentialsPage(ctx, orgID, "", limit, cursor)
	})
	if err != nil {
		return nil, err
	}

	return all.Data, nil
}

// ListRegistryCredentialsPage returns one page of an organization's registry
// credentials: the ones whose registry or name contains search, or all.
func (c *Client) ListRegistryCredentialsPage(
	ctx context.Context, orgID, search string, limit int, cursor string,
) (*Page[RegistryCredential], error) {
	page, _, err := do[Page[RegistryCredential]](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "organizations", orgID, "registry-credentials"},
		query:  searchQuery(search, limit, cursor),
		op:     routeRegistryCredentials,
	})

	return page, err
}

// GetRegistryCredential reads one login.
func (c *Client) GetRegistryCredential(
	ctx context.Context, orgID, credentialID string,
) (*RegistryCredential, error) {
	credential, _, err := do[RegistryCredential](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "organizations", orgID, "registry-credentials", credentialID},
		op:     routeRegistryCredential,
	})

	return credential, err
}

// CreateRegistryCredential stores a login. The platform tries it before it answers.
func (c *Client) CreateRegistryCredential(
	ctx context.Context, orgID string, input *CreateRegistryCredentialInput,
) (*RegistryCredential, error) {
	credential, _, err := do[RegistryCredential](ctx, c, request{
		method: http.MethodPost,
		path:   []string{"v1", "organizations", orgID, "registry-credentials"},
		body:   input,
		op:     routeRegistryCredentials,
	})

	return credential, err
}

// UpdateRegistryCredential changes a login. The platform tries a new username or
// secret before it answers.
func (c *Client) UpdateRegistryCredential(
	ctx context.Context, orgID, credentialID string, input UpdateRegistryCredentialInput,
) (*RegistryCredential, error) {
	credential, _, err := do[RegistryCredential](ctx, c, request{
		method: http.MethodPatch,
		path:   []string{"v1", "organizations", orgID, "registry-credentials", credentialID},
		body:   input,
		op:     routeRegistryCredential,
	})

	return credential, err
}

// VerifyRegistryCredential signs in to the registry with a stored login, and
// answers how that went.
func (c *Client) VerifyRegistryCredential(
	ctx context.Context, orgID, credentialID string,
) (*RegistryCredential, error) {
	credential, _, err := do[RegistryCredential](ctx, c, request{
		method: http.MethodPost,
		path:   []string{"v1", "organizations", orgID, "registry-credentials", credentialID + ":verify"},
		op:     routeRegistryCredentialVerify,
	})

	return credential, err
}

// DeleteRegistryCredential deletes a login.
func (c *Client) DeleteRegistryCredential(ctx context.Context, orgID, credentialID string) error {
	_, err := doNoContent(ctx, c, request{
		method: http.MethodDelete,
		path:   []string{"v1", "organizations", orgID, "registry-credentials", credentialID},
		op:     routeRegistryCredential,
	})

	return err
}
