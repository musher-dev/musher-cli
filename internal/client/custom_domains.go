package client

import (
	"context"
	"net/http"
)

// Stable route templates for the custom domain operations.
const (
	routeDeploymentDomains  = "/v1/deployments/{id}/custom-domains"
	routeCustomDomain       = "/v1/custom-domains/{id}"
	routeCustomDomainVerify = "/v1/custom-domains/{id}:verify"
	routeCustomDomainRetire = "/v1/custom-domains/{id}:retire"
)

// The DNS records that can prove that a domain is a person's own.
const (
	VerifyByTXT   = "DNS_TXT"
	VerifyByCNAME = "DNS_CNAME"
)

// How far the proof of a domain is.
const (
	DomainPending  = "PENDING"
	DomainVerified = "VERIFIED"
	DomainFailed   = "FAILED"
	DomainExpired  = "EXPIRED"
)

// CustomDomain is a hostname of a person's own, bound to a deployment.
type CustomDomain struct {
	Metadata CustomDomainMetadata `json:"metadata"`
	Spec     CustomDomainSpec     `json:"spec"`
	Status   CustomDomainStatus   `json:"status"`
}

// CustomDomainMetadata says which domain it is.
type CustomDomainMetadata struct {
	ID             string  `json:"id"`
	DeploymentID   string  `json:"deploymentId"`
	OrganizationID string  `json:"organizationId"`
	CreatedAt      APITime `json:"createdAt"`
}

// CustomDomainSpec is what was asked for.
type CustomDomainSpec struct {
	Hostname string `json:"hostname"`
	// VerificationMethod is VerifyByTXT, VerifyByCNAME or HTTP_TOKEN.
	VerificationMethod string `json:"verificationMethod"`
}

// CustomDomainStatus is how far the domain is.
type CustomDomainStatus struct {
	// Status is PENDING, ACTIVE, SUSPENDED or RETIRED.
	Status             string      `json:"status"`
	VerificationStatus string      `json:"verificationStatus"`
	DNSRecords         []DNSRecord `json:"dnsRecords"`
	LastCheckedAt      APITime     `json:"lastCheckedAt"`
	VerifiedAt         APITime     `json:"verifiedAt"`
}

// DNSRecord is a record to add where the domain is managed.
type DNSRecord struct {
	Type  string `json:"type"`
	Name  string `json:"name"`
	Value string `json:"value"`
}

type createCustomDomainInput struct {
	Hostname           string `json:"hostname"`
	VerificationMethod string `json:"verificationMethod,omitempty"`
}

// ListCustomDomains returns one page of a deployment's custom domains.
func (c *Client) ListCustomDomains(
	ctx context.Context, deploymentID string, limit int, cursor string,
) (*Page[CustomDomain], error) {
	page, _, err := do[Page[CustomDomain]](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "deployments", deploymentID, "custom-domains"},
		query:  pageQuery(limit, cursor),
		op:     routeDeploymentDomains,
	})

	return page, err
}

// GetCustomDomain reads one custom domain.
func (c *Client) GetCustomDomain(ctx context.Context, domainID string) (*CustomDomain, error) {
	domain, _, err := do[CustomDomain](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "custom-domains", domainID},
		op:     routeCustomDomain,
	})

	return domain, err
}

// CreateCustomDomain binds a hostname to a deployment.
func (c *Client) CreateCustomDomain(
	ctx context.Context, deploymentID, hostname, method string,
) (*CustomDomain, error) {
	domain, _, err := do[CustomDomain](ctx, c, request{
		method: http.MethodPost,
		path:   []string{"v1", "deployments", deploymentID, "custom-domains"},
		body:   createCustomDomainInput{Hostname: hostname, VerificationMethod: method},
		op:     routeDeploymentDomains,
	})

	return domain, err
}

// VerifyCustomDomain asks for a new check of a domain's records. The check runs
// after the answer.
func (c *Client) VerifyCustomDomain(ctx context.Context, domainID string) (*CustomDomain, error) {
	domain, _, err := do[CustomDomain](ctx, c, request{
		method: http.MethodPost,
		path:   []string{"v1", "custom-domains", domainID + ":verify"},
		op:     routeCustomDomainVerify,
	})

	return domain, err
}

// DeleteCustomDomain takes a hostname off its deployment for good.
func (c *Client) DeleteCustomDomain(ctx context.Context, domainID, reason string) (*CustomDomain, error) {
	domain, _, err := do[CustomDomain](ctx, c, request{
		method: http.MethodPost,
		path:   []string{"v1", "custom-domains", domainID + ":retire"},
		body:   deploymentActionInput{Reason: reason},
		op:     routeCustomDomainRetire,
	})

	return domain, err
}
