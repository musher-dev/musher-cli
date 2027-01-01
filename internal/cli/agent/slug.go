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

// slugInMusher is the agent whose spec is to be read in Musher, or "" when there is a file or
// folder of the name that was given.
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

// fetch reads the spec in Musher when that is what the agent is started from. Something here
// that is named like the agent is its spec as it was before there were slugs, unless the spec
// has moved into Musher: then it is held to the same rule as a file in any other place.
func (f *runFlags) fetch(ctx context.Context, out *output.Writer, signIn signedIn) (err error) {
	reader := &specReader{signIn: signIn, approve: approveSlug(f.dryRun, !f.noBrowser), patience: checkPatience}

	if slug := f.slugInMusher(); slug != "" {
		f.fetched, err = reader.read(ctx, out, slug, f.fromMusher)

		return err
	}

	slug := f.path
	if f.alone || f.allowNoSpec || !isSlug(slug) {
		return nil
	}

	isOwn, err := isSpecOf(slug)
	if err != nil {
		return err
	}

	// A name that is only a folder's asks nobody to sign in.
	reader.approve = func(context.Context, *output.Writer, *oauth.Agent) (*client.Agent, error) {
		return nil, clierrors.New(clierrors.ExitAuth, "The agent "+slug+" is not signed in here")
	}

	found, unread := reader.published(ctx, out, slug)

	switch {
	case ctx.Err() != nil:
		return unread
	case unread != nil && isOwn:
		if mayPass(unread) {
			out.Warning("Musher did not say whether it keeps the spec of the agent %s, so %s in this folder is used. "+
				"If the spec has moved into Musher, this one may be out of date", slug, slug)
		}

		return nil
	// The name may well be the agent's, and the next try can succeed.
	case unread != nil && mayPass(unread):
		return unread
	case unread != nil:
		return orFromMusher(slug)
	}

	if f.fetched, err = started(slug, found, false); err == nil && !isOwn {
		out.Info("Ignored %s in this folder: it is not the spec of the agent %s, which is kept in Musher", slug, slug)
	}

	return err
}

// orFromMusher is what is wrong with the file or folder named like an agent, with the other
// thing that may have been meant. It is nil when that is a spec that can be run.
func orFromMusher(slug string) error {
	_, err := readAgentSpec("musher agent run", slug, notStarted)

	var wrong *clierrors.CLIError
	if !clierrors.As(err, &wrong) {
		return err
	}

	return wrong.WithHint(strings.TrimSuffix(wrong.Hint, ".") +
		". If the agent " + slug + " was meant, and its spec is kept in Musher, run 'musher agent run " + slug + " --from-musher'")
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
	found, err := r.published(ctx, out, slug)
	if err != nil {
		return nil, err
	}

	return started(slug, found, always)
}

// published is the newest spec in Musher of the agent that is signed in here, when it is kept
// there.
func (r *specReader) published(ctx context.Context, out *output.Writer, slug string) (*client.AgentSpecDocument, error) {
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

	return found, nil
}

// started is a spec from Musher as an agent is started from it. always says that no file here
// counts.
func started(slug string, found *client.AgentSpecDocument, always bool) (*agentSpec, error) {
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
	files := []string{
		filepath.Join(project.Directory, project.AgentFile), project.AgentFile, filepath.Join("agents", slug, project.AgentFile),
	}

	if file, err := agentSpecFile("", slug); err == nil {
		files = append(files, file)
	}

	for _, file := range files {
		content, exists, err := safeio.ReadFileIfExists(file)
		if err != nil {
			return harnesssetup.Unreadable(file, err) //nolint:wrapcheck // it says what failed
		}

		if !exists || sameLines(string(content)) == sameLines(published) || !project.IsAgentOf(slug, string(content)) {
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

// sameLines is a text with the line ends of Unix and none at its end. git may check a file out
// with others, and an editor or a copy may add or drop the last one.
func sameLines(text string) string {
	return strings.TrimRight(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
}

// isSpecOf reports whether the file or folder named like an agent has its spec.
func isSpecOf(slug string) (bool, error) {
	file, missing := agentSpecFile("", slug)
	if missing != nil {
		return false, nil //nolint:nilerr // a folder without a spec is no failure
	}

	content, _, err := safeio.ReadFileIfExists(file)
	if err != nil {
		return false, harnesssetup.Unreadable(file, err) //nolint:wrapcheck // it says what failed
	}

	return project.IsAgentOf(slug, string(content)), nil
}
