package auth

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/auth"
	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/config"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/testutil/authtest"
)

func TestReportAuthStatusJSONShape(t *testing.T) {
	t.Setenv("MUSHER_API_URL", "https://api.example.com")

	out, stdout, _ := clitest.Writer(false, false)
	out.JSON = true

	orgs := []client.Organization{
		{ID: "o1", Name: "Acme", Handle: "acme"},
		{ID: "o2", Name: "Beta"},
	}

	if err := kit.Answer(out, newAuthStatus(config.Load(), auth.SourceKeyring, orgs, ""), renderAuthStatus); err != nil {
		t.Fatalf("answer() error = %v", err)
	}

	var got authStatusResult
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatalf("decode JSON %q: %v", stdout.String(), err)
	}

	if !got.Authenticated {
		t.Error("expected authenticated=true")
	}

	if got.Source != string(auth.SourceKeyring) {
		t.Errorf("source = %q, want %q", got.Source, auth.SourceKeyring)
	}

	if got.APIURL != "https://api.example.com" {
		t.Errorf("apiUrl = %q, want %q", got.APIURL, "https://api.example.com")
	}

	if got.Profile != config.DefaultProfile {
		t.Errorf("profile = %q, want %q", got.Profile, config.DefaultProfile)
	}

	if len(got.Organizations) != 2 {
		t.Fatalf("len(organizations) = %d, want 2", len(got.Organizations))
	}

	if got.Organizations[0].ID != "o1" || got.Organizations[0].Handle != "acme" {
		t.Errorf("organizations[0] = %+v, want {o1 Acme acme}", got.Organizations[0])
	}

	if got.Organization == nil || got.Organization.ID != "o1" {
		t.Errorf("organization = %+v, want the first organization", got.Organization)
	}

	if got.Warning != "" {
		t.Errorf("warning = %q, want empty", got.Warning)
	}
}

// TestReportAuthStatusJSONDropsRetiredFields guards the shape change: the
// publisher-identity fields must not reappear in the payload.
func TestReportAuthStatusJSONDropsRetiredFields(t *testing.T) {
	out, stdout, _ := clitest.Writer(false, false)
	out.JSON = true

	if err := kit.Answer(out, newAuthStatus(config.Load(), auth.SourceEnv, nil, ""), renderAuthStatus); err != nil {
		t.Fatalf("answer() error = %v", err)
	}

	var raw map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &raw); err != nil {
		t.Fatalf("decode JSON %q: %v", stdout.String(), err)
	}

	for _, retired := range []string{"credentialName", "user", "namespaces"} {
		if _, present := raw[retired]; present {
			t.Errorf("retired field %q is still emitted", retired)
		}
	}

	if _, present := raw["organizations"]; !present {
		t.Error("missing organizations field")
	}
}

func TestReportAuthStatusJSONWarning(t *testing.T) {
	out, stdout, _ := clitest.Writer(false, false)
	out.JSON = true

	const warning = "The credential lacks the 'organizations:read' permission"

	if err := kit.Answer(out, newAuthStatus(config.Load(), auth.SourceEnv, nil, warning), renderAuthStatus); err != nil {
		t.Fatalf("answer() error = %v", err)
	}

	var got authStatusResult
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatalf("decode JSON %q: %v", stdout.String(), err)
	}

	if got.Warning != warning {
		t.Errorf("warning = %q, want %q", got.Warning, warning)
	}

	if got.Organization != nil {
		t.Errorf("organization = %+v, want nil", got.Organization)
	}

	if len(got.Organizations) != 0 {
		t.Errorf("len(organizations) = %d, want 0", len(got.Organizations))
	}
}

func TestReportAuthStatusTextListsOrganizations(t *testing.T) {
	out, stdout, _ := clitest.Writer(false, false)

	orgs := []client.Organization{
		{ID: "o1", Name: "Acme", Handle: "acme"},
		{ID: "o2", Name: "Beta"},
	}

	if err := kit.Answer(out, newAuthStatus(config.Load(), auth.SourceKeyring, orgs, ""), renderAuthStatus); err != nil {
		t.Fatalf("answer() error = %v", err)
	}

	got := stdout.String()

	for _, want := range []string{"Acme (acme)", "Beta"} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q, got %q", want, got)
		}
	}
}

func TestSignInStateSaysWhetherTheNextCommandWorks(t *testing.T) {
	t.Setenv("MUSHER_HOME", t.TempDir())
	t.Setenv("MUSHER_API_KEY", "")

	if state := signInStateOf(config.Load(), false); state.SignedIn || state.Stored || state.Profile != config.DefaultProfile {
		t.Errorf("state = %+v, want signed out", state)
	}

	t.Setenv("MUSHER_API_KEY", "key")

	if state := signInStateOf(config.Load(), false); !state.SignedIn || state.Stored {
		t.Errorf("state = %+v, want signed in by the variable", state)
	}
}

// TestStatusSaysWhichCredentialWasRefused: the API's refusal reads "invalid or
// expired credential", which used to be blamed on this machine's clock.
func TestStatusSaysWhichCredentialWasRefused(t *testing.T) {
	fake := authtest.NewAgentPlatform(t)
	fake.Statuses[authtest.OrganizationsPath] = http.StatusUnauthorized

	t.Setenv("MUSHER_API_KEY", wellFormedKey)

	_, _, err := run(t, fake, "auth", "status")

	clitest.WantCLIError(t, err, clierrors.ExitAuth, "The API key was refused", "Settings > MCP and API keys")

	refused := credentialRefused(config.Load(), auth.SourceSession, client.ErrUnauthenticated)

	clitest.WantCLIError(t, refused, clierrors.ExitAuth, "Your sign-in was refused", "musher auth login")
}

// TestLoginWarnsAboutAKeyInTheShellsHistory: the flag keeps working, and says
// what it left behind only when it held the key itself.
func TestLoginWarnsAboutAKeyInTheShellsHistory(t *testing.T) {
	const warning = "in your shell's history"

	fake := authtest.NewAgentPlatform(t)

	_, stderr, err := run(t, fake, "auth", "login", "--api-key", wellFormedKey, "--no-verify")
	if err != nil {
		t.Fatalf("login: %v", err)
	}

	if !strings.Contains(stderr, warning) {
		t.Errorf("stderr = %q, want it to say the key is %s", stderr, warning)
	}

	t.Setenv("MUSHER_API_KEY", wellFormedKey)

	_, stderr, err = run(t, fake, "auth", "login", "--no-verify")
	if err != nil {
		t.Fatalf("login with the variable: %v", err)
	}

	if strings.Contains(stderr, warning) {
		t.Errorf("stderr = %q, want no word of the history for a key from the variable", stderr)
	}
}
