package main

import (
	"context"
	"errors"
	"time"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/auth"
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/config"
	"github.com/musher-dev/musher-cli/internal/env"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/oauth"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/prompt"
	"github.com/musher-dev/musher-cli/internal/terminal"
)

// signInPatience is how long the server keeps an unfinished sign-in.
const signInPatience = 10 * time.Minute

// runBrowserLogin signs the person in on Musher's own pages and stores the
// session.
func runBrowserLogin(cmd *cobra.Command, out *output.Writer, openBrowser bool) error {
	cfg := config.FromContext(cmd.Context())

	httpClient, err := client.NewInstrumentedHTTPClient(cfg.CACertFile())
	if err != nil {
		return clierrors.ConfigFailed("initialize HTTP client", err)
	}

	ctx, cancel := context.WithTimeout(cmd.Context(), signInPatience)
	defer cancel()

	asked := false

	signIn := &oauth.SignIn{
		HTTP:   httpClient,
		APIURL: cfg.APIURL(),
		Invite: func(link string, opened, shows bool) {
			inviteToSignIn(out, link, opened, shows)

			asked = shows
		},
		Again: func(reason error) {
			out.Debug("a pasted code was refused: %v", reason)
			person := out.ForPerson()
			person.Warning("That code was not accepted. Copy the whole code, or open the link again for a new one.")
			person.Print("Code: ")
		},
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

	if err != nil {
		return signInFailed(err, cfg.APIURL())
	}

	stored := browserSession(server, tokens, time.Now())
	if storeErr := storeSignIn(out, cfg, stored); storeErr != nil {
		return storeErr
	}

	out.Success("Signed in")
	reportSessionIdentity(cmd, out, client.NewWithHTTPClient(cfg.APIURL(), stored.AccessToken, httpClient))

	if env.Get(env.APIKey) != "" {
		out.Warning("MUSHER_API_KEY is set, so commands use that key instead of this sign-in. Unset it to use the sign-in.")
	}

	return nil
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
		out.Error("Code: ")
	}
}

// signInFailed says what to do about a sign-in that did not finish.
func signInFailed(cause error, apiURL string) *clierrors.CLIError {
	failure := &clierrors.CLIError{
		Hint:      "Run 'musher auth login' to start again",
		Cause:     cause,
		Code:      clierrors.ExitAuth,
		ErrorCode: "ERR-AUTH-006",
	}

	switch {
	case errors.Is(cause, oauth.ErrUnsupported):
		failure.Cause = nil
		failure.Message = apiURL + " does not offer sign-in with the browser"
		failure.Hint = "Run 'musher auth login --api-key -' or 'musher auth login --password'"
	case errors.Is(cause, oauth.ErrDeclined):
		failure.Message = "You declined the sign-in"
	case errors.Is(cause, oauth.ErrRefused):
		failure.Message = "The sign-in was not accepted"
		failure.Hint = "The code may have expired. Run 'musher auth login' to start again"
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
