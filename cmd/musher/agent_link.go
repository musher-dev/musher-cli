package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/musher-dev/musher-cli/internal/auth"
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/config"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/oauth"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/project"
	"github.com/musher-dev/musher-cli/internal/prompt"
)

func newAgentLinkCmd() *cobra.Command {
	var noBrowser bool

	flags := &reportFlags{}

	return withLifecycle(newRunCmd(&commandSpec{
		Use:   "link [path]",
		Short: "Link the agent in this folder to Musher and report until stopped",
		Long: `Put the agent whose spec is in this folder under Agents in Musher, and keep it
there while it runs. Run it beside the agent. In order, it:

  1. checks the agent's spec, .musher/agent.yaml, as 'musher validate' does. A path
     names another file, or a folder that holds one;
  2. signs the agent in as itself, if this machine has no sign-in yet. A person in
     your organization approves it in the browser. In a container or over SSH the
     browser cannot come back to this machine: --no-browser prints a link whose page
     shows a code to paste here;
  3. reports how the agent is until stopped with Ctrl-C or SIGTERM, as 'musher
     agent report' does and with its exit codes.

Musher does not receive the spec yet. Only the agent's name and title are sent, to
ask for the approval, and then its reports.

With MUSHER_API_KEY set to the agent's own key, it uses that and opens no browser.
It never replaces the sign-in of a person or of another agent: set MUSHER_PROFILE
to keep this agent's sign-in apart.

Like the report, it starts, stops and changes nothing of the agent's.`,
		Example: `  musher agent link
  musher agent link agents/balto
  musher agent link --no-browser
  MUSHER_PROFILE=balto musher agent link
  musher agent link --once`,
		Operations: []string{"list_organizations", "list_organization_agents", "report_agent_health"},
		// It signs in itself, as the agent.
		Local: true,
		Flags: func(set *pflag.FlagSet) {
			flags.add(set)
			set.BoolVar(&noBrowser, flagNoBrowser, false, usageNoBrowser)
		},
	}, func(ctx context.Context, c *call) error {
		return linkAgent(ctx, c, flags, approveInBrowser(!noBrowser))
	}), besideAgent)
}

// approval asks a person to let an agent sign in, and answers the agent it became.
type approval func(ctx context.Context, out *output.Writer, asked *oauth.Agent) (*client.Agent, error)

func linkAgent(ctx context.Context, c *call, flags *reportFlags, approve approval) error {
	spec, err := readAgentSpec(c.Out, c.Name)
	if err != nil {
		return err
	}

	c.Out.Info("Musher does not receive the spec yet, only how the agent is")

	if !flags.dryRun {
		if err := signInAs(ctx, c.Out, spec, approve); err != nil {
			return err
		}
	}

	return reportAgent(ctx, c.Out, flags)
}

// readAgentSpec checks the agent's spec and says who the agent is.
func readAgentSpec(out *output.Writer, path string) (*project.Agent, error) {
	file, err := agentSpecFile(path)
	if err != nil {
		return nil, err
	}

	spec, report, err := project.LoadAgent(file)
	if err != nil {
		return nil, validateFailure(err)
	}

	shown := printable(filepath.ToSlash(file))

	if spec == nil {
		return nil, &clierrors.CLIError{
			Message: "The agent's spec is not valid, so nothing was sent: " + shown,
			Hint:    "Fix the problems listed above, and check it again with 'musher validate " + shown + "'",
			Details: problems(report),
			Code:    clierrors.ExitInvalidSpec,
		}
	}

	spec.DisplayName, spec.Title = strings.TrimSpace(spec.DisplayName), strings.TrimSpace(spec.Title)

	who := printable(spec.DisplayName)
	if spec.Title != "" {
		who += ", " + printable(spec.Title)
	}

	out.Success("Read %s: %s", shown, who)

	return spec, nil
}

// agentSpecFile finds the spec that a path names: a file, or a folder that holds
// one. No path is the project in the current folder.
func agentSpecFile(path string) (string, error) {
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
		return "", usageFailure("There is no agent's spec here: "+filepath.ToSlash(inProject)+" does not exist",
			"Run this in the agent's folder, or name its spec: musher agent link <path>")
	}

	return "", usageFailure("There is no agent's spec at "+printable(filepath.ToSlash(path)),
		"Name an agent.yaml, or a folder that holds one or a .musher/agent.yaml")
}

// signInAs makes sure that reports go out as the agent. It uses the credential that
// is there and asks for an approval only when there is none: whoever else is signed
// in here stays signed in.
func signInAs(ctx context.Context, out *output.Writer, spec *project.Agent, approve approval) error {
	cfg := config.FromContext(ctx)

	// Whoever gives a key for this run has chosen who it acts as.
	given, found := auth.Resolve(cfg.APIURL(), cfg.ActiveProfileName(), cfg.APIKeyOverride())
	if found && !given.IsSession && !isStoredAPIKey(given.Source) {
		out.Info("Using the API key given for this run")

		return nil
	}

	_, api, err := newAPIClientFromContext(ctx)
	if exitsWith(err, clierrors.ExitAuth) {
		if _, stored := auth.GetSession(cfg.APIURL(), cfg.ActiveProfileName()); stored {
			return signInEnded(err, spec)
		}

		return askToSignIn(ctx, out, spec, approve)
	}

	if err != nil {
		return err
	}

	acting, err := actingAgent(ctx, api, "Could not check whom the sign-in stored here acts as")

	switch {
	case exitsWith(err, clierrors.ExitAuth):
		return signInEnded(err, spec)
	case err != nil:
		return err
	case acting == nil:
		return notThisAgent("a person", spec, "To link the agent beside it, ")
	case acting.DisplayName != spec.DisplayName:
		return notThisAgent("the agent "+printable(acting.DisplayName), spec,
			"If they are the same agent, make displayName in the spec agree. If not, ")
	}

	out.Success("Signed in already as the agent %s", printable(acting.DisplayName))

	return nil
}

func exitsWith(err error, code int) bool {
	var cliErr *clierrors.CLIError

	return clierrors.As(err, &cliErr) && cliErr.Code == code
}

// askToSignIn signs the agent in with a person's approval.
func askToSignIn(ctx context.Context, out *output.Writer, spec *project.Agent, approve approval) error {
	// A spec allows longer ones than a sign-in does.
	for _, stated := range []struct {
		field, value string
		limit        int
	}{{"displayName", spec.DisplayName, agentNameLimit}, {"title", spec.Title, agentTitleLimit}} {
		if (stated.field == "title" && stated.value == "") || isOneLine(stated.value, stated.limit) {
			continue
		}

		return &clierrors.CLIError{
			Message: fmt.Sprintf("The agent cannot sign in with the %s in its spec: it must be one line of 1 to %d characters",
				stated.field, stated.limit),
			Hint: "Shorten it, and leave out line breaks and invisible characters",
			Code: clierrors.ExitInvalidSpec,
		}
	}

	acting, err := approve(ctx, out, &oauth.Agent{Name: spec.DisplayName, Title: spec.Title})
	if err != nil {
		return err
	}

	if acting.DisplayName != spec.DisplayName {
		out.Warning("The agent was approved as %s. Make that the displayName in its spec, or the next link refuses the sign-in as another agent's",
			printable(acting.DisplayName))
	}

	return nil
}

// approveInBrowser is the sign-in of `musher auth login --agent`. Where nobody can
// answer, it does not open a browser and wait. Without openBrowser the link's page
// shows a code to paste.
func approveInBrowser(openBrowser bool) approval {
	return func(ctx context.Context, out *output.Writer, asked *oauth.Agent) (*client.Agent, error) {
		if !prompt.New(out).CanPrompt() {
			return nil, &clierrors.CLIError{
				Message: "The agent " + printable(asked.Name) + " is not signed in, and nobody can approve it without an interactive terminal",
				Hint:    "Set MUSHER_API_KEY to the agent's own key, or run this command once in a terminal",
				Code:    clierrors.ExitAuth,
			}
		}

		return runBrowserLogin(ctx, out, openBrowser, asked)
	}
}

// notThisAgent refuses a stored sign-in that acts as somebody else.
func notThisAgent(who string, spec *project.Agent, otherwise string) error {
	return &clierrors.CLIError{
		Message: fmt.Sprintf("The sign-in stored here acts as %s, not as the agent %s. It was left as it is", who, printable(spec.DisplayName)),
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
