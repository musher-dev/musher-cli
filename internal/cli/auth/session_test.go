package auth

import (
	"strings"
	"testing"
	"time"

	"github.com/musher-dev/musher-cli/internal/auth"
	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	"github.com/musher-dev/musher-cli/internal/testutil/authtest"
)

const storedTestKey = "mush_stored12.storedkeyvalue"

// TestRunLogoutClearsBothCredentials proves logout does not leave one half of a
// dual credential behind.
func TestRunLogoutClearsBothCredentials(t *testing.T) {
	cfg := authtest.Config(t)

	authtest.StoreSession(t, cfg, &auth.StoredSession{
		AccessToken: "live-token",
		ExpiresAt:   time.Now().Add(time.Hour),
	})

	if err := auth.StoreAPIKey(cfg.APIURL(), cfg.ActiveProfileName(), storedTestKey); err != nil {
		t.Fatalf("StoreAPIKey: %v", err)
	}

	out, _, _ := clitest.Writer(false, false)

	if err := runLogout(t.Context(), out, cfg); err != nil {
		t.Fatalf("runLogout: %v", err)
	}

	if _, ok := auth.GetSession(cfg.APIURL(), cfg.ActiveProfileName()); ok {
		t.Error("the session survived logout")
	}

	if _, key := auth.GetCredentials(cfg.APIURL(), cfg.ActiveProfileName()); key != "" {
		t.Errorf("the API key survived logout: %q", key)
	}
}

func TestStoredSessionStatus(t *testing.T) {
	cfg := authtest.Config(t)

	if got := storedSessionStatus(cfg, auth.SourceEnv); got != nil {
		t.Errorf("storedSessionStatus for an API key = %+v, want nil", got)
	}

	if got := storedSessionStatus(cfg, auth.SourceSession); got != nil {
		t.Errorf("storedSessionStatus with nothing stored = %+v, want nil", got)
	}

	expiry := time.Now().Add(-time.Hour)
	authtest.StoreSession(t, cfg, &auth.StoredSession{
		AccessToken:  "stale-token",
		RefreshToken: "refresh-token",
		ExpiresAt:    expiry,
		SessionID:    "sess_1",
	})

	got := storedSessionStatus(cfg, auth.SourceSession)
	if got == nil {
		t.Fatal("storedSessionStatus = nil, want the stored session")
	}

	if !got.Expired || !got.Renewable || got.ID != "sess_1" {
		t.Errorf("session status = %+v, want an expired, renewable session", got)
	}

	if got.ExpiresAt != expiry.UTC().Format(time.RFC3339) {
		t.Errorf("ExpiresAt = %q, want %q", got.ExpiresAt, expiry.UTC().Format(time.RFC3339))
	}

	if !strings.Contains(describeSession(got), "expired") {
		t.Errorf("describeSession = %q, want it to say the session is expired", describeSession(got))
	}

	if describeSession(&authStatusSession{}) != "active" {
		t.Errorf("describeSession for a live session = %q, want %q", describeSession(&authStatusSession{}), "active")
	}
}
