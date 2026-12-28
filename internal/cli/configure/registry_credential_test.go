package configure

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// fakeRegistries is an organization with two registry credentials.
type fakeRegistries struct {
	clitest.Acme
	clitest.Recorder

	// probe is how signing in to a registry goes, and why it fails.
	probe, reason string
}

func someRegistries() *fakeRegistries { return &fakeRegistries{probe: client.RegistryVerified} }

func (f *fakeRegistries) credential(id, host, name string) client.RegistryCredential {
	return client.RegistryCredential{
		ID: id, OrganizationID: "org-1", RegistryHost: host, DisplayName: name, Username: "acme",
		VerificationStatus: f.probe, LastVerificationErrorCode: f.reason,
	}
}

func (f *fakeRegistries) ListRegistryCredentialsPage(
	context.Context, string, string, int, string,
) (*client.Page[client.RegistryCredential], error) {
	return &client.Page[client.RegistryCredential]{Data: []client.RegistryCredential{
		f.credential("rc-1", "ghcr.io", "GitHub"), f.credential("rc-2", "docker.io", "Hub"),
	}}, nil
}

func (f *fakeRegistries) GetRegistryCredential(_ context.Context, _, id string) (*client.RegistryCredential, error) {
	credential := f.credential(id, "quay.io", "Quay")

	return &credential, nil
}

func (f *fakeRegistries) CreateRegistryCredential(
	_ context.Context, _ string, input *client.CreateRegistryCredentialInput,
) (*client.RegistryCredential, error) {
	credential := f.credential("rc-9", input.RegistryHost, input.DisplayName)

	f.Record("create %+v", *input)

	return &credential, f.Refuse
}

func (f *fakeRegistries) UpdateRegistryCredential(
	_ context.Context, _, id string, input client.UpdateRegistryCredentialInput,
) (*client.RegistryCredential, error) {
	credential := f.credential(id, "ghcr.io", "GitHub")

	f.Record("update %s %+v", id, input)

	return &credential, f.Refuse
}

func (f *fakeRegistries) VerifyRegistryCredential(_ context.Context, _, id string) (*client.RegistryCredential, error) {
	credential := f.credential(id, "ghcr.io", "GitHub")

	f.Record("verify %s", id)

	return &credential, f.Refuse
}

func (f *fakeRegistries) DeleteRegistryCredential(_ context.Context, _, id string) error {
	f.Record("delete %s", id)

	return f.Refuse
}

func TestRegistryCredentialRead(t *testing.T) {
	stdout, _, err := runAgainst(t, someRegistries(), "registry-credential", "list")
	if err != nil {
		t.Fatal(err)
	}

	clitest.WantAll(t, stdout, "REGISTRY", "ghcr.io    GitHub  acme      VERIFIED")

	api := someRegistries()
	api.probe, api.reason = client.RegistryFailed, "unauthorized"

	stdout, _, err = runAgainst(t, api, "registry-credential", "get", "hub")
	if err != nil {
		t.Fatal(err)
	}

	clitest.WantAll(t, stdout, "docker.io", "Password:  (secret)", "refuses the username or password")

	stdout, _, err = runAgainst(t, api, "registry-credential", "get", clitest.ReplicaID, "--json")
	if err != nil {
		t.Fatal(err)
	}

	clitest.WantAll(t, stdout, `"registryHost":"quay.io"`, `"lastVerificationErrorCode":"unauthorized"`)
}

func passwordFile(t *testing.T, text string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}

	return path
}

func TestRegistryCredentialChanges(t *testing.T) {
	file := passwordFile(t, "t0ken\n")

	clitest.WantChanges(t, runAgainst, someRegistries, map[string]string{
		"registry-credential create quay.io --username acme --password-file " + file: "create {DisplayName:quay.io RegistryHost:quay.io Username:acme Secret:t0ken}",
		"registry-credential update ghcr.io --password-file " + file:                 "update rc-1 {DisplayName: Username: Secret:t0ken}",
		"registry-credential update GitHub --name Packages --username robot":         "update rc-1 {DisplayName:Packages Username:robot Secret:}",
		"registry-credential verify ghcr.io":                                         "verify rc-1",
		"registry-credential delete docker.io --yes":                                 "delete rc-2",
	})
}

func TestRegistryCredentialRefusals(t *testing.T) {
	clitest.WantRefusals(t, runAgainst, someRegistries, map[string]int{
		"registry-credential create ghcr.io":                                                          clierrors.ExitUsage,
		"registry-credential create ghcr.io --username acme":                                          clierrors.ExitUsage,
		"registry-credential create https://ghcr.io --username acme":                                  clierrors.ExitUsage,
		"registry-credential create ghcr.io --username acme --password-file " + passwordFile(t, "\n"): clierrors.ExitUsage,
		"registry-credential update ghcr.io":                                                          clierrors.ExitUsage,
		"registry-credential update ghcr.io --password":                                               clierrors.ExitUsage,
		"registry-credential update ghcr.io --password --password-file x":                             clierrors.ExitUsage,
		"registry-credential update quay.io --name x":                                                 clierrors.ExitNotFound,
		"registry-credential delete ghcr.io":                                                          clierrors.ExitConfirmation,
	})
}

func TestRegistryCredentialThatDoesNotWork(t *testing.T) {
	file := passwordFile(t, "t0ken")

	for reason, want := range map[string]string{
		"unauthorized":      "refuses the username or password",
		"forbidden":         "does not let it in",
		"timeout":           "could not reach",
		"upstream_5xx":      "problem of its own",
		"blocked_url":       "does not connect",
		"unsupported_auth":  "does not know",
		"auth_host_refused": "not its own",
		"":                  "does not say why",
	} {
		t.Run(reason, func(t *testing.T) {
			api := someRegistries()
			api.probe, api.reason = client.RegistryFailed, reason

			// It is stored, and the person learns that it does not work.
			_, stderr, err := runAgainst(t, api, "registry-credential", "create", "ghcr.io", "--username", "acme", "--password-file", file)
			if err != nil {
				t.Fatal(err)
			}

			clitest.WantAll(t, stderr, "Stored the credential", want)
			clitest.WantNone(t, stderr, "t0ken")

			_, _, err = runAgainst(t, api, "registry-credential", "verify", "ghcr.io")
			clitest.WantAll(t, clitest.ExitError(t, err, clierrors.ExitGeneral).Message, want)
		})
	}
}

func TestRegistryCredentialThatExists(t *testing.T) {
	api := someRegistries()
	api.Refuse = &client.HTTPStatusError{
		Operation: "test", Status: 409, Problem: &client.Problem{Type: "/errors/" + client.SlugResourceConflict},
	}

	_, _, err := runAgainst(t, api,
		"registry-credential", "create", "ghcr.io", "--username", "acme", "--password-file", passwordFile(t, "x"))
	clitest.WantAll(t, clitest.ExitError(t, err, clierrors.ExitConflict).Hint, "musher registry-credential update ghcr.io")
}
