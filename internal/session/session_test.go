package session

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/musher-dev/musher-cli/internal/auth"
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/config"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/oauth"
	"github.com/musher-dev/musher-cli/internal/testutil/authtest"
)

const storedTestKey = "mush_stored12.storedkeyvalue"

// fakeRefresher stands in for the API client so the refresh path can be driven
// without a server.
type fakeRefresher struct {
	session  *client.Session
	err      error
	calls    int
	gotToken string
}

func (f *fakeRefresher) renew(_ context.Context, stored *auth.StoredSession) (*auth.StoredSession, error) {
	f.calls++
	f.gotToken = stored.RefreshToken

	if f.err != nil {
		return nil, f.err
	}

	return StoredSessionFrom(f.session, time.Now()), nil
}

// TestResolveCredentialsRefreshesExpiredSession is the auto-refresh path: a
// lapsed session must renew itself rather than send the user back to login.
func TestResolveCredentialsRefreshesExpiredSession(t *testing.T) {
	cfg := authtest.Config(t)

	authtest.StoreSession(t, cfg, &auth.StoredSession{
		AccessToken:  "stale-token",
		RefreshToken: "refresh-token",
		ExpiresAt:    time.Now().Add(-time.Hour),
		SessionID:    "sess_1",
	})

	refresher := &fakeRefresher{session: &client.Session{
		AccessToken:  "fresh-token",
		RefreshToken: "rotated-refresh",
		ExpiresIn:    900,
		SessionID:    "sess_1",
	}}

	cred, err := resolveCredentials(t.Context(), cfg, refresher.renew)
	if err != nil {
		t.Fatal("resolveCredentials found no credential after a successful refresh")
	}

	if cred.Source != auth.SourceSession || cred.Bearer != "fresh-token" || !cred.IsSession {
		t.Errorf("credential = %+v, want the refreshed session token", cred)
	}

	if refresher.calls != 1 {
		t.Errorf("renewed %d times, want 1", refresher.calls)
	}

	if refresher.gotToken != "refresh-token" {
		t.Errorf("refresh token sent = %q, want %q", refresher.gotToken, "refresh-token")
	}

	// The renewed session must be persisted, or every command would refresh.
	stored, found := auth.GetSession(cfg.APIURL(), cfg.ActiveProfileName())
	if !found {
		t.Fatal("the refreshed session was not stored")
	}

	if stored.AccessToken != "fresh-token" || stored.RefreshToken != "rotated-refresh" {
		t.Errorf("stored session = %+v, want the refreshed tokens", stored)
	}

	if stored.Expired(time.Now()) {
		t.Error("the stored session was written back already expired")
	}
}

// TestResolveCredentialsFallsBackWhenRefreshFails covers the other half: a dead
// refresh token must not strand a user who also holds an API key.
func TestResolveCredentialsFallsBackWhenRefreshFails(t *testing.T) {
	cfg := authtest.Config(t)

	authtest.StoreSession(t, cfg, &auth.StoredSession{
		AccessToken:  "stale-token",
		RefreshToken: "refresh-token",
		ExpiresAt:    time.Now().Add(-time.Hour),
	})

	if err := auth.StoreAPIKey(cfg.APIURL(), cfg.ActiveProfileName(), storedTestKey); err != nil {
		t.Fatalf("StoreAPIKey: %v", err)
	}

	refresher := &fakeRefresher{err: errors.New("refresh rejected")}

	cred, err := resolveCredentials(t.Context(), cfg, refresher.renew)
	if err != nil {
		t.Fatal("resolveCredentials returned nothing, want the stored API key")
	}

	if cred.IsSession || cred.Bearer != storedTestKey {
		t.Errorf("credential = %+v, want the stored API key %q", cred, storedTestKey)
	}

	if refresher.calls != 1 {
		t.Errorf("renewed %d times, want exactly one attempt", refresher.calls)
	}
}

func TestResolveCredentialsFailedRefreshWithNoFallback(t *testing.T) {
	cfg := authtest.Config(t)

	authtest.StoreSession(t, cfg, &auth.StoredSession{
		AccessToken:  "stale-token",
		RefreshToken: "refresh-token",
		ExpiresAt:    time.Now().Add(-time.Hour),
	})

	refresher := &fakeRefresher{err: errors.New("refresh rejected")}

	if cred, err := resolveCredentials(t.Context(), cfg, refresher.renew); err == nil {
		t.Errorf("resolveCredentials = %+v (no error), want no credential", cred)
	}
}

func TestResolveCredentialsSkipsRefreshWhenNotNeeded(t *testing.T) {
	tests := []struct {
		name       string
		session    *auth.StoredSession
		envKey     string
		flagKey    string
		wantSource auth.CredentialSource
		wantBearer string
	}{
		{
			name: "live session is used as is",
			session: &auth.StoredSession{
				AccessToken:  "live-token",
				RefreshToken: "refresh-token",
				ExpiresAt:    time.Now().Add(time.Hour),
			},
			wantSource: auth.SourceSession,
			wantBearer: "live-token",
		},
		{
			name: "environment outranks an expired session",
			session: &auth.StoredSession{
				AccessToken:  "stale-token",
				RefreshToken: "refresh-token",
				ExpiresAt:    time.Now().Add(-time.Hour),
			},
			envKey:     "mush_envkey00.envkeyvalue",
			wantSource: auth.SourceEnv,
			wantBearer: "mush_envkey00.envkeyvalue",
		},
		{
			name: "flag outranks an expired session",
			session: &auth.StoredSession{
				AccessToken:  "stale-token",
				RefreshToken: "refresh-token",
				ExpiresAt:    time.Now().Add(-time.Hour),
			},
			flagKey:    "mush_flagkey0.flagkeyvalue",
			wantSource: auth.SourceFlag,
			wantBearer: "mush_flagkey0.flagkeyvalue",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := authtest.Config(t)

			if tt.session != nil {
				authtest.StoreSession(t, cfg, tt.session)
			}

			if tt.envKey != "" {
				t.Setenv("MUSHER_API_KEY", tt.envKey)
			}

			if tt.flagKey != "" {
				cfg = config.LoadWithOverrides(config.Overrides{APIURL: cfg.APIURL(), APIKey: tt.flagKey})
			}

			refresher := &fakeRefresher{}

			cred, err := resolveCredentials(t.Context(), cfg, refresher.renew)
			if err != nil {
				t.Fatal("resolveCredentials found no credential")
			}

			if cred.Source != tt.wantSource || cred.Bearer != tt.wantBearer {
				t.Errorf("credential = %+v, want source %q bearer %q", cred, tt.wantSource, tt.wantBearer)
			}

			if refresher.calls != 0 {
				t.Errorf("renewed %d times, want none", refresher.calls)
			}
		})
	}
}

// TestResolveCredentialsIgnoresUnrenewableSession guards against a pointless
// round trip for a session the server can never renew.
func TestResolveCredentialsIgnoresUnrenewableSession(t *testing.T) {
	cfg := authtest.Config(t)

	authtest.StoreSession(t, cfg, &auth.StoredSession{
		AccessToken: "stale-token",
		ExpiresAt:   time.Now().Add(-time.Hour),
	})

	refresher := &fakeRefresher{}

	if cred, err := resolveCredentials(t.Context(), cfg, refresher.renew); err == nil {
		t.Errorf("resolveCredentials = %+v (no error), want no credential", cred)
	}

	if refresher.calls != 0 {
		t.Errorf("renewed %d times for a session with no refresh token", refresher.calls)
	}
}

func TestStoredSessionFrom(t *testing.T) {
	now := time.Date(2026, 8, 5, 12, 0, 0, 0, time.UTC)

	got := StoredSessionFrom(&client.Session{
		AccessToken:  "access",
		RefreshToken: "refresh",
		ExpiresIn:    900,
		SessionID:    "sess_1",
	}, now)

	if !got.ExpiresAt.Equal(now.Add(900 * time.Second)) {
		t.Errorf("ExpiresAt = %v, want %v", got.ExpiresAt, now.Add(900*time.Second))
	}

	if got.AccessToken != "access" || got.RefreshToken != "refresh" || got.SessionID != "sess_1" {
		t.Errorf("StoredSessionFrom = %+v, want the session's fields", got)
	}

	// A server that omits the lifetime leaves the expiry unknown, which
	// StoredSession.Expired treats as expired.
	unknown := StoredSessionFrom(&client.Session{AccessToken: "access"}, now)
	if !unknown.ExpiresAt.IsZero() || !unknown.Expired(now) {
		t.Errorf("session without expiresIn = %+v, want an unknown (expired) expiry", unknown)
	}
}

// TestARenewalThatFailsSaysWhy: only a sign-in that is over is fixed by signing
// in again.
func TestARenewalThatFailsSaysWhy(t *testing.T) {
	for cause, want := range map[error]int{
		oauth.ErrRefused:                 clierrors.ExitAuth,
		client.ErrUnauthenticated:        clierrors.ExitAuth,
		errors.New("connection refused"): clierrors.ExitNetwork,
	} {
		cfg := authtest.Config(t)
		authtest.StoreSession(t, cfg, &auth.StoredSession{RefreshToken: "refresh", ExpiresAt: time.Now().Add(-time.Hour)})

		_, err := resolveCredentials(t.Context(), cfg, (&fakeRefresher{err: cause}).renew)

		var cliErr *clierrors.CLIError
		if !clierrors.As(err, &cliErr) || cliErr.Code != want {
			t.Errorf("renewal failing with %v = %v, want exit code %d", cause, err, want)
		}
	}
}

// TestCommandsRenewASessionOnce: a refresh token is good once, so commands that
// find the session expired together must not each present it.
func TestCommandsRenewASessionOnce(t *testing.T) {
	cfg := authtest.Config(t)
	authtest.StoreSession(t, cfg, &auth.StoredSession{RefreshToken: "refresh", ExpiresAt: time.Now().Add(-time.Hour)})

	var renewals atomic.Int32

	renew := func(context.Context, *auth.StoredSession) (*auth.StoredSession, error) {
		renewals.Add(1)
		time.Sleep(20 * time.Millisecond)

		return &auth.StoredSession{AccessToken: "fresh", RefreshToken: "next", ExpiresAt: time.Now().Add(time.Hour)}, nil
	}

	var commands sync.WaitGroup

	for range 8 {
		commands.Go(func() {
			if token, err := liveSession(cfg, renew)(t.Context()); err != nil || token != "fresh" {
				t.Errorf("token = %q, %v, want the renewed one", token, err)
			}
		})
	}

	commands.Wait()

	if got := renewals.Load(); got != 1 {
		t.Errorf("renewed %d times, want once", got)
	}
}

// TestALongCommandRenewsMidway: the token is asked for again on each request.
// Every session here is due for renewal from the start, so no clock is raced.
func TestALongCommandRenewsMidway(t *testing.T) {
	cfg := authtest.Config(t)
	due := time.Now()
	authtest.StoreSession(t, cfg, &auth.StoredSession{AccessToken: "first", RefreshToken: "one", ExpiresAt: due})

	next := map[string]string{"one": "two", "two": "three"}
	bearer := liveSession(cfg, func(_ context.Context, stored *auth.StoredSession) (*auth.StoredSession, error) {
		return &auth.StoredSession{AccessToken: "after-" + stored.RefreshToken, RefreshToken: next[stored.RefreshToken], ExpiresAt: due}, nil
	})

	for _, want := range []string{"after-one", "after-two"} {
		if token, err := bearer(t.Context()); err != nil || token != want {
			t.Errorf("token = %q, %v, want %q", token, err, want)
		}
	}
}

// TestASessionThatIsBeingStoredIsWaitedFor: a store can answer that it holds nothing
// while another command replaces the session in it, as the macOS keychain does. That
// command holds the lock, so nobody is signed out before it is done.
func TestASessionThatIsBeingStoredIsWaitedFor(t *testing.T) {
	cfg := authtest.Config(t)
	unlock := auth.LockSession(t.Context(), cfg.APIURL(), cfg.ActiveProfileName())

	type answer struct {
		token string
		err   error
	}

	answers := make(chan answer, 1)

	go func() {
		token, err := liveSession(cfg, (&fakeRefresher{}).renew)(t.Context())
		answers <- answer{token, err}
	}()

	select {
	case early := <-answers:
		unlock()
		t.Fatalf("answered %q, %v while another command held the lock", early.token, early.err)
	case <-time.After(100 * time.Millisecond):
	}

	authtest.StoreSession(t, cfg, &auth.StoredSession{AccessToken: "fresh", RefreshToken: "next", ExpiresAt: time.Now().Add(time.Hour)})
	unlock()

	if got := <-answers; got.err != nil || got.token != "fresh" {
		t.Errorf("token = %q, %v, want the stored one", got.token, got.err)
	}
}
