package main

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/spf13/pflag"

	"github.com/musher-dev/musher-cli/internal/auth"
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/env"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/oauth"
	"github.com/musher-dev/musher-cli/internal/platform"
)

const (
	flagAgent     = "agent"
	flagTitle     = "title"
	flagNoBrowser = "no-browser"

	usageNoBrowser = "Print the sign-in link instead of opening a browser"

	// The platform's own limits. It ignores a name or title that breaks its rule,
	// and would then ask for something else without a word.
	agentNameLimit  = 64
	agentTitleLimit = 120

	// ownClientName is what the platform calls this program.
	ownClientName = "Musher CLI"
)

// agentAsked reads who `auth login` signs in: the agent that --agent names, or nil
// for a person. A flag that is given but empty is refused, since an unset variable
// in a script must not sign the agent in as a person.
func agentAsked(flags *pflag.FlagSet, name, title string) (*oauth.Agent, error) {
	if !flags.Changed(flagAgent) {
		if flags.Changed(flagTitle) {
			return nil, usageFailure("--title needs --agent", "Give the agent's name with --agent")
		}

		return nil, nil //nolint:nilnil // a person signs in
	}

	if env.Get(env.APIKey) != "" {
		return nil, usageFailure("--agent cannot be used while MUSHER_API_KEY is set",
			"Commands would use that key instead of the agent's sign-in. Unset it and try again")
	}

	asked := &oauth.Agent{Name: strings.TrimSpace(name), Title: strings.TrimSpace(title)}

	if !isOneLine(asked.Name, agentNameLimit) {
		return nil, notOneLine(flagAgent, agentNameLimit)
	}

	if flags.Changed(flagTitle) && !isOneLine(asked.Title, agentTitleLimit) {
		return nil, notOneLine(flagTitle, agentTitleLimit)
	}

	return asked, nil
}

func notOneLine(flag string, limit int) error {
	return usageFailure(fmt.Sprintf("--%s must be one line of 1 to %d characters", flag, limit),
		"Leave out line breaks and invisible characters")
}

// isOneLine is the platform's rule for a name that is shown to people.
func isOneLine(text string, limit int) bool {
	invisible := func(char rune) bool { return unicode.In(char, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp) }

	return text != "" && utf8.ValidString(text) && utf8.RuneCountInString(text) <= limit &&
		!strings.ContainsFunc(text, invisible)
}

// confirmAgent answers the agent that a new sign-in acts as. The person who
// approved it could choose to have it act as them, and that is an error here: the
// agent would go on under their name.
func confirmAgent(ctx context.Context, api *client.Client, asked *oauth.Agent) (*client.Agent, error) {
	const unchecked = "Could not check that the sign-in acts as the agent, so it was not kept"

	acting, err := actingAgent(ctx, api, unchecked)
	if err != nil {
		return nil, err
	}

	if acting == nil {
		return nil, &clierrors.CLIError{
			Message: fmt.Sprintf("The sign-in was approved to act as a person, not as the agent %s, so it was not kept", asked.Name),
			Hint: "Run the same command again, and choose on the approval page that the agent acts as itself. " +
				"To sign in as a person, run 'musher auth login' without --agent",
			Code:      clierrors.ExitAuth,
			ErrorCode: "ERR-AUTH-007",
		}
	}

	return acting, nil
}

// actingAgent is the agent a credential of one organization acts as, or nil when it
// acts as a person. unchecked says what it means that this cannot be read.
func actingAgent(ctx context.Context, api *client.Client, unchecked string) (*client.Agent, error) {
	organizations, err := api.ListOrganizations(ctx)
	if err != nil {
		return nil, platform.Failure(unchecked, err) //nolint:wrapcheck // it is what the person reads
	}

	if len(organizations) == 0 {
		return nil, clierrors.New(clierrors.ExitPermission, unchecked).
			WithHint("The sign-in can see no organization. Sign in again, and choose one on the approval page")
	}

	acting, err := callerAgent(ctx, api, organizations[0].ID)
	if err != nil {
		failure := platform.Failure(unchecked, err)
		if exitsWith(failure, clierrors.ExitNotFound) {
			// The platform hides its agents from an organization that may not have any.
			return nil, &clierrors.CLIError{
				Message: "Agents are not turned on for the organization " + printable(organizations[0].Name) + ". " + unchecked,
				Hint:    "Sign in again and choose another organization on the approval page, or ask Musher to turn agents on for this one",
				Cause:   err,
				Code:    clierrors.ExitNotFound,
			}
		}

		return nil, failure //nolint:wrapcheck // it is what the person reads
	}

	return acting, nil
}

func exitsWith(err error, code int) bool {
	var cliErr *clierrors.CLIError

	return clierrors.As(err, &cliErr) && cliErr.Code == code
}

// callerAgent finds the agent this credential acts as, or nil when it acts as a
// person.
func callerAgent(ctx context.Context, api *client.Client, organizationID string) (*client.Agent, error) {
	fetch := func(ctx context.Context, limit int, cursor string) (*client.Page[client.Agent], error) {
		return api.ListAgents(ctx, organizationID, limit, cursor)
	}

	for page, err := range client.Pages(ctx, 0, "", fetch) {
		if err != nil {
			return nil, err
		}

		for i := range page.Data {
			if page.Data[i].IsCaller {
				return &page.Data[i], nil
			}
		}
	}

	return nil, nil //nolint:nilnil // a person is no agent
}

// authStatusAgent is the agent a credential acts as.
type authStatusAgent struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Title string `json:"title"`
	// ApprovedBy and Role are those of the sign-in in use. They are left out when
	// the agent has several and they differ, since the platform does not say which
	// one this is.
	ApprovedBy *authStatusNamed `json:"approvedBy,omitempty"`
	Role       *authStatusNamed `json:"role,omitempty"`
}

// authStatusNamed is something with an ID, and its name when it can be read.
type authStatusNamed struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
}

func (n *authStatusNamed) String() string {
	if n.Name != "" {
		return n.Name
	}

	return n.ID + " (this sign-in cannot read the name)"
}

// readActingAgent says which agent the credential acts as, and who let it in. It
// answers nil for a person, and for an API without agents.
func readActingAgent(
	ctx context.Context, api *client.Client, source auth.CredentialSource, organizationID string,
) (*authStatusAgent, error) {
	acting, err := callerAgent(ctx, api, organizationID)
	if platform.IsNotFound(err) || (err == nil && acting == nil) {
		return nil, nil //nolint:nilnil // no agent
	}

	if err != nil {
		return nil, err
	}

	status := &authStatusAgent{ID: acting.ID, Name: acting.DisplayName, Title: acting.Title}

	// Nobody approved a key: the agent's sign-ins say nothing about it.
	if source != auth.SourceSession {
		return status, nil
	}

	approver, role := approvalOf(acting.Connections)

	if approver != "" {
		status.ApprovedBy = &authStatusNamed{ID: approver, Name: memberName(ctx, api, organizationID, approver)}
	}

	if role != "" {
		status.Role = &authStatusNamed{ID: role, Name: roleName(ctx, api, organizationID, role)}
	}

	return status, nil
}

// approvalOf is who approved this program's sign-in of an agent, and under which
// role. Each is blank when more than one sign-in could be this one and they differ.
func approvalOf(connections []client.AgentConnection) (approver, role string) {
	first := true

	for i := range connections {
		connection := &connections[i]
		if !connection.IsConnected || connection.ClientName != ownClientName {
			continue
		}

		if first {
			approver, role, first = connection.ApprovedByUserID, connection.RoleID, false

			continue
		}

		if connection.ApprovedByUserID != approver {
			approver = ""
		}

		if connection.RoleID != role {
			role = ""
		}
	}

	return approver, role
}

// memberName is what to call a member, or "" when that cannot be read.
func memberName(ctx context.Context, api *client.Client, organizationID, userID string) string {
	fetch := func(ctx context.Context, limit int, cursor string) (*client.Page[client.Member], error) {
		return api.ListMembers(ctx, organizationID, limit, cursor)
	}

	for page, err := range client.Pages(ctx, 0, "", fetch) {
		if err != nil {
			slog.Debug("could not read who approved the sign-in", "component", "auth", "error", err.Error())

			return ""
		}

		for i := range page.Data {
			if member := &page.Data[i]; member.UserID == userID {
				if member.DisplayName != "" {
					return member.DisplayName
				}

				return member.Email
			}
		}
	}

	return ""
}

// roleName is a role's name, or "" when it cannot be read.
func roleName(ctx context.Context, api *client.Client, organizationID, roleID string) string {
	role, err := api.GetRole(ctx, organizationID, roleID)
	if err != nil {
		slog.Debug("could not read the role of the sign-in", "component", "auth", "error", err.Error())

		return ""
	}

	return role.Name
}
