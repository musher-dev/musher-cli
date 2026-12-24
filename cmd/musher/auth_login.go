package main

import (
	"errors"
	"regexp"
	"strings"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/auth"
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/config"
	"github.com/musher-dev/musher-cli/internal/env"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/prompt"
)

// apiKeyPattern matches the platform's API key format: mush_{8 base62}.{43 base62}.
// See contexts/api_key/domain/token.py. The OpenAPI description documents a
// live/test segment that the implementation does not produce.
var apiKeyPattern = regexp.MustCompile(`^mush_[0-9A-Za-z]{8}\.[0-9A-Za-z]{43}$`)

func newAuthLoginCmd() *cobra.Command {
	var (
		apiKeyFlag string
		noVerify   bool
		web        bool
		noBrowser  bool
		password   bool
	)

	cmd := &cobra.Command{
		Use:   "login",
		Short: "Authenticate with the Musher platform",
		Long: `Sign in to the Musher platform with your browser, an API key, or your password.

By default, musher opens the Musher console in your browser. You choose
an organization and a role there, and musher works as you within them. If
the browser cannot come back to this machine, as over SSH, open the link
that musher prints and paste the code it shows. You can see and end the
connection in the console, under Connected agents.

With --api-key, musher stores an API key instead. Give - to type it, or to
read it from standard input. You can create or manage API keys in the
console, under Settings > API keys:
  https://console.musher.dev

Credentials are stored securely in your OS keyring (macOS Keychain,
Windows Credential Manager, or Linux Secret Service). Falls back
to a file-based store if the keyring is unavailable.

You can also set the MUSHER_API_KEY environment variable. Then musher auth
login checks and stores that key, unless you give --web or --password.`,
		Example: `  musher auth login
  musher auth login --no-browser
  musher auth login --api-key -
  musher auth login --api-key KEY --no-verify`,
		Args:        noArgs,
		Annotations: calls("create_session", "list_organizations"),
		RunE: func(cmd *cobra.Command, _ []string) error {
			out := output.FromContext(cmd.Context())

			switch {
			case password:
				return runPasswordLogin(cmd, out)
			case web || noBrowser:
				return runBrowserLogin(cmd, out, !noBrowser)
			case apiKeyFlag != "" || noVerify || env.Get(env.APIKey) != "":
				return runLogin(cmd, out, apiKeyFlag, noVerify)
			case !prompt.New(out).CanPrompt():
				return nobodyToSignIn()
			default:
				return runBrowserLogin(cmd, out, true)
			}
		},
	}

	cmd.Flags().StringVar(&apiKeyFlag, "api-key", "", "Store this API key; - reads it from the terminal or standard input")
	cmd.Flags().BoolVar(&noVerify, "no-verify", false, "Store the key without contacting the API")
	cmd.Flags().BoolVar(&web, "web", false, "Sign in with your browser, even without a terminal")
	cmd.Flags().BoolVar(&noBrowser, "no-browser", false, "Print the sign-in link instead of opening a browser")
	cmd.Flags().BoolVar(&password, "password", false, "Sign in with your account email and password")

	for _, browser := range []string{"web", "no-browser"} {
		for _, other := range []string{"password", "api-key", "no-verify"} {
			cmd.MarkFlagsMutuallyExclusive(browser, other)
		}
	}

	cmd.MarkFlagsMutuallyExclusive("password", "api-key")
	cmd.MarkFlagsMutuallyExclusive("password", "no-verify")

	return cmd
}

// nobodyToSignIn refuses to open a browser from a script, where it would wait
// for somebody who is not there.
func nobodyToSignIn() *clierrors.CLIError {
	return &clierrors.CLIError{
		Message: "Cannot sign in without an interactive terminal",
		Hint:    "Set MUSHER_API_KEY, or run 'musher auth login --web' if someone can open a link in a browser on this machine",
		Code:    clierrors.ExitUsage,
	}
}

func runLogin(cmd *cobra.Command, out *output.Writer, apiKeyFlag string, noVerify bool) error {
	apiKey, fromEnv, err := resolveLoginKey(out, apiKeyFlag)
	if err != nil {
		return err
	}

	// Cheap local check before spending a round trip on an obvious typo.
	if !apiKeyPattern.MatchString(apiKey) {
		return &clierrors.CLIError{
			Message:   "That does not look like a Musher API key",
			Hint:      "Keys look like mush_XXXXXXXX.<43 characters>. Create one in the console (https://console.musher.dev) under Settings > API keys",
			Code:      clierrors.ExitAuth,
			ErrorCode: "ERR-AUTH-002",
		}
	}

	cfg := config.FromContext(cmd.Context())

	if !noVerify {
		if err := verifyAndReport(cmd, out, cfg, apiKey); err != nil {
			return err
		}
	}

	storeLoginKey(out, cfg, apiKey, fromEnv)

	return nil
}

func resolveLoginKey(out *output.Writer, apiKeyFlag string) (key string, fromEnv bool, err error) {
	trimmed := strings.TrimSpace(apiKeyFlag)
	if trimmed != "" && trimmed != "-" {
		return trimmed, false, nil
	}

	if fromEnvironment := strings.TrimSpace(env.Get(env.APIKey)); trimmed == "" && fromEnvironment != "" {
		return fromEnvironment, true, nil
	}

	asked := prompt.New(out)

	var entered string

	switch {
	case asked.CanPrompt():
		entered, err = asked.APIKey()
	case trimmed == "-":
		entered, err = asked.Line()
	default:
		return "", false, clierrors.CannotPrompt("MUSHER_API_KEY")
	}

	if err != nil {
		return "", false, clierrors.Wrap(clierrors.ExitGeneral, "Failed to read API key", err)
	}

	entered = strings.TrimSpace(entered)
	if entered == "" {
		return "", false, clierrors.APIKeyEmpty()
	}

	return entered, false, nil
}

func verifyAndReport(cmd *cobra.Command, out *output.Writer, cfg *config.Config, apiKey string) error {
	spin := out.Spinner("Validating credentials")
	spin.Start()

	httpClient, err := client.NewInstrumentedHTTPClient(cfg.CACertFile())
	if err != nil {
		spin.Stop()

		return clierrors.ConfigFailed("initialize HTTP client", err)
	}

	c := client.NewWithHTTPClient(cfg.APIURL(), apiKey, httpClient)

	orgs, err := c.ListOrganizations(cmd.Context())
	if err != nil {
		// A 403 means the key authenticated but lacks organizations:read. The key
		// is good; only the org lookup failed. Storing it and warning beats
		// rejecting a working credential.
		if errors.Is(err, client.ErrForbidden) {
			spin.StopWithWarning("Key is valid, but cannot read organizations")
			out.Info("The key lacks the 'organizations:read' permission.")
			out.Muted("  Set the organization explicitly with --org or MUSHER_ORG.")

			return nil
		}

		// Stop without a message: the CLIError below carries the failure text, and
		// printing it here too would duplicate it in the terminal.
		spin.Stop()

		// A rejected credential is not a transport problem, so it must not go
		// through AuthFailed's heuristics — those inspect the error string and
		// would offer a clock-skew hint for the word "expired".
		if errors.Is(err, client.ErrUnauthenticated) {
			return &clierrors.CLIError{
				Message:   "The API key was rejected",
				Hint:      "Check the key, or create a new one in the console (https://console.musher.dev) under Settings > API keys",
				Cause:     err,
				Code:      clierrors.ExitAuth,
				ErrorCode: "ERR-AUTH-001",
			}
		}

		return clierrors.AuthFailed(err)
	}

	spin.StopWithSuccess("Authenticated")

	if len(orgs) > 0 {
		out.Muted("  Organization: %s", orgs[0].Name)

		if orgs[0].Handle != "" {
			out.Muted("  Handle:       %s", orgs[0].Handle)
		}
	}

	return nil
}

// storeLoginKey persists the credential, except in CI where the key came from the
// environment. Writing it to disk there would leak it into any runner that caches
// the home directory, and the environment already supplies it on every run.
func storeLoginKey(out *output.Writer, cfg *config.Config, apiKey string, fromEnv bool) {
	if fromEnv && env.Get(env.CI) != "" {
		out.Info("Using MUSHER_API_KEY from the environment; not persisting it.")

		return
	}

	if err := auth.StoreAPIKey(cfg.APIURL(), cfg.ActiveProfileName(), apiKey); err != nil {
		out.Warning("Could not store API key: %v", err)
		out.Info("Set MUSHER_API_KEY environment variable instead")

		return
	}

	// A cached organization belongs to whoever was signed in before.
	if err := config.ClearCachedContext(cfg.APIURL(), cfg.ActiveProfileName()); err != nil {
		out.Debug("could not clear the cached deployment context: %v", err)
	}
}
