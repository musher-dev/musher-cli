package configure

import (
	"context"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/platform"
	"github.com/musher-dev/musher-cli/internal/wording"
)

// What --allow and --preview take.
const (
	allowManagers = "managers"
	allowMembers  = "members"
	previewOn     = "on"
	previewOff    = "off"
)

// findsEndpoint are the operations that finding an endpoint calls.
var findsEndpoint = kit.Also(kit.FindsDeployment, "list_deployment_endpoints", "get_endpoint")

// NewEndpoint makes `musher endpoint`.
func NewEndpoint(factory kit.Factory) *cobra.Command {
	return kit.NewNounCmd("endpoint", "See an app's addresses and who may open them",
		`List, get and update endpoints.

An endpoint is an address of a part of your app: a public URL, or one that only
the app's other parts reach. The app's components make them, so there is nothing
to create or delete here.`,
		newEndpointListCmd(factory), newEndpointGetCmd(factory), newEndpointUpdateCmd(factory))
}

func newEndpointListCmd(factory kit.Factory) *cobra.Command {
	return kit.NewListCmd(factory, &kit.ListSpec[*platform.EndpointInfo]{
		Use:          "list",
		Short:        "List a deployment's endpoints",
		Example:      `  musher endpoint list --deployment api`,
		Operations:   kit.Also(kit.FindsDeployment, "list_deployment_endpoints"),
		OfDeployment: true,
		OnDeployment: true,
		Whole:        true,
		Things:       "endpoints",
		Empty:        "This deployment has no endpoints.",
		Columns: []kit.Column[*platform.EndpointInfo]{
			{Title: "NAME", Value: func(e **platform.EndpointInfo) string { return (*e).Name }},
			{Title: "ADDRESS", Value: func(e **platform.EndpointInfo) string { return addressOf(*e) }},
			{Title: "PROTOCOL", Value: func(e **platform.EndpointInfo) string { return (*e).Protocol }},
			{Title: "WHO MAY OPEN IT", Value: func(e **platform.EndpointInfo) string { return viewersOf((*e).Access) }},
			{Title: "SERVING", Value: func(e **platform.EndpointInfo) string { return (*e).ServingStatus }},
		},
		Fetch: func(ctx context.Context, c *kit.Call, _ platform.PageInput) (*client.Page[*platform.EndpointInfo], error) {
			return c.ListEndpoints(ctx, c.Target)
		},
	})
}

func addressOf(endpoint *platform.EndpointInfo) string {
	if endpoint.URL != "" {
		return endpoint.URL
	}

	return endpoint.PrivateAddress
}

// viewersOf says who may open an endpoint.
func viewersOf(access *client.EndpointAccess) string {
	switch {
	case access == nil:
		return "only the app"
	case access.Mode != client.AccessRestricted:
		return "everybody"
	case access.AllowedViewers == client.ViewersMembers:
		return "members who sign in"
	default:
		return "its managers, who sign in"
	}
}

func newEndpointGetCmd(factory kit.Factory) *cobra.Command {
	return kit.NewGetCmd(factory, &kit.GetSpec[*platform.EndpointInfo]{
		Use:   "get <endpoint>",
		Short: "Get an endpoint and whether it answers",
		Long: `Get an endpoint of a deployment, named by its part of the app, its own name, both, or
its URL. With an ID, no deployment is needed.`,
		Example: `  musher endpoint get web --deployment api
  musher endpoint get web/http --deployment api --json | jq -r .url`,
		Operations:   findsEndpoint,
		OfDeployment: true,
		OnDeployment: true,
		ByID:         true,
		Fetch: func(ctx context.Context, c *kit.Call) (*platform.EndpointInfo, error) {
			return c.GetEndpoint(ctx, c.Target, c.Name)
		},
		Text: func(out *output.Writer, endpoint *platform.EndpointInfo) {
			serving := endpoint.ServingStatus
			if endpoint.ServingMessage != "" {
				serving += ": " + wording.FirstLine(endpoint.ServingMessage)
			}

			kit.WriteFields(out, [][2]string{
				{"Name", endpoint.Name},
				{"ID", endpoint.ID},
				{"URL", endpoint.URL},
				{"Private address", endpoint.PrivateAddress},
				{"Protocol", endpoint.Protocol},
				{"Who may open it", viewersOf(endpoint.Access)},
				{"State", endpoint.State},
				{"Serving", serving},
			})
		},
	})
}

func newEndpointUpdateCmd(factory kit.Factory) *cobra.Command {
	allow, preview := "", ""

	return kit.NewActionCmd(factory, &kit.ActionSpec[*platform.EndpointInfo]{
		Use:   "update <endpoint>",
		Short: "Change who may open an endpoint, or its preview",
		Long: `Change one of two things about an endpoint, at once and without a restart.

--allow says who may open one that asks for a sign-in: managers are the members who
may change the deployment, and members are all who may see it. The app can give
anybody it lets in full control of it, so mind who that is.

--preview off deletes the picture Musher took of the page and takes no more, and
--preview on allows them again.`,
		Example: `  musher endpoint update web --deployment n8n --allow members
  musher endpoint update web --deployment n8n --preview off`,
		Operations:   kit.Also(findsEndpoint, "set_endpoint_access_policy", "set_endpoint_preview_capture"),
		OfDeployment: true,
		OnDeployment: true,
		ByID:         true,
		Flags: func(set *pflag.FlagSet) {
			set.StringVar(&allow, "allow", "", "Who may open it after signing in: managers or members")
			set.StringVar(&preview, "preview", "", "Whether Musher may take pictures of its page: on or off")
		},
		Check: func() error {
			allow, preview = strings.ToLower(allow), strings.ToLower(preview)

			switch {
			case allow == "" && preview == "":
				return clierrors.UsageFailure("Nothing to change", "Give --allow or --preview")
			case allow != "" && preview != "":
				return clierrors.UsageFailure("--allow and --preview cannot change in one command", "Run 'musher endpoint update' once for each")
			case allow != "" && allow != allowManagers && allow != allowMembers:
				return clierrors.UsageFailure("--allow does not take "+allow, "Use managers or members")
			case preview != "" && preview != previewOn && preview != previewOff:
				return clierrors.UsageFailure("--preview does not take "+preview, "Use on or off")
			default:
				return nil
			}
		},
		Run: func(ctx context.Context, c *kit.Call) (*platform.EndpointInfo, error) {
			endpoint, err := c.GetEndpoint(ctx, c.Target, c.Name)
			if err != nil {
				return nil, err //nolint:wrapcheck // the use case says what failed
			}

			if preview != "" {
				return c.SetEndpointPreview(ctx, endpoint, preview == previewOn)
			}

			viewers := client.ViewersManagers
			if allow == allowMembers {
				viewers = client.ViewersMembers
			}

			return c.SetEndpointViewers(ctx, endpoint, viewers)
		},
		Text: renderEndpointChange,
	})
}

func renderEndpointChange(out *output.Writer, endpoint *platform.EndpointInfo) {
	switch preview := endpoint.Preview; {
	case preview == nil:
		out.Success("%s can now be opened by %s", endpoint.Name, viewersOf(endpoint.Access))
	case !preview.IsCaptureEnabled:
		out.Success("Musher takes no more pictures of %s, and deleted the last one", endpoint.Name)
	default:
		out.Success("Musher may take pictures of %s", endpoint.Name)

		if reason := previewReasons[preview.StatusReason]; reason != "" {
			out.Info("It takes none now: %s", reason)
		}
	}
}

// previewReasons say why there is no picture of an endpoint's page.
var previewReasons = map[string]string{
	"EndpointPrivate":     "the endpoint is private",
	"SignInRequired":      "the endpoint asks for a sign-in",
	"UnsupportedProtocol": "the endpoint is not a web page",
	"NotServing":          "the endpoint does not answer yet",
}
