package auth

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/spf13/pflag"

	"github.com/musher-dev/musher-cli/internal/auth"
	"github.com/musher-dev/musher-cli/internal/cli/signin"
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/env"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/oauth"
	"github.com/musher-dev/musher-cli/internal/platform"
)

// The flags that name the agent to sign in.
const (
	flagAgent = "agent"
	flagTitle = "title"
)

// ownClientName is what the platform calls this program.
const ownClientName = "Musher CLI"

// agentAsked reads who `auth login` signs in: the agent that --agent names, or nil
// for a person. A flag that is given but empty is refused, since an unset variable
// in a script must not sign the agent in as a person.
func agentAsked(flags *pflag.FlagSet, name, title string) (*oauth.Agent, error) {
	if !flags.Changed(flagAgent) {
		if flags.Changed(flagTitle) {
			return nil, clierrors.UsageFailure("--title needs --agent", "Give the agent's name with --agent")
		}

		return nil, nil //nolint:nilnil // a person signs in
	}

	if env.Get(env.APIKey) != "" {
		return nil, clierrors.UsageFailure("--agent cannot be used while MUSHER_API_KEY is set",
			"Commands would use that key instead of the agent's sign-in. Unset it and try again")
	}

	asked := &oauth.Agent{Name: strings.TrimSpace(name), Title: strings.TrimSpace(title)}

	if !signin.IsOneLine(asked.Name, signin.AgentNameLimit) {
		return nil, notOneLine(flagAgent, signin.AgentNameLimit)
	}

	if flags.Changed(flagTitle) && !signin.IsOneLine(asked.Title, signin.AgentTitleLimit) {
		return nil, notOneLine(flagTitle, signin.AgentTitleLimit)
	}

	return asked, nil
}

func notOneLine(flag string, limit int) error {
	return clierrors.UsageFailure(fmt.Sprintf("--%s must be one line of 1 to %d characters", flag, limit),
		"Leave out line breaks and invisible characters")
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
	acting, err := signin.CallerAgent(ctx, api, organizationID)
	if platform.IsNotFound(err) || (err == nil && acting == nil) {
		return nil, nil //nolint:nilnil // no agent
	}

	if err != nil {
		return nil, err //nolint:wrapcheck // it says what failed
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
