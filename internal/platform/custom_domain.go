package platform

import (
	"context"
	"time"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// DomainsNotServedYet says what the platform does not do yet: it records a custom
// domain, and neither checks its records nor sends traffic for it. Take this out,
// and where it is said, once platform-api does (musher-dev/platform-api#632).
const DomainsNotServedYet = "Musher does not check or serve custom domains yet, so it stays pending. Leave live traffic where it is"

// CustomDomainAPI reads and changes the hostnames of a person's own that a
// deployment has.
type CustomDomainAPI interface {
	ListCustomDomains(ctx context.Context, deploymentID string, limit int, cursor string) (*client.Page[client.CustomDomain], error)
	GetCustomDomain(ctx context.Context, domainID string) (*client.CustomDomain, error)
	CreateCustomDomain(ctx context.Context, deploymentID, hostname, method string) (*client.CustomDomain, error)
	VerifyCustomDomain(ctx context.Context, domainID string) (*client.CustomDomain, error)
	DeleteCustomDomain(ctx context.Context, domainID, reason string) (*client.CustomDomain, error)
}

// DomainInfo is a custom domain of a deployment.
type DomainInfo struct {
	ID           string `json:"id"`
	Hostname     string `json:"hostname"`
	DeploymentID string `json:"deploymentId"`
	// Status is PENDING, ACTIVE, SUSPENDED or RETIRED, and Verification PENDING,
	// VERIFIED, FAILED or EXPIRED.
	Status       string `json:"status"`
	Verification string `json:"verification"`
	Method       string `json:"verificationMethod"`
	// Records are the DNS records that prove whose the domain is.
	Records       []client.DNSRecord `json:"dnsRecords"`
	LastCheckedAt time.Time          `json:"lastCheckedAt,omitzero"`
	VerifiedAt    time.Time          `json:"verifiedAt,omitzero"`
}

func domainInfo(domain *client.CustomDomain) *DomainInfo {
	info := &DomainInfo{
		ID: domain.Metadata.ID, Hostname: domain.Spec.Hostname, DeploymentID: domain.Metadata.DeploymentID,
		Status: domain.Status.Status, Verification: domain.Status.VerificationStatus, Method: domain.Spec.VerificationMethod,
		Records: domain.Status.DNSRecords, LastCheckedAt: domain.Status.LastCheckedAt.Time, VerifiedAt: domain.Status.VerifiedAt.Time,
	}

	if info.Records == nil {
		info.Records = []client.DNSRecord{}
	}

	return info
}

// ListCustomDomains lists the custom domains of a deployment. The platform has no
// list of all of the organization's.
func (s *Service) ListCustomDomains(
	ctx context.Context, target *DeploymentTarget, input PageInput,
) (*client.Page[*DomainInfo], error) {
	page, err := client.Collect(ctx, input.Limit, input.Cursor,
		func(ctx context.Context, limit int, cursor string) (*client.Page[client.CustomDomain], error) {
			return s.api.ListCustomDomains(ctx, target.ID(), limit, cursor)
		})
	if err != nil {
		return nil, Failure("Could not list the custom domains of "+target.Name(), err)
	}

	list := &client.Page[*DomainInfo]{Data: make([]*DomainInfo, 0, len(page.Data)), Meta: page.Meta}
	for index := range page.Data {
		list.Data = append(list.Data, domainInfo(&page.Data[index]))
	}

	return list, nil
}

// GetCustomDomain finds a custom domain of a deployment by its hostname, or any of
// the organization by its ID when target is nil.
func (s *Service) GetCustomDomain(ctx context.Context, target *DeploymentTarget, wanted string) (*DomainInfo, error) {
	kind := &resource[client.CustomDomain]{
		kind: "custom domain",
		in:   target,
		hint: "See a deployment's with 'musher custom-domain list --deployment <name>'",
		read: func(ctx context.Context, _, id string) (*client.CustomDomain, error) {
			return s.api.GetCustomDomain(ctx, id)
		},
		owner: func(item *client.CustomDomain) string { return item.Metadata.OrganizationID },
		describe: func(item *client.CustomDomain) named {
			return named{id: item.Metadata.ID, names: []string{item.Spec.Hostname}}
		},
	}

	if target != nil {
		kind.list = func(ctx context.Context, _, _ string) ([]client.CustomDomain, error) {
			return all(ctx, func(ctx context.Context, limit int, cursor string) (*client.Page[client.CustomDomain], error) {
				return s.api.ListCustomDomains(ctx, target.ID(), limit, cursor)
			})
		}
	}

	found, err := find(ctx, s, wanted, kind)
	if err != nil {
		return nil, err
	}

	return domainInfo(found), nil
}

// CreateCustomDomain binds a hostname to a deployment. method is
// client.VerifyByTXT or client.VerifyByCNAME.
func (s *Service) CreateCustomDomain(
	ctx context.Context, target *DeploymentTarget, hostname, method string,
) (*DomainInfo, error) {
	domain, err := s.api.CreateCustomDomain(ctx, target.ID(), hostname, method)
	if err != nil {
		return nil, Failure("Could not add "+hostname+" to "+target.Name(), err)
	}

	return domainInfo(domain), nil
}

// DomainEvents receives the progress of a check.
type DomainEvents interface {
	// Checking reports that the platform took the check, before the wait.
	Checking(domain *DomainInfo)
}

// VerifyCustomDomain asks for a new check of the DNS records of a domain, and waits
// for how it goes.
func (s *Service) VerifyCustomDomain(
	ctx context.Context, domain *DomainInfo, opts WaitOptions, events DomainEvents,
) (*DomainInfo, error) {
	if domain.Verification == client.DomainVerified {
		return domain, nil
	}

	checked, err := s.api.VerifyCustomDomain(ctx, domain.ID)
	if err != nil {
		return nil, Failure("Could not check "+domain.Hostname, err)
	}

	domain = domainInfo(checked)
	if opts.Detach {
		return domain, nil
	}

	events.Checking(domain)

	finished, err := poll(ctx, opts,
		func(now *DomainInfo) bool { return now.Verification != client.DomainPending },
		func(ctx context.Context) (*DomainInfo, error) {
			read, readErr := s.api.GetCustomDomain(ctx, domain.ID)
			if readErr != nil {
				return nil, Failure("Could not read how "+domain.Hostname+" does", readErr)
			}

			return domainInfo(read), nil
		})
	if err != nil {
		return nil, err
	}

	switch finished.Verification {
	case client.DomainVerified:
		return finished, nil
	case client.DomainPending:
		return nil, unproven(finished, "Timed out waiting for the check of "+domain.Hostname,
			"ERR-DOMAIN-TIMEOUT", clierrors.ExitTimeout, DomainsNotServedYet)
	default:
		return nil, unproven(finished, "The check of "+domain.Hostname+" ended as "+finished.Verification,
			"ERR-DOMAIN-"+finished.Verification, clierrors.ExitGeneral,
			"Compare what your DNS provider has with the records above. A new record can take an hour to be seen. Then verify again")
	}
}

// unproven is a check that did not end well. The platform says which records it
// expects, and not what it found.
func unproven(domain *DomainInfo, message, errorCode string, code int, hint string) error {
	failure := &clierrors.CLIError{
		Message: message + ". Musher does not say which records it found, only which it expects", Hint: hint, Code: code, ErrorCode: errorCode,
	}

	for _, record := range domain.Records {
		failure.Details = append(failure.Details, "Expected: "+record.Type+" "+record.Name+" "+record.Value)
	}

	return failure
}

// DeleteCustomDomain takes a hostname off its deployment for good.
func (s *Service) DeleteCustomDomain(ctx context.Context, domain *DomainInfo, reason string) (*DomainInfo, error) {
	deleted, err := s.api.DeleteCustomDomain(ctx, domain.ID, reasonOr(reason))
	if err != nil {
		return nil, Failure("Could not delete the custom domain "+domain.Hostname, err)
	}

	return domainInfo(deleted), nil
}
