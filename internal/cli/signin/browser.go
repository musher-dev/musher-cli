// Package signin signs a person or an agent in and keeps the session, for the commands
// and the home screen alike.
package signin

import (
	"context"
	"errors"
	"time"

	"github.com/musher-dev/musher-cli/internal/auth"
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/config"
	"github.com/musher-dev/musher-cli/internal/env"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/oauth"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/prompt"
	"github.com/musher-dev/musher-cli/internal/session"
	"github.com/musher-dev/musher-cli/internal/terminal"
)

// signInPatience is how long the server keeps an unfinished sign-in.
const signInPatience = 10 * time.Minute

// revokePatience bounds how long ending a sign-in that is not kept may take.
const revokePatience = 10 * time.Second

// InBrowser signs the person in on Musher's own pages and stores the
// session. With an agent, the person approves that it acts as itself, and any other
// outcome is an error that leaves the stored credentials as they were. It answers
// the agent that the sign-in acts as, which the person may have renamed, or nil
// for a person.
func InBrowser(
	parent context.Context, out *output.Writer, openBrowser bool, agent *oauth.Agent,
) (*client.Agent, error) {
	cfg := config.FromContext(parent)

	httpClient, err := client.NewInstrumentedHTTPClient(cfg.CACertFile())
	if err != nil {
		return nil, clierrors.ConfigFailed("initialize HTTP client", err)
	}

	signIn := &oauth.SignIn{HTTP: httpClient, APIURL: cfg.APIURL(), Agent: agent}

	server, tokens, err := approvedInBrowser(parent, out, signIn, openBrowser)
	if err != nil {
		return nil, signInFailed(err, cfg.APIURL(), agent != nil)
	}

	stored := session.BrowserSession(server, tokens, time.Now())
	api := client.NewWithHTTPClient(cfg.APIURL(), stored.AccessToken, httpClient)
	signedIn := "Signed in"

	var acting *client.Agent

	if agent != nil {
		if acting, err = confirmAgent(parent, api, agent); err != nil {
			ending, stop := context.WithTimeout(context.WithoutCancel(parent), revokePatience)
			defer stop()

			if revokeErr := server.Revoke(ending, httpClient, stored.RefreshToken); revokeErr != nil {
				out.Debug("could not end the session on the server: %v", revokeErr)
			}

			return nil, err
		}

		signedIn += " as the agent " + acting.DisplayName
	}

	if storeErr := storeSignIn(out, cfg, stored); storeErr != nil {
		return nil, storeErr
	}

	out.Success("%s", signedIn)
	reportSessionIdentity(parent, out, api)

	if env.Get(env.APIKey) != "" {
		out.Warning("MUSHER_API_KEY is set, so commands use that key instead of this sign-in. Unset it to use the sign-in.")
	}

	return acting, nil
}

// approvedInBrowser shows a person where to sign in, and waits until they did.
func approvedInBrowser(
	parent context.Context, out *output.Writer, signIn *oauth.SignIn, openBrowser bool,
) (*oauth.Server, *oauth.Tokens, error) {
	ctx, cancel := context.WithTimeout(parent, signInPatience)
	defer cancel()

	asked := false

	signIn.Invite = func(link string, opened, shows bool) {
		inviteToSignIn(out, link, opened, shows)

		asked = shows
	}

	signIn.Again = func(reason error) {
		out.Debug("a pasted code was refused: %v", reason)
		person := out.ForPerson()
		person.Warning("That code was not accepted. Copy the whole code, or open the link again for a new one.")
		person.Print("Code: ")
	}

	if openBrowser {
		signIn.Open = func(link string) bool { return terminal.OpenBrowser(ctx, link) }
	}

	if interactive := prompt.New(out); interactive.CanPrompt() {
		lines, stop := interactive.Lines()
		defer stop()

		signIn.Pasted = lines
	}

	server, tokens, err := signIn.Run(ctx)

	// The cursor may still be behind "Code: ". What follows, a warning or an
	// error included, starts on a line of its own.
	if asked {
		out.Error("\n")
	}

	return server, tokens, err //nolint:wrapcheck // signInFailed reads its type
}

// inviteToSignIn says where to sign in. The link is written even with --quiet:
// without it there is no way to go on.
func inviteToSignIn(out *output.Writer, link string, opened, shows bool) {
	switch {
	case opened && shows:
		out.Error("Opening your browser to sign in to Musher.\n\n" +
			"If it does not open, or cannot come back here, open this link and paste the code it shows:\n\n")
	case opened:
		out.Error("Opening your browser to sign in to Musher. If it does not open, open this link:\n\n")
	case shows:
		out.Error("Open this link in a browser to sign in to Musher, then paste the code it shows:\n\n")
	default:
		out.Error("Open this link in a browser on this machine to sign in to Musher:\n\n")
	}

	out.Error("  %s\n\n", link)

	if shows {
		out.Error("The code works once, for 5 minutes. If your terminal does not paste with Ctrl+V, try Ctrl+Shift+V.\n\n")
		out.Error("Code: ")
	}
}

// signInFailed says what to do about a sign-in that did not finish.
func signInFailed(cause error, apiURL string, asAgent bool) *clierrors.CLIError {
	again := "Run 'musher auth login' to start again"
	if asAgent {
		again = "Run the same command to start again"
	}

	failure := &clierrors.CLIError{
		Hint:      again,
		Cause:     cause,
		Code:      clierrors.ExitAuth,
		ErrorCode: "ERR-AUTH-006",
	}

	switch {
	case errors.Is(cause, oauth.ErrUnsupported):
		failure.Cause = nil
		failure.Message = apiURL + " does not offer sign-in with the browser"
		failure.Hint = "Run 'musher auth login --api-key -' or 'musher auth login --password'"
	case errors.Is(cause, oauth.ErrNoAgents):
		failure.Cause = nil
		failure.Message = apiURL + " cannot sign an agent in as itself yet"
		failure.Hint = "Nothing was opened or signed in. A sign-in without the agent's name would act as the person who approves it"
	case errors.Is(cause, oauth.ErrDeclined):
		failure.Message = "You declined the sign-in"
	case errors.Is(cause, oauth.ErrRefused):
		failure.Message = "The sign-in was not accepted"
		failure.Hint = "The code may have expired. " + again
	case errors.Is(cause, context.DeadlineExceeded):
		failure.Message = "Nobody signed in within 10 minutes"
		failure.Code = clierrors.ExitTimeout
	case errors.Is(cause, context.Canceled):
		failure.Message = "The sign-in was canceled"
	default:
		return clierrors.AuthFailed(cause)
	}

	return failure
}

// storeSignIn keeps a new session, and forgets what belonged to the person who
// was signed in before.
func storeSignIn(out *output.Writer, cfg *config.Config, stored *auth.StoredSession) error {
	if err := auth.StoreSession(cfg.APIURL(), cfg.ActiveProfileName(), stored); err != nil {
		return clierrors.Wrap(clierrors.ExitGeneral, "Could not store the session", err).
			WithHint("Set MUSHER_API_KEY instead, or check the permissions on your credentials directory")
	}

	if err := config.ClearCachedContext(cfg.APIURL(), cfg.ActiveProfileName()); err != nil {
		out.Debug("could not clear the cached deployment context: %v", err)
	}

	return nil
}
