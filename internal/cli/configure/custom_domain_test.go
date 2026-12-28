package configure

import (
	"context"
	"slices"
	"testing"

	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// fakeDomains is the deployment api with one custom domain.
type fakeDomains struct {
	*clitest.Deployed
	clitest.Recorder

	// verification is where the domain stands, and checked where a check ends.
	verification, checked string
}

func someDomains() *fakeDomains {
	return &fakeDomains{Deployed: clitest.Running(), verification: client.DomainFailed, checked: client.DomainVerified}
}

func (f *fakeDomains) domain(hostname, organization string) *client.CustomDomain {
	return &client.CustomDomain{
		Metadata: client.CustomDomainMetadata{ID: clitest.ReplicaID, DeploymentID: clitest.DeploymentID, OrganizationID: organization},
		Spec:     client.CustomDomainSpec{Hostname: hostname, VerificationMethod: client.VerifyByTXT},
		Status: client.CustomDomainStatus{
			Status: "PENDING", VerificationStatus: f.verification,
			DNSRecords: []client.DNSRecord{{Type: "TXT", Name: "_musher." + hostname, Value: "token-1"}},
		},
	}
}

func (f *fakeDomains) ListCustomDomains(context.Context, string, int, string) (*client.Page[client.CustomDomain], error) {
	return &client.Page[client.CustomDomain]{Data: []client.CustomDomain{*f.domain("shop.example.com", "org-1")}}, nil
}

func (f *fakeDomains) GetCustomDomain(_ context.Context, id string) (*client.CustomDomain, error) {
	if id == clitest.DeploymentID {
		return f.domain("shop.example.com", "org-2"), nil
	}

	if slices.Contains(f.Recorded(), "verify") {
		f.verification = f.checked
	}

	return f.domain("shop.example.com", "org-1"), nil
}

func (f *fakeDomains) CreateCustomDomain(_ context.Context, id, hostname, method string) (*client.CustomDomain, error) {
	f.Record("%s create %s %s", id, hostname, method)

	return f.domain(hostname, "org-1"), f.Refuse
}

func (f *fakeDomains) VerifyCustomDomain(context.Context, string) (*client.CustomDomain, error) {
	f.verification = client.DomainPending

	f.Record("verify")

	return f.domain("shop.example.com", "org-1"), f.Refuse
}

func (f *fakeDomains) DeleteCustomDomain(_ context.Context, id, reason string) (*client.CustomDomain, error) {
	f.Record("delete %s %q", id, reason)

	return f.domain("shop.example.com", "org-1"), f.Refuse
}

func TestCustomDomainRead(t *testing.T) {
	clitest.InProject(t, "api")

	stdout, _, err := runAgainst(t, someDomains(), "custom-domain", "list")
	if err != nil {
		t.Fatal(err)
	}

	clitest.WantAll(t, stdout, "HOSTNAME", "shop.example.com  PENDING  FAILED")

	for _, name := range []string{"shop.example.com", clitest.ReplicaID} {
		stdout, _, err = runAgainst(t, someDomains(), "custom-domain", "get", name)
		if err != nil {
			t.Fatal(err)
		}

		clitest.WantAll(t, stdout, "Hostname:", "TXT   _musher.shop.example.com  token-1")
	}
}

func TestCustomDomainCreateGivesTheRecords(t *testing.T) {
	stdout, stderr, err := runAgainst(t, someDomains(), "custom-domain", "create", "new.example.com", "--deployment", "api")
	if err != nil {
		t.Fatal(err)
	}

	if want := "TYPE  NAME                     VALUE\nTXT   _musher.new.example.com  token-1\n"; stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}

	clitest.WantAll(t, stderr, "Added new.example.com to api", "musher custom-domain verify new.example.com --deployment api",
		"does not check or serve custom domains yet")
}

func TestCustomDomainChanges(t *testing.T) {
	clitest.WantChanges(t, runAgainst, someDomains, map[string]string{
		"custom-domain create Shop.Example.com. --deployment api":               clitest.DeploymentID + " create shop.example.com DNS_TXT",
		"custom-domain create a.example.com --deployment api --verify-by cname": clitest.DeploymentID + " create a.example.com DNS_CNAME",
		"custom-domain verify shop.example.com --deployment api --no-wait":      "verify",
		"custom-domain delete shop.example.com --deployment api --yes":          "delete " + clitest.ReplicaID + ` "Asked for with the musher CLI"`,
		"custom-domain delete " + clitest.ReplicaID + " --yes --reason Moved":   "delete " + clitest.ReplicaID + ` "Moved"`,
	})
}

func TestCustomDomainRefusals(t *testing.T) {
	clitest.InProject(t, "api")

	clitest.WantRefusals(t, runAgainst, someDomains, map[string]int{
		"custom-domain create https://a.example.com --deployment api":          clierrors.ExitUsage,
		"custom-domain create *.example.com --deployment api":                  clierrors.ExitUsage,
		"custom-domain create a.example.com --deployment api --verify-by http": clierrors.ExitUsage,
		"custom-domain verify a.example.com --deployment api --timeout 0s":     clierrors.ExitUsage,
		"custom-domain verify a.example.com --deployment api":                  clierrors.ExitNotFound,
		"custom-domain get " + clitest.DeploymentID:                            clierrors.ExitNotFound,
		"custom-domain delete shop.example.com --deployment api":               clierrors.ExitConfirmation,
		// --yes does not go with a deployment that only the project names.
		"custom-domain delete shop.example.com --yes": clierrors.ExitUsage,
	})
}

func TestCustomDomainVerify(t *testing.T) {
	args := []string{"custom-domain", "verify", "shop.example.com", "--deployment", "api", "--timeout", "10s"}

	_, stderr, err := runAgainst(t, someDomains(), args...)
	if err != nil {
		t.Fatal(err)
	}

	clitest.WantAll(t, stderr, "Checking the DNS records", "shop.example.com is verified")

	api := someDomains()
	api.checked = client.DomainFailed

	_, _, err = runAgainst(t, api, args...)
	failure := clitest.ExitError(t, err, clierrors.ExitGeneral)
	clitest.WantAll(t, failure.Message, "ended as FAILED", "does not say which records it found")

	if want := "Expected: TXT _musher.shop.example.com token-1"; !slices.Equal(failure.Details, []string{want}) {
		t.Errorf("details = %q, want %q", failure.Details, want)
	}

	api = someDomains()
	api.checked = client.DomainPending
	args[len(args)-1] = "10ms"

	_, _, err = runAgainst(t, api, args...)
	clitest.ExitError(t, err, clierrors.ExitTimeout)

	// What is verified already needs no check.
	api = someDomains()
	api.verification = client.DomainVerified

	if _, _, err = runAgainst(t, api, args...); err != nil || len(api.Recorded()) != 0 {
		t.Errorf("err = %v, sent = %q", err, api.Recorded())
	}
}
