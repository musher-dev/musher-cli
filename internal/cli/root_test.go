package cli

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/config"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

func newOverridesCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "test"}
	cmd.Flags().String("profile", "", "Configuration profile")

	return cmd
}

func TestBuildConfigOverridesEmpty(t *testing.T) {
	got, err := buildConfigOverrides(newOverridesCmd(), "", "")
	if err != nil {
		t.Fatalf("buildConfigOverrides() error = %v", err)
	}

	if got.APIURL != "" {
		t.Errorf("APIURL = %q, want empty", got.APIURL)
	}

	if got.APIKey != "" {
		t.Errorf("APIKey = %q, want empty", got.APIKey)
	}
}

func TestBuildConfigOverridesAPIURL(t *testing.T) {
	got, err := buildConfigOverrides(newOverridesCmd(), "https://custom.example.com", "")
	if err != nil {
		t.Fatalf("buildConfigOverrides() error = %v", err)
	}

	if !strings.Contains(got.APIURL, "custom.example.com") {
		t.Errorf("APIURL = %q, want it to carry the flag value", got.APIURL)
	}
}

func TestBuildConfigOverridesInvalidURL(t *testing.T) {
	_, err := buildConfigOverrides(newOverridesCmd(), "not-a-valid-url", "")
	if err == nil {
		t.Fatal("expected error for invalid URL")
	}

	var cliErr *clierrors.CLIError
	if !clierrors.As(err, &cliErr) {
		t.Fatalf("error is not CLIError: %T", err)
	}

	if cliErr.Code != clierrors.ExitUsage {
		t.Errorf("code = %d, want %d", cliErr.Code, clierrors.ExitUsage)
	}
}

func TestBuildConfigOverridesAPIKey(t *testing.T) {
	got, err := buildConfigOverrides(newOverridesCmd(), "", "new-key")
	if err != nil {
		t.Fatalf("buildConfigOverrides() error = %v", err)
	}

	if got.APIKey != "new-key" {
		t.Errorf("APIKey = %q, want %q", got.APIKey, "new-key")
	}
}

func TestBuildConfigOverridesWhitespaceOnly(t *testing.T) {
	got, err := buildConfigOverrides(newOverridesCmd(), "   ", "   ")
	if err != nil {
		t.Fatalf("buildConfigOverrides() error = %v", err)
	}

	if got.APIURL != "" {
		t.Errorf("APIURL = %q, want empty for whitespace-only flag", got.APIURL)
	}

	if got.APIKey != "" {
		t.Errorf("APIKey = %q, want empty for whitespace-only flag", got.APIKey)
	}
}

// TestBuildConfigOverridesProfile is the regression guard for --profile being
// parsed but ignored: the flag must reach config.Overrides.
func TestBuildConfigOverridesProfile(t *testing.T) {
	cmd := newOverridesCmd()
	if err := cmd.Flags().Set("profile", "staging"); err != nil {
		t.Fatalf("set --profile: %v", err)
	}

	got, err := buildConfigOverrides(cmd, "", "")
	if err != nil {
		t.Fatalf("buildConfigOverrides() error = %v", err)
	}

	if got.Profile != "staging" {
		t.Errorf("Profile = %q, want %q", got.Profile, "staging")
	}
}

func TestBuildConfigOverridesProfileDefaultsWhenUnset(t *testing.T) {
	t.Setenv(config.ProfileEnvVar, "")

	got, err := buildConfigOverrides(newOverridesCmd(), "", "")
	if err != nil {
		t.Fatalf("buildConfigOverrides() error = %v", err)
	}

	if got.Profile != config.DefaultProfile {
		t.Errorf("Profile = %q, want %q", got.Profile, config.DefaultProfile)
	}
}

func TestValidateAPIURLValid(t *testing.T) {
	got, err := validateAPIURL("https://api.musher.dev")
	if err != nil {
		t.Fatalf("validateAPIURL() error = %v", err)
	}

	if got == "" {
		t.Error("expected non-empty URL")
	}
}

func TestValidateAPIURLInvalid(t *testing.T) {
	_, err := validateAPIURL("not-a-url")
	if err != nil {
		return
	}

	t.Error("expected error for invalid URL")
}
