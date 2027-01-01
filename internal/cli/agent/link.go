package agent

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/musher-dev/musher-cli/internal/auth"
	"github.com/musher-dev/musher-cli/internal/briefing"
	"github.com/musher-dev/musher-cli/internal/buildinfo"
	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/cli/meta"
	"github.com/musher-dev/musher-cli/internal/cli/signin"
	"github.com/musher-dev/musher-cli/internal/cli/source"
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/config"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/oauth"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/project"
	"github.com/musher-dev/musher-cli/internal/prompt"
	"github.com/musher-dev/musher-cli/internal/session"
	"github.com/musher-dev/musher-cli/internal/wording"
)

func newAgentLinkCmd(factory kit.Factory) *cobra.Command {
	var noBrowser bool

	flags := &reportFlags{}

	return meta.WithLifecycle(kit.NewRunCmd(factory, &kit.CommandSpec{
		Use:   "link [path]",
		Short: "Link the agent in this folder to Musher and report until stopped",
		Long: `Put the agent whose spec is in this folder under Agents in Musher, and keep it
there while it runs. Run it beside the agent. In order, it:

` + buildinfo.ByEdition(`  1. checks the agent's spec, .musher/agent.yaml, as 'musher validate' does. A path
     names another file, or a folder that holds one.`,
			`  1. checks the agent's spec, .musher/agent.yaml. A path names another file, or a
     folder that holds one.`) + `
     A spec in .musher needs a config.yaml beside it that states the same
     metadata.slug, or the command ends with 11;
  2. signs the agent in as itself, if this machine has no sign-in yet. A person in
     your organization approves it in the browser. In a container or over SSH the
     browser cannot come back to this machine: --no-browser prints a link whose page
     shows a code to paste here;
  3. sends the spec, if Musher does not have this text of it yet;
  4. reports how the agent is until stopped with Ctrl-C or SIGTERM, as 'musher
     agent report' does and with its exit codes.

What leaves this machine is the agent's name, title and slug, to ask for the approval,
the spec, and the reports. The spec is sent whole, byte for byte with its comments, so
keep secrets out of it. Musher keeps each text it was sent, and members of your
organization who may see its agents can read them. The file here stays the original,
and what Musher keeps changes nothing about the agent. Once a person moved the spec into
Musher, it keeps nothing of the file any more. The command says so and reports all the
same, and the spec in Musher can be downloaded from the agent's page. Where an
organization does not have this turned on, the spec stays here. When Musher does not
take the spec, the command says why and reports all the same.

The sign-in is always as the agent itself, so its work carries its own name. A spec whose
actsAs is SPONSOR asks for its sponsor's name instead. Where an organization has that
turned on, sending the spec raises a request, which the agent's sponsor or an admin
answers in Musher, and until one approves it nothing changes. An approval changes whose
name the work carries, never what the agent may do. It stands when the same sponsor signs
the agent in again, and ends when anyone else does.

With MUSHER_API_KEY set to the agent's own key, it uses that and opens no browser.
With the key of a person it sends nothing of the spec.
It never replaces the sign-in of a person or of another agent: set MUSHER_PROFILE
to keep this agent's sign-in apart.

Like the report, it starts, stops and changes nothing of the agent's.`,
		Example: `  musher agent link
  musher agent link agents/balto
  musher agent link --no-browser
  MUSHER_PROFILE=balto musher agent link
  musher agent link --once`,
		Operations: []string{"list_organizations", "list_organization_agents", "list_agent_spec_revisions", "send_agent_spec", "report_agent_health"},
		// It signs in itself, as the agent.
		Local: true,
		Flags: func(set *pflag.FlagSet) {
			flags.add(set)
			set.BoolVar(&noBrowser, signin.FlagNoBrowser, false, signin.UsageNoBrowser)
		},
	}, func(ctx context.Context, c *kit.Call) error {
		return linkAgent(ctx, factory.Service, c, flags, approveInBrowser(!noBrowser))
	}), besideAgent)
}

// approval asks a person to let an agent sign in, and answers the agent it became.
type approval func(ctx context.Context, out *output.Writer, asked *oauth.Agent) (*client.Agent, error)

func linkAgent(ctx context.Context, signIn signedIn, c *kit.Call, flags *reportFlags, approve approval) error {
	spec, err := readAgentSpec("musher agent link", c.Name, "nothing was sent")
	if err != nil {
		return err
	}

	reader, err := reportedOn(flags, spec.Harness)
	if err != nil {
		return err
	}

	c.Out.Success("Read %s: %s", wording.Printable(spec.File), who(briefing.New(spec.Agent, nil, nil)))

	c.Out.Info("Musher keeps a copy of the whole file for the members of the organization, where that is turned on")

	var acting *client.Agent

	if !flags.dryRun {
		if acting, err = signInAs(ctx, c.Out, spec.Agent, approve); err != nil {
			return err
		}
	}

	return reportAgent(ctx, signIn, c.Out, flags, reader, newSpecToSend(spec.Agent, spec.File, acting))
}

// agentSpec is an agent's document, and the file it came from, with slashes.
type agentSpec struct {
	*project.Agent

	// File is "" for a spec that is kept in Musher, and Revision then says which it is.
	File     string
	Revision int
}

// readAgentSpec finds and checks an agent's spec for a command, which says what does not
// happen when the spec is wrong.
func readAgentSpec(command, path, otherwise string) (*agentSpec, error) {
	file, err := agentSpecFile(command, path)
	if err != nil {
		return nil, err
	}

	spec, report, err := project.LoadAgent(file)
	if err != nil {
		return nil, source.ValidateFailure(err)
	}

	if spec == nil {
		shown := wording.Printable(filepath.ToSlash(file))

		return nil, &clierrors.CLIError{
			Message: "The agent's spec is not valid, so " + otherwise + ": " + shown,
			Hint: buildinfo.ByEdition(
				"Fix the problems listed above, and check it again with 'musher validate "+shown+"'",
				"Fix the problems listed above, and run this command again"),
			Details: source.Problems(report),
			Code:    clierrors.ExitInvalidSpec,
		}
	}

	return &agentSpec{Agent: trimmed(spec), File: filepath.ToSlash(file)}, nil
}

// trimmed is an agent whose name and title have no space around them.
func trimmed(spec *project.Agent) *project.Agent {
	spec.DisplayName, spec.Title = strings.TrimSpace(spec.DisplayName), strings.TrimSpace(spec.Title)

	return spec
}

// who names an agent for a person, with its role.
func who(brief *briefing.Briefing) string {
	name := wording.Printable(brief.Agent.Profile.DisplayName)

	switch title, expertise := brief.Role(); {
	case expertise != "":
		return name + " (expertise: " + wording.Printable(expertise) + ")"
	case title != "":
		return name + ", " + wording.Printable(title)
	default:
		return name
	}
}

// agentSpecFile finds the spec that a path names: a file, or a folder that holds
// one. No path is the project in the current folder.
func agentSpecFile(command, path string) (string, error) {
	inProject := filepath.Join(path, project.Directory, project.AgentFile)
	candidates := []string{inProject}

	if path != "" {
		candidates = []string{path, inProject, filepath.Join(path, project.AgentFile)}
	}

	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, nil
		}
	}

	if path == "" {
		return "", clierrors.UsageFailure("There is no agent's spec here: "+filepath.ToSlash(inProject)+" does not exist",
			"Run this in the agent's folder, or name its spec: "+command+" <path>")
	}

	return "", clierrors.UsageFailure("There is no agent's spec at "+wording.Printable(filepath.ToSlash(path)),
		"Name an agent.yaml, or a folder that holds one or a .musher/agent.yaml")
}

// signInAs makes sure that reports go out as the agent. It uses the credential that
// is there and asks for an approval only when there is none: whoever else is signed
// in here stays signed in. It answers the agent, which has no ID when only Musher can
// say whose the credential is: a key that was given for this run.
func signInAs(ctx context.Context, out *output.Writer, spec *project.Agent, approve approval) (*client.Agent, error) {
	cfg := config.FromContext(ctx)

	// Whoever gives a key for this run has chosen who it acts as.
	given, found := auth.Resolve(cfg.APIURL(), cfg.ActiveProfileName(), cfg.APIKeyOverride())
	if found && !given.IsSession && !session.IsStoredAPIKey(given.Source) {
		out.Info("Using the API key given for this run")

		return &client.Agent{}, nil
	}

	_, api, err := session.NewAPIClientFromContext(ctx)
	if clierrors.ExitsWith(err, clierrors.ExitAuth) {
		if _, stored := auth.GetSession(cfg.APIURL(), cfg.ActiveProfileName()); stored {
			return nil, signInEnded(err, spec)
		}

		return askToSignIn(ctx, out, spec, approve)
	}

	if err != nil {
		return nil, err
	}

	acting, err := signin.ActingAgent(ctx, api, "Could not check whom the sign-in stored here acts as")

	switch {
	case clierrors.ExitsWith(err, clierrors.ExitAuth):
		return nil, signInEnded(err, spec)
	case err != nil:
		return nil, err //nolint:wrapcheck // it says what failed
	case acting == nil:
		return nil, notThisAgent("a person", spec, "To link the agent beside it, ")
	case !isAgent(acting, spec):
		return nil, notThisAgent("the agent "+wording.Printable(acting.DisplayName), spec,
			"If they are the same agent, make displayName in the spec agree. If not, ")
	}

	out.Success("Signed in already as the agent %s", wording.Printable(acting.DisplayName))

	return acting, nil
}

// isAgent reports whether an agent on Musher is the one a spec is about. The slug says so
// whatever the agent is called now. The name alone still does, as it did before Musher
// knew slugs: when the two have different ones, Musher says that of the spec.
func isAgent(acting *client.Agent, spec *project.Agent) bool {
	return acting.DisplayName == spec.DisplayName || (acting.Slug != "" && acting.Slug == spec.Slug)
}

// askToSignIn signs the agent in with a person's approval.
func askToSignIn(ctx context.Context, out *output.Writer, spec *project.Agent, approve approval) (*client.Agent, error) {
	// A spec may hold a line break or an invisible character, which a sign-in may not.
	for _, stated := range []struct {
		field, value string
		limit        int
	}{{"displayName", spec.DisplayName, signin.AgentNameLimit}, {"title", spec.Title, signin.AgentTitleLimit}} {
		if (stated.field == "title" && stated.value == "") || signin.IsOneLine(stated.value, stated.limit) {
			continue
		}

		return nil, &clierrors.CLIError{
			Message: fmt.Sprintf("The agent cannot sign in with the %s in its spec: it must be one line of 1 to %d characters",
				stated.field, stated.limit),
			Hint: "Shorten it, and leave out line breaks and invisible characters",
			Code: clierrors.ExitInvalidSpec,
		}
	}

	acting, err := approve(ctx, out, &oauth.Agent{Name: spec.DisplayName, Title: spec.Title, Slug: spec.Slug})
	if err != nil {
		return nil, err
	}

	if !isAgent(acting, spec) {
		out.Warning("The agent was approved as %s. Make that the displayName in its spec, or the next link refuses the sign-in as another agent's",
			wording.Printable(acting.DisplayName))
	}

	return acting, nil
}

// approveInBrowser is the sign-in of `musher auth login --agent`. Where nobody can
// answer, it does not open a browser and wait. Without openBrowser the link's page
// shows a code to paste.
func approveInBrowser(openBrowser bool) approval {
	return func(ctx context.Context, out *output.Writer, asked *oauth.Agent) (*client.Agent, error) {
		if !prompt.New(out).CanPrompt() {
			return nil, &clierrors.CLIError{
				Message: "The agent " + wording.Printable(asked.Name) + " is not signed in, and nobody can approve it without an interactive terminal",
				Hint:    "Set MUSHER_API_KEY to the agent's own key, or run this command once in a terminal",
				Code:    clierrors.ExitAuth,
			}
		}

		return signin.InBrowser(ctx, out, openBrowser, asked)
	}
}

// notThisAgent refuses a stored sign-in that acts as somebody else.
func notThisAgent(who string, spec *project.Agent, otherwise string) error {
	return &clierrors.CLIError{
		Message: fmt.Sprintf("The sign-in stored here acts as %s, not as the agent %s. It was left as it is", who, wording.Printable(spec.DisplayName)),
		Hint:    otherwise + keepApart(spec),
		Code:    clierrors.ExitAuth, ErrorCode: "ERR-AUTH-007",
	}
}

// signInEnded is about a stored sign-in that is over. It no longer says whose it
// was, so it is not replaced either.
func signInEnded(cause error, spec *project.Agent) error {
	return &clierrors.CLIError{
		Message: "The sign-in stored here has ended, and Musher no longer says whose it was",
		Hint: "If it was this agent's, run 'musher auth logout' and then this command again. If not, " +
			keepApart(spec),
		Cause: cause,
		Code:  clierrors.ExitAuth, ErrorCode: "ERR-AUTH-005",
	}
}

// keepApart says how an agent gets a sign-in beside the one that is there.
func keepApart(spec *project.Agent) string {
	return "run this command with MUSHER_PROFILE=" + spec.Slug + ", which keeps this agent's sign-in apart"
}
