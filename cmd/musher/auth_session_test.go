package main

import (
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/auth"
	"github.com/musher-dev/musher-cli/internal/config"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/testutil/authtest"
)

const storedTestKey = "mush_stored12.storedkeyvalue"

// TestRunPasswordLoginRefusesWithoutATerminal is the CI rule: never prompt, and say
// what to use instead.
func TestRunPasswordLoginRefusesWithoutATerminal(t *testing.T) {
	cfg := authtest.Config(t)

	out, _, _ := newTestWriter()
	out.NoInput = true

	cmd := &cobra.Command{Use: "login"}
	cmd.SetContext(config.WithContext(t.Context(), cfg))

	err := runPasswordLogin(cmd, out)
	if err == nil {
		t.Fatal("runPasswordLogin under --no-input = nil, want a refusal")
	}

	var cliErr *clierrors.CLIError
	if !clierrors.As(err, &cliErr) {
		t.Fatalf("error = %T (%v), want a *clierrors.CLIError", err, err)
	}

	if cliErr.Code != clierrors.ExitAuth {
		t.Errorf("exit code = %d, want %d", cliErr.Code, clierrors.ExitAuth)
	}

	if !strings.Contains(cliErr.Hint, "MUSHER_API_KEY") {
		t.Errorf("hint = %q, want it to point at MUSHER_API_KEY", cliErr.Hint)
	}

	// Nothing may be stored when the prompt is refused.
	if _, ok := auth.GetSession(cfg.APIURL(), cfg.ActiveProfileName()); ok {
		t.Error("a session was stored despite the refusal")
	}
}

// TestLoginWithNobodyThereDoesNotWait: a script gets an error at once, not a
// browser that nobody answers.
func TestLoginWithNobodyThereDoesNotWait(t *testing.T) {
	t.Setenv("MUSHER_API_KEY", "")

	_, _, err := executeCmd(t, "--no-input", "auth", "login")

	var cliErr *clierrors.CLIError
	if !clierrors.As(err, &cliErr) || cliErr.Code != clierrors.ExitUsage || !strings.Contains(cliErr.Hint, "MUSHER_API_KEY") {
		t.Errorf("login with nobody there = %v, want a usage error that names MUSHER_API_KEY", err)
	}
}

func TestLoginCommandRejectsWebWithAPIKey(t *testing.T) {
	t.Setenv("MUSHER_API_KEY", "")

	_, _, err := executeCmd(t, "auth", "login", "--web", "--api-key", wellFormedKey)
	if err == nil {
		t.Fatal("--web with --api-key = nil, want a usage error")
	}
}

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

	out, _, _ := newTestWriter()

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
