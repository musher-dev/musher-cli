package main

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/musher-dev/musher-cli/internal/auth"
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/config"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/oauth"
	"github.com/musher-dev/musher-cli/internal/platform"
)

// newAPIClientFromContext creates an authenticated API client using stored credentials.
// Config is retrieved from context to determine the API URL, then credentials are resolved.
func newAPIClientFromContext(ctx context.Context) (auth.CredentialSource, *client.Client, error) {
	cfg := config.FromContext(ctx)
	apiURL := cfg.APIURL()

	httpClient, err := client.NewInstrumentedHTTPClient(cfg.CACertFile())
	if err != nil {
		return "", nil, clierrors.ConfigFailed("initialize HTTP client", err).
			WithHint("Set MUSHER_NETWORK_CA_CERT_FILE to a readable PEM bundle, or unset it and retry")
	}

	renew := func(ctx context.Context, stored *auth.StoredSession) (*auth.StoredSession, error) {
		if stored.Server != nil {
			tokens, renewErr := stored.Server.Refresh(ctx, httpClient, stored.RefreshToken)
			if renewErr != nil {
				return nil, renewErr //nolint:wrapcheck // renewSession says what it was for
			}

			return browserSession(stored.Server, tokens, time.Now()), nil
		}

		// Unauthenticated on purpose: the refresh endpoint takes the refresh
		// token in its body, and the only access token available is the expired
		// one being replaced.
		session, renewErr := client.NewWithHTTPClient(apiURL, "", httpClient).RefreshSession(ctx, stored.RefreshToken)
		if renewErr != nil {
			return nil, renewErr //nolint:wrapcheck // renewSession says what it was for
		}

		return storedSessionFrom(session, time.Now()), nil
	}

	cred, err := resolveCredentials(ctx, cfg, renew)
	if err != nil {
		return "", nil, err
	}

	if !cred.IsSession {
		return cred.Source, client.NewWithHTTPClient(apiURL, cred.Bearer, httpClient), nil
	}

	return cred.Source, client.NewWithBearer(apiURL, liveSession(cfg, renew), httpClient), nil
}

// renewal exchanges a session's refresh token for a new session.
type renewal func(ctx context.Context, stored *auth.StoredSession) (*auth.StoredSession, error)

// resolveCredentials picks the credential for this command, renewing an expired
// session when it can.
//
// The --api-key flag is held on Config rather than in the environment or viper,
// so it can never leak into a persisted config file. Below the flag and the
// environment, an expired-but-renewable session outranks a stored API key: the
// person signed in after they stored it.
func resolveCredentials(ctx context.Context, cfg *config.Config, renew renewal) (auth.Credential, error) {
	cred, found := auth.Resolve(cfg.APIURL(), cfg.ActiveProfileName(), cfg.APIKeyOverride())
	if found && !isStoredAPIKey(cred.Source) {
		return cred, nil
	}

	renewed, err := renewSession(ctx, cfg, renew)
	if err == nil {
		return auth.SessionCredential(renewed), nil
	}

	if found {
		slog.Debug("using the stored API key instead of the session", "component", "auth", "error", err.Error())

		return cred, nil
	}

	return auth.Credential{}, err
}

// isStoredAPIKey reports whether a source is an API key held on this machine,
// as opposed to one the user supplied for this invocation.
func isStoredAPIKey(source auth.CredentialSource) bool {
	return source == auth.SourceKeyring || source == auth.SourceFile
}

// liveSession gives each request the stored session's access token, and renews
// it first when it has expired. A browser sign-in's token lasts minutes, so a
// build and deploy outlives several.
func liveSession(cfg *config.Config, renew renewal) client.Bearer {
	var (
		one     sync.Mutex
		current *auth.StoredSession
	)

	return func(ctx context.Context) (string, error) {
		one.Lock()
		defer one.Unlock()

		if current == nil || current.Expired(time.Now()) {
			renewed, err := renewSession(ctx, cfg, renew)
			if err != nil {
				return "", err
			}

			current = renewed
		}

		return current.AccessToken, nil
	}
}

// renewSession answers the stored session, renewed and stored again if it has
// expired. One command does so at a time, and a command that waited uses what
// the other one got.
func renewSession(ctx context.Context, cfg *config.Config, renew renewal) (*auth.StoredSession, error) {
	apiURL, profile := cfg.APIURL(), cfg.ActiveProfileName()

	stored, found := auth.GetSession(apiURL, profile)
	if found && !stored.Expired(time.Now()) {
		return &stored, nil
	}

	if !found || !stored.Renewable() {
		return nil, clierrors.NotAuthenticated()
	}

	unlock := auth.LockSession(ctx, apiURL, profile)
	defer unlock()

	stored, found = auth.GetSession(apiURL, profile)
	if found && !stored.Expired(time.Now()) {
		return &stored, nil
	}

	if !found {
		return nil, clierrors.NotAuthenticated()
	}

	renewed, err := renew(ctx, &stored)
	if err != nil {
		return nil, renewalFailed(err)
	}

	if err := auth.StoreSession(apiURL, profile, renewed); err != nil {
		// The new token works for this command. The stored refresh token is
		// spent, so the next one has to sign in again.
		slog.Warn("could not store the renewed session; sign in again before the next command",
			"component", "auth", "error", err.Error())
	}

	return renewed, nil
}

// renewalFailed tells a session that is over from a server that could not be
// asked, since only the first is fixed by signing in again.
func renewalFailed(cause error) *clierrors.CLIError {
	if errors.Is(cause, oauth.ErrRefused) || errors.Is(cause, client.ErrUnauthenticated) {
		return &clierrors.CLIError{
			Message:   "Your sign-in has ended",
			Hint:      "Run 'musher auth login' to sign in again",
			Cause:     cause,
			Code:      clierrors.ExitAuth,
			ErrorCode: "ERR-AUTH-005",
		}
	}

	return clierrors.Wrap(clierrors.ExitNetwork, "Could not renew your sign-in", cause).
		WithHint("Check your connection and try again. You are still signed in")
}

// storedSessionFrom converts an API session into its persisted form, turning
// the server's relative lifetime into an absolute expiry.
func storedSessionFrom(session *client.Session, now time.Time) *auth.StoredSession {
	stored := &auth.StoredSession{
		AccessToken:  session.AccessToken,
		RefreshToken: session.RefreshToken,
		SessionID:    session.SessionID,
	}

	if session.ExpiresIn > 0 {
		stored.ExpiresAt = now.Add(time.Duration(session.ExpiresIn) * time.Second)
	}

	return stored
}

// browserSession is the persisted form of a sign-in in the browser.
func browserSession(server *oauth.Server, tokens *oauth.Tokens, now time.Time) *auth.StoredSession {
	return &auth.StoredSession{
		AccessToken:  tokens.AccessToken,
		RefreshToken: tokens.RefreshToken,
		ExpiresAt:    now.Add(tokens.Lifetime()),
		Server:       server,
	}
}

// requireAuthFromContext returns an authenticated API client or a CLIError.
func requireAuthFromContext(ctx context.Context) (*client.Client, error) {
	_, c, err := newAPIClientFromContext(ctx)

	return c, err
}

// serviceKey is where a test puts the service that a command runs with, so that a
// whole command line can be run against a scripted API.
type serviceKey struct{}

// platformService returns the use cases of the platform's resources, signed in
// and in the organization and environment this command acts in.
func platformService(ctx context.Context) (*platform.Service, error) {
	if service, ok := ctx.Value(serviceKey{}).(*platform.Service); ok {
		return service, nil
	}

	api, err := requireAuthFromContext(ctx)
	if err != nil {
		return nil, err
	}

	return platform.New(api, scopeOf(config.FromContext(ctx))), nil
}

// scopeOf is the organization and environment asked for.
func scopeOf(cfg *config.Config) platform.Scope {
	return platform.Scope(cfg.Scope())
}

// configForPublicClient returns the API URL from config (no auth needed).
func configForPublicClient(ctx context.Context) string {
	return config.FromContext(ctx).APIURL()
}

// newPublicAPIClient creates an unauthenticated client for public endpoints.
func newPublicAPIClient(apiURL string) *client.Client {
	return client.New(apiURL, "")
}
