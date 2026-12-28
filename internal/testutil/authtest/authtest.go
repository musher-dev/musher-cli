// Package authtest gives a test a place of its own for sign-ins and keys. It is not in
// testutil because the tests of auth import that.
package authtest

import (
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/auth"
	"github.com/musher-dev/musher-cli/internal/config"
)

// Config isolates credential storage and returns a Config pointed at
// a host no other test has stored credentials for. The keyring service name
// derives from the host, and unlike the file store it is not redirected by the
// MUSHER_* path overrides.
func Config(t *testing.T) *config.Config {
	t.Helper()

	dir := t.TempDir()
	t.Setenv("MUSHER_DATA_HOME", dir)
	t.Setenv("MUSHER_STATE_HOME", dir)
	t.Setenv("MUSHER_CONFIG_HOME", dir)
	t.Setenv("MUSHER_API_KEY", "")

	apiURL := "https://" + strings.ToLower(strings.ReplaceAll(t.Name(), "/", "-")) + ".example.com"

	t.Cleanup(func() {
		_ = auth.DeleteSession(apiURL, config.DefaultProfile) //nolint:errcheck // the test may have stored none
		_ = auth.DeleteAPIKey(apiURL, config.DefaultProfile)  //nolint:errcheck // the test may have stored none
	})

	return config.LoadWithOverrides(config.Overrides{APIURL: apiURL})
}

// StoreSession stores a sign-in for the profile of cfg.
func StoreSession(t *testing.T, cfg *config.Config, session *auth.StoredSession) {
	t.Helper()

	if err := auth.StoreSession(cfg.APIURL(), cfg.ActiveProfileName(), session); err != nil {
		t.Fatalf("StoreSession: %v", err)
	}
}
