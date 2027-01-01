package auth

import (
	"errors"
	"regexp"
	"strings"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/auth"
	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/cli/meta"
	"github.com/musher-dev/musher-cli/internal/cli/signin"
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

// loginFlags is the command line of `musher auth login`.
type loginFlags struct {
	apiKey     string
	noVerify   bool
	web        bool
	noBrowser  bool
	password   bool
	agentName  string
	agentTitle string
}

func newAuthLoginCmd() *cobra.Command {
	flags := &loginFlags{}

	cmd := &cobra.Command{
		Use:   "login",
		Short: "Authenticate with the Musher platform",
		Long: `Sign in to the Musher platform with your browser, an API key, or your password.

By default, musher opens the Musher console in your browser. You choose
an organization and a role there, and musher works as you within them. If
the browser cannot come back to this machine, as over SSH, open the link
that musher prints and paste the code it shows. You can see and end the
sign-in in the console, under Settings > Sign-in and security.

An agent that runs outside Musher signs in as itself with --agent, and says
what it does with --title. Someone in your organization approves it in the
browser, and its work then carries its own name. They can change the name
there. If they choose to have it act as them instead, musher does not keep
the sign-in and exits with an error.

With --api-key, musher stores an API key instead. Give - to type it, or to
read it from standard input. You can create or manage API keys in the
console, under Settings > MCP and API keys:
  https://console.musher.dev

Credentials are stored securely in your OS keyring (macOS Keychain,
Windows Credential Manager, or Linux Secret Service). Falls back
to a file-based store if the keyring is unavailable.

You can also set the MUSHER_API_KEY environment variable. Then musher auth
login checks and stores that key, unless you give --web or --password.`,
		Example: `  musher auth login
  musher auth login --no-browser
  musher auth login --agent "Balto" --title "Looks after the platform"
  musher auth login --api-key -
  musher auth login --api-key KEY --no-verify`,
		Args:        meta.NoArgs,
		Annotations: meta.Calls("create_session", "list_organizations", "list_organization_agents"),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return logIn(cmd, output.FromContext(cmd.Context()), flags)
		},
	}

	flags.register(cmd)

	return cmd
}

func (f *loginFlags) register(cmd *cobra.Command) {
	set := cmd.Flags()
	set.StringVar(&f.apiKey, "api-key", "", "Store this API key; - reads it from the terminal or standard input")
	set.BoolVar(&f.noVerify, "no-verify", false, "Store the key without contacting the API")
	set.BoolVar(&f.web, "web", false, "Sign in with your browser, even without a terminal")
	set.BoolVar(&f.noBrowser, signin.FlagNoBrowser, false, signin.UsageNoBrowser)
	set.BoolVar(&f.password, "password", false, "Sign in with your account email and password")

	set.StringVar(&f.agentName, flagAgent, "", "Sign in as the agent of this name instead of as a person")
	set.StringVar(&f.agentTitle, flagTitle, "", "What the agent does, in one line (with --agent)")
	meta.FlagsNeedOffering(set, meta.OfferingAgents, flagAgent, flagTitle)

	for _, browser := range []string{"web", signin.FlagNoBrowser, flagAgent} {
		for _, other := range []string{"password", "api-key", "no-verify"} {
			cmd.MarkFlagsMutuallyExclusive(browser, other)
		}
	}

	cmd.MarkFlagsMutuallyExclusive("password", "api-key")
	cmd.MarkFlagsMutuallyExclusive("password", "no-verify")
}

// logIn signs in the way that the flags, the environment and the terminal call for.
func logIn(cmd *cobra.Command, out *output.Writer, flags *loginFlags) error {
	stored := true

	agent, err := agentAsked(cmd.Flags(), flags.agentName, flags.agentTitle)
	if err != nil {
		return err
	}

	switch {
	case flags.password:
		err = signin.WithPassword(cmd.Context(), out)
	case flags.web || flags.noBrowser:
		_, err = signin.InBrowser(cmd.Context(), out, !flags.noBrowser, agent)
	case flags.apiKey != "" || flags.noVerify || env.Get(env.APIKey) != "":
		stored, err = runLogin(cmd, out, flags.apiKey, flags.noVerify)
	case !prompt.New(out).CanPrompt():
		err = nobodyToSignIn(agent != nil)
	default:
		_, err = signin.InBrowser(cmd.Context(), out, true, agent)
	}

	if err == nil && agent != nil {
		out.Info("Musher does not hear how the agent is yet. Run 'musher agent report' beside it")
	}

	if err != nil || !out.JSON {
		return err //nolint:wrapcheck // it says what failed
	}

	return kit.WriteJSONLine(out, signInStateOf(config.FromContext(cmd.Context()), stored))
}

// signInState is what login and logout leave behind, with --json.
type signInState struct {
	APIURL  string `json:"apiUrl"`
	Profile string `json:"profile"`
	// SignedIn is whether the next command has a credential.
	SignedIn bool `json:"signedIn"`
	// Stored is whether this machine holds it. A key can also come from
	// MUSHER_API_KEY.
	Stored bool `json:"stored"`
}

func signInStateOf(cfg *config.Config, stored bool) signInState {
	return signInState{
		APIURL:   cfg.APIURL(),
		Profile:  cfg.ActiveProfileName(),
		SignedIn: stored || env.Get(env.APIKey) != "",
		Stored:   stored,
	}
}

// nobodyToSignIn refuses to open a browser from a script, where it would wait
// for somebody who is not there.
func nobodyToSignIn(asAgent bool) *clierrors.CLIError {
	hint := "Set MUSHER_API_KEY, or run 'musher auth login --web' if someone can open a link in a browser on this machine"
	if asAgent {
		hint = "Add --web if someone can open a link in a browser on this machine"
	}

	return &clierrors.CLIError{
		Message: "Cannot sign in without an interactive terminal",
		Hint:    hint,
		Code:    clierrors.ExitUsage,
	}
}

// runLogin checks and stores an API key, and reports whether it was stored.
func runLogin(cmd *cobra.Command, out *output.Writer, apiKeyFlag string, noVerify bool) (stored bool, err error) {
	apiKey, fromEnv, err := resolveLoginKey(out, apiKeyFlag)
	if err != nil {
		return false, err
	}

	// Cheap local check before spending a round trip on an obvious typo.
	if !apiKeyPattern.MatchString(apiKey) {
		return false, &clierrors.CLIError{
			Message:   "That does not look like a Musher API key",
			Hint:      "Keys look like mush_XXXXXXXX.<43 characters>. Create one " + whereKeysAre(config.FromContext(cmd.Context())),
			Code:      clierrors.ExitAuth,
			ErrorCode: "ERR-AUTH-002",
		}
	}

	cfg := config.FromContext(cmd.Context())

	if !noVerify {
		if err := verifyAndReport(cmd, out, cfg, apiKey); err != nil {
			return false, err
		}
	}

	if isTypedKey(apiKeyFlag) {
		out.Warning("That key is now in your shell's history.")
		out.Muted("  Next time, set MUSHER_API_KEY, or give --api-key - and type the key when asked.")
	}

	return storeLoginKey(out, cfg, apiKey, fromEnv), nil
}

// isTypedKey reports whether --api-key held the key itself, which a shell keeps
// in its history, rather than - or nothing.
func isTypedKey(apiKeyFlag string) bool {
	trimmed := strings.TrimSpace(apiKeyFlag)

	return trimmed != "" && trimmed != "-"
}

// whereKeysAre says where a person makes a key, and gives the page's address
// when the Console that belongs to the API in use has a known one.
func whereKeysAre(cfg *config.Config) string {
	where := "in the Console, under Settings > MCP and API keys"

	if page := cfg.ConsoleURL("/settings/user/mcp-and-api-keys"); page != "" {
		where += ": " + page
	}

	return where
}

func resolveLoginKey(out *output.Writer, apiKeyFlag string) (key string, fromEnv bool, err error) {
	trimmed := strings.TrimSpace(apiKeyFlag)
	if isTypedKey(apiKeyFlag) {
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
		// through AuthFailed, whose hints are for a request that got no answer.
		if errors.Is(err, client.ErrUnauthenticated) {
			return &clierrors.CLIError{
				Message:   "The API key was rejected",
				Hint:      "Check the key, or create a new one " + whereKeysAre(cfg),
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
// the home directory, and the environment already supplies it on every run. It
// reports whether the key was stored.
func storeLoginKey(out *output.Writer, cfg *config.Config, apiKey string, fromEnv bool) bool {
	if fromEnv && env.Get(env.CI) != "" {
		out.Info("Using MUSHER_API_KEY from the environment; not persisting it.")

		return false
	}

	if err := auth.StoreAPIKey(cfg.APIURL(), cfg.ActiveProfileName(), apiKey); err != nil {
		out.Warning("Could not store API key: %v", err)
		out.Info("Set MUSHER_API_KEY environment variable instead")

		return false
	}

	// A cached organization belongs to whoever was signed in before.
	if err := config.ClearCachedContext(cfg.APIURL(), cfg.ActiveProfileName()); err != nil {
		out.Debug("could not clear the cached deployment context: %v", err)
	}

	return true
}
