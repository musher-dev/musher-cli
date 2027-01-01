package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/auth"
	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/config"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/session"
)

func newAuthStatusCmd(factory kit.Factory) *cobra.Command {
	return kit.NewGetCmd(factory, &kit.GetSpec[*authStatusResult]{
		Use:   "status",
		Short: "Show current authentication status",
		Long: `Display the authenticated identity and credential source.

Validates the stored credentials against the API and shows the
organization the credential is bound to. For an agent that signed in as
itself, it also shows its name, who approved it and its role.`,
		Example: `  musher auth status`,
		Operations: []string{
			"list_organizations", "list_organization_agents", "list_organization_members", "get_organization_role",
		},
		// It signs in itself, to say which credential it used.
		Local: true,
		Fetch: readAuthStatus,
		Text:  renderAuthStatus,
	})
}

type authStatusResult struct {
	Authenticated bool               `json:"authenticated"`
	Source        string             `json:"source"`
	APIURL        string             `json:"apiUrl"`
	Profile       string             `json:"profile"`
	Organizations []authStatusOrg    `json:"organizations"`
	Organization  *authStatusOrg     `json:"organization,omitempty"`
	Session       *authStatusSession `json:"session,omitempty"`
	Agent         *authStatusAgent   `json:"agent,omitempty"`
	Warning       string             `json:"warning,omitempty"`
}

// authStatusSession describes the stored session backing a "session" source.
type authStatusSession struct {
	ID        string `json:"id,omitempty"`
	Expired   bool   `json:"expired"`
	Renewable bool   `json:"renewable"`
	ExpiresAt string `json:"expiresAt,omitempty"`
}

type authStatusOrg struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Handle string `json:"handle,omitempty"`
}

// storedSessionStatus describes the session behind a "session" credential, or
// nil when the command is authenticating with an API key.
func storedSessionStatus(cfg *config.Config, source auth.CredentialSource) *authStatusSession {
	if source != auth.SourceSession {
		return nil
	}

	stored, ok := auth.GetSession(cfg.APIURL(), cfg.ActiveProfileName())
	if !ok {
		return nil
	}

	status := &authStatusSession{
		ID:        stored.SessionID,
		Expired:   stored.Expired(time.Now()),
		Renewable: stored.Renewable(),
	}

	if !stored.ExpiresAt.IsZero() {
		status.ExpiresAt = stored.ExpiresAt.UTC().Format(time.RFC3339)
	}

	return status
}

// describeSession renders the session line for human-readable output.
func describeSession(status *authStatusSession) string {
	state := "active"
	if status.Expired {
		state = "expired"
	}

	// Its token's own expiry, minutes away, would only alarm.
	if status.Renewable {
		return state + ", renews automatically"
	}

	if status.ExpiresAt != "" {
		return state + ", expires " + status.ExpiresAt
	}

	return state
}

// credentialRefused says which credential the API refused, and what replaces it.
// Signing in does not help while a key is set, because the key is used first.
func credentialRefused(source auth.CredentialSource, cause error) error {
	if !errors.Is(cause, client.ErrUnauthenticated) {
		return clierrors.CredentialsInvalid(cause)
	}

	message := "The API key was refused"
	hint := "It may have expired or been revoked. " +
		"Create a new one in the console (https://console.musher.dev) under Settings > MCP and API keys"

	if source == auth.SourceSession {
		message = "Your sign-in was refused"
		hint = "Run 'musher auth login' to sign in again"
	}

	return clierrors.Wrap(clierrors.ExitAuth, message, cause).WithHint(hint).WithErrorCode("ERR-AUTH-001")
}

func readAuthStatus(ctx context.Context, c *kit.Call) (*authStatusResult, error) {
	source, api, err := session.NewAPIClientFromContext(ctx)
	if err != nil {
		return nil, err
	}

	cfg := config.FromContext(ctx)

	spin := c.Out.Spinner("Checking credentials")
	spin.Start()

	orgs, err := api.ListOrganizations(ctx)
	if err != nil {
		// Forbidden means the credential is genuinely valid but lacks
		// organizations:read. Reporting that as invalid would be wrong.
		if errors.Is(err, client.ErrForbidden) {
			spin.StopWithWarning("Authenticated, but cannot read organizations")

			return newAuthStatus(cfg, source, nil,
				"The credential lacks the 'organizations:read' permission"), nil
		}

		spin.StopWithFailure("Authentication failed")

		return nil, credentialRefused(source, err)
	}

	result := newAuthStatus(cfg, source, orgs, "")

	// Only a person's own session sees more than one organization, or none.
	if len(orgs) == 1 {
		agent, agentErr := readActingAgent(ctx, api, source, orgs[0].ID)
		result.Agent = agent

		switch {
		case errors.Is(agentErr, client.ErrForbidden) && source != auth.SourceSession:
			c.Out.Debug("the key cannot read agents: %v", agentErr)
		case agentErr != nil:
			result.Warning = "Could not check whether this credential acts as an agent: " + agentErr.Error()
		}
	}

	spin.StopWithSuccess(fmt.Sprintf("Authenticated (via %s)", source))

	return result, nil
}

func newAuthStatus(
	cfg *config.Config,
	source auth.CredentialSource,
	orgs []client.Organization,
	warning string,
) *authStatusResult {
	result := &authStatusResult{
		Authenticated: true,
		Source:        string(source),
		APIURL:        cfg.APIURL(),
		Profile:       cfg.ActiveProfileName(),
		Organizations: make([]authStatusOrg, 0, len(orgs)),
		Session:       storedSessionStatus(cfg, source),
		Warning:       warning,
	}

	for _, org := range orgs {
		result.Organizations = append(result.Organizations, authStatusOrg{
			ID:     org.ID,
			Name:   org.Name,
			Handle: org.Handle,
		})
	}

	if len(result.Organizations) > 0 {
		result.Organization = &result.Organizations[0]
	}

	return result
}

func renderAuthStatus(out *output.Writer, result *authStatusResult) {
	out.Muted("API:     %s", result.APIURL)
	out.Muted("Profile: %s", result.Profile)
	out.Muted("Source:  %s", result.Source)

	if result.Session != nil {
		out.Muted("Session: %s", describeSession(result.Session))
	}

	if result.Warning != "" {
		out.Warning("%s", result.Warning)
	}

	if result.Warning != "" && result.Organization == nil {
		out.Muted("Set the organization explicitly with --org or MUSHER_ORG.")

		return
	}

	if len(result.Organizations) == 0 {
		out.Muted("No organizations are visible to this credential")

		return
	}

	if agent := result.Agent; agent != nil {
		out.Println()
		out.Print("Acts as:\n  %s (%s)\n", agent.Name, agent.Title)

		if agent.ApprovedBy != nil {
			out.Print("  Approved by: %s\n", agent.ApprovedBy)
		}

		if agent.Role != nil {
			out.Print("  Role:        %s\n", agent.Role)
		}
	}

	out.Println()
	out.Print("Organizations:\n")

	for _, org := range result.Organizations {
		if org.Handle != "" {
			out.Print("  %s (%s)\n", org.Name, org.Handle)
		} else {
			out.Print("  %s\n", org.Name)
		}
	}
}
