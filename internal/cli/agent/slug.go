package agent

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/musher-dev/musher-cli/internal/auth"
	"github.com/musher-dev/musher-cli/internal/cli/signin"
	"github.com/musher-dev/musher-cli/internal/cli/source"
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/config"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/harnesssetup"
	"github.com/musher-dev/musher-cli/internal/oauth"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/project"
	"github.com/musher-dev/musher-cli/internal/prompt"
	"github.com/musher-dev/musher-cli/internal/safeio"
	"github.com/musher-dev/musher-cli/internal/session"
	"github.com/musher-dev/musher-cli/internal/wording"
)

// slugPattern is the specification's rule for a metadata.slug.
var slugPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,61}[a-z0-9]$`)

func isSlug(text string) bool { return slugPattern.MatchString(text) }

// slugInMusher is the agent whose spec is to be read in Musher, or "" when the spec is a
// file. Whatever is in this folder under the name that was given is meant before an agent in
// Musher is.
func (f *runFlags) slugInMusher() string {
	if f.fromMusher {
		return f.path
	}

	if f.allowNoSpec || !isSlug(f.path) {
		return ""
	}

	if _, err := os.Lstat(f.path); !os.IsNotExist(err) {
		return ""
	}

	return f.path
}

// spec is what the agent is started from.
func (f *runFlags) spec() (*agentSpec, error) {
	if f.fetched != nil {
		return f.fetched, nil
	}

	return readAgentSpec("musher agent run", f.path, notStarted)
}

// specReader reads the spec of an agent that is kept in Musher.
type specReader struct {
	signIn signedIn
	// approve asks a person to sign the agent in when it is not.
	approve approval
	// patience is how long Musher may take for each of the two questions.
	patience time.Duration
}

// read reads the spec of the agent that is signed in here. Nothing is kept here: an older copy would
// start the agent with a charter that may have changed since, and nobody would see that.
func (r *specReader) read(ctx context.Context, out *output.Writer, slug string, always bool) (*agentSpec, error) {
	acting, err := r.actingAs(ctx, out, slug)
	if err != nil {
		return nil, insteadFromFile(slug, err)
	}

	var found *client.AgentSpecDocument

	err = (&allowance{left: r.patience}).ask(ctx, func(ctx context.Context) error {
		service, failure := r.signIn(ctx)
		if failure == nil {
			found, failure = service.PublishedSpec(ctx, acting.ID)
		}

		return failure //nolint:wrapcheck // the use case says what failed
	})
	if err != nil {
		return nil, insteadFromFile(slug, err)
	}

	const name = project.AgentFile + " in Musher"

	spec, report, err := project.ParseAgent(name, found.Document)
	if err != nil {
		return nil, source.ValidateFailure(err)
	}

	if spec == nil {
		return nil, &clierrors.CLIError{
			Message: "The spec of the agent " + slug + " in Musher is not valid here, so " + notStarted,
			Hint:    "Musher may check by another release of the specification than this musher. Use a newer one, or publish a corrected spec on the agent's page",
			Details: source.Problems(report),
			Code:    clierrors.ExitInvalidSpec,
		}
	}

	if spec.Slug != slug {
		return nil, clierrors.New(clierrors.ExitInvalidSpec, "The spec that Musher has for the agent "+slug+" is about "+wording.Printable(spec.Slug)+", so "+notStarted).
			WithHint("Publish a spec with its own metadata.slug on the agent's page")
	}

	if !always {
		if err := agreesHere(slug, found.Document); err != nil {
			return nil, err
		}
	}

	return &agentSpec{Agent: trimmed(spec), Revision: found.Revision}, nil
}

// actingAs answers the agent of the slug, and asks a person to sign it in when nobody is
// signed in here. The time the person takes is not Musher's.
func (r *specReader) actingAs(ctx context.Context, out *output.Writer, slug string) (acting *client.Agent, err error) {
	err = refuseKey(ctx, slug)
	if err != nil {
		return nil, err
	}

	var asked *oauth.Agent

	ask := func(_ context.Context, _ *output.Writer, agent *oauth.Agent) (*client.Agent, error) {
		asked = agent

		return nil, clierrors.New(clierrors.ExitAuth, "The agent "+slug+" is not signed in here")
	}

	hushed := *out
	hushed.Quiet = true

	err = (&allowance{left: r.patience}).ask(ctx, func(ctx context.Context) (err error) {
		acting, err = signInAs(ctx, &hushed, &project.Agent{Slug: slug, DisplayName: slug}, ask)

		return err
	})

	if asked != nil {
		acting, err = r.approve(ctx, out, asked)
	}

	if err != nil || acting.Slug == slug {
		return acting, err
	}

	who := "the agent " + wording.Printable(acting.DisplayName) + ", which has no slug"
	if acting.Slug != "" {
		who = "the agent " + wording.Printable(acting.DisplayName) + ", whose slug is " + acting.Slug
	}

	return nil, notThisAgent(who, &project.Agent{Slug: slug, DisplayName: slug}, "To start this one, ")
}

// refuseKey says that no key reads a spec, given for this run or stored. What it advises
// never signs anybody in over a credential that is there.
func refuseKey(ctx context.Context, slug string) error {
	cfg := config.FromContext(ctx)

	used, found := auth.Resolve(cfg.APIURL(), cfg.ActiveProfileName(), cfg.APIKeyOverride())
	if !found || used.IsSession {
		return nil
	}

	const message = "An API key cannot read the spec of an agent, and "

	switch {
	case !session.IsStoredAPIKey(used.Source):
		return clierrors.New(clierrors.ExitPermission, message+"one was given for this run").
			WithHint("Run this command again without MUSHER_API_KEY and --api-key. It then says how to sign the agent in")
	case cfg.ActiveProfileName() == slug:
		return clierrors.New(clierrors.ExitPermission, message+"one is stored here").
			WithHint("Remove it with 'musher auth logout --profile " + slug + "', and run this command again")
	default:
		return clierrors.New(clierrors.ExitPermission, message+"one is stored here").
			WithHint("To start this one, " + keepApart(&project.Agent{Slug: slug}))
	}
}

// approveSlug asks a person to approve the agent of a slug. Nobody is asked by a dry run, or
// where nobody can answer.
func approveSlug(dryRun, openBrowser bool) approval {
	return func(ctx context.Context, out *output.Writer, asked *oauth.Agent) (*client.Agent, error) {
		if dryRun || !prompt.New(out).CanPrompt() {
			return nil, clierrors.New(clierrors.ExitAuth,
				"The agent "+asked.Slug+" is not signed in here, and its spec in Musher is read as the agent itself").
				WithHint("Run this command once in a terminal, without --dry-run. A person then approves the sign-in in a browser")
		}

		// The page adds an agent when none has the slug, and a typing error is one that none has.
		out.ForPerson().Info("Sign in the agent %s: choose its organization on the page, which then offers to reconnect the agent. "+
			"When it offers to connect one, decline: that would add a new agent, because none there has this slug", asked.Slug)

		return signin.InBrowser(ctx, out, openBrowser, asked)
	}
}

// insteadFromFile adds to a failure how the agent can be started without what failed.
func insteadFromFile(slug string, err error) error {
	failure := &clierrors.CLIError{Message: "The spec of the agent " + slug + " was not read from Musher", Code: clierrors.ExitGeneral, Cause: err}

	var known *clierrors.CLIError
	if clierrors.As(err, &known) {
		copied := *known
		failure = &copied
	}

	failure.Message = strings.TrimSuffix(failure.Message, ".") + ", so " + notStarted
	failure.Hint = strings.TrimSuffix(failure.Hint, ".")

	if failure.Hint != "" {
		failure.Hint += ". "
	}

	// A file of another name than agent.yaml may be in any folder.
	failure.Hint += "To start it without Musher, save a copy of its agent.yaml as " + slug + ".yaml and run 'musher agent run " + slug +
		".yaml'. The agent's page offers the download"

	return failure
}

// agreesHere refuses a start when a file of the folder here is about the same agent and says
// something else. Which of the two is meant is the person's to say.
func agreesHere(slug, published string) error {
	for _, file := range []string{
		filepath.Join(project.Directory, project.AgentFile), project.AgentFile, filepath.Join("agents", slug, project.AgentFile),
	} {
		content, exists, err := safeio.ReadFileIfExists(file)
		if err != nil {
			return harnesssetup.Unreadable(file, err) //nolint:wrapcheck // it says what failed
		}

		if !exists || sameLines(string(content)) == sameLines(published) || !isAbout(file, slug, string(content)) {
			continue
		}

		shown := wording.Printable(filepath.ToSlash(file))

		return &clierrors.CLIError{
			Message: shown + " is about the agent " + slug + " too, and differs from its spec in Musher, so " + notStarted,
			Hint: "Use the file with 'musher agent run ./" + shown + "', or the spec in Musher with 'musher agent run " + slug +
				" --from-musher'",
			Code: clierrors.ExitConflict,
		}
	}

	return nil
}

// sameLines is a text with the line ends of Unix: git may check a file out with others.
func sameLines(text string) string { return strings.ReplaceAll(text, "\r\n", "\n") }

// isAbout reports whether a document is an agent's. One that is wrong is, when the slug is
// anywhere in it: what it meant to say is not known.
func isAbout(file, slug, text string) bool {
	agent, _, err := project.LoadAgent(file)
	if err == nil && agent != nil {
		return agent.Slug == slug
	}

	return strings.Contains(text, slug)
}
