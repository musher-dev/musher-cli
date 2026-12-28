package signin

import (
	"context"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/oauth"
	"github.com/musher-dev/musher-cli/internal/platform"
	"github.com/musher-dev/musher-cli/internal/wording"
)

// The flag that prints the sign-in link, wherever a command can open a browser.
const (
	FlagNoBrowser  = "no-browser"
	UsageNoBrowser = "Print the sign-in link instead of opening a browser"
)

// The platform's own limits, in Unicode code points, and the agent specification's. It
// ignores a name or title that breaks its rule, and would then ask for something else
// without a word.
const (
	AgentNameLimit  = 200
	AgentTitleLimit = 200
)

// IsOneLine is the platform's rule for a name that is shown to people.
func IsOneLine(text string, limit int) bool {
	invisible := func(char rune) bool { return unicode.In(char, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp) }

	return text != "" && utf8.ValidString(text) && utf8.RuneCountInString(text) <= limit &&
		!strings.ContainsFunc(text, invisible)
}

// confirmAgent answers the agent that a new sign-in acts as. The person who
// approved it could choose to have it act as them, and that is an error here: the
// agent would go on under their name.
func confirmAgent(ctx context.Context, api *client.Client, asked *oauth.Agent) (*client.Agent, error) {
	const unchecked = "Could not check that the sign-in acts as the agent, so it was not kept"

	acting, err := ActingAgent(ctx, api, unchecked)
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

// ActingAgent is the agent a credential of one organization acts as, or nil when it
// acts as a person. unchecked says what it means that this cannot be read.
func ActingAgent(ctx context.Context, api *client.Client, unchecked string) (*client.Agent, error) {
	organizations, err := api.ListOrganizations(ctx)
	if err != nil {
		return nil, platform.Failure(unchecked, err) //nolint:wrapcheck // it is what the person reads
	}

	if len(organizations) == 0 {
		return nil, clierrors.New(clierrors.ExitPermission, unchecked).
			WithHint("The sign-in can see no organization. Sign in again, and choose one on the approval page")
	}

	acting, err := CallerAgent(ctx, api, organizations[0].ID)
	if err != nil {
		failure := platform.Failure(unchecked, err)
		if clierrors.ExitsWith(failure, clierrors.ExitNotFound) {
			// The platform hides its agents from an organization that may not have any.
			return nil, &clierrors.CLIError{
				Message: "Agents are not turned on for the organization " + wording.Printable(organizations[0].Name) + ". " + unchecked,
				Hint:    "Sign in again and choose another organization on the approval page, or ask Musher to turn agents on for this one",
				Cause:   err,
				Code:    clierrors.ExitNotFound,
			}
		}

		return nil, failure //nolint:wrapcheck // it is what the person reads
	}

	return acting, nil
}

// CallerAgent finds the agent this credential acts as, or nil when it acts as a
// person.
func CallerAgent(ctx context.Context, api *client.Client, organizationID string) (*client.Agent, error) {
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
