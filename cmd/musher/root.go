package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/buildinfo"
	"github.com/musher-dev/musher-cli/internal/config"
	"github.com/musher-dev/musher-cli/internal/env"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/validate"
)

func init() {
	cobra.EnableCommandSorting = false
}

func defaultOutput() *output.Writer {
	return output.Default()
}

// Help group IDs, from contracts/cli/vocabulary.json.
const (
	groupProject      = "project"
	groupRun          = "run"
	groupConfigure    = "configure"
	groupDiscover     = "discover"
	groupOrganization = "organization"
	groupMachine      = "machine"
	groupAgents       = "agents"
)

// Command names referenced in multiple locations.
const (
	cmdNameUpdate   = "update"
	cmdNameValidate = "validate"
)

func newRootCmd() *cobra.Command {
	return newRootCmdWithOutput(defaultOutput())
}

func newRootCmdWithOutput(out *output.Writer) *cobra.Command {
	var (
		flags     rootFlags
		apiURL    string
		apiKey    string
		launchTUI bool
	)

	rootCmd := &cobra.Command{
		Use:   "musher",
		Short: "Deploy containers to the Musher platform",
		Long: `Deploy and manage containerized applications on the Musher platform.

Run 'musher auth login' to get started. Run 'musher' on its own in a
terminal to open the interactive UI.`,
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          groupArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !launchTUI {
				return cmd.Help()
			}

			return runRootTUI(cmd, out)
		},
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			warnIfRoot(cmd, out)

			overrides, err := buildConfigOverrides(cmd, apiURL, apiKey)
			if err != nil {
				return err
			}

			state, err := configureRootRuntime(cmd, out, &flags)
			if err != nil {
				return err
			}

			launchTUI = state.launchTUI

			// Runner mode reads only the guest's environment, and a server for
			// an agent only its flags: no config file, no profile, no keyring,
			// and no update check.
			if isRunnerMode(cmd) || isAgentServer(cmd) {
				return nil
			}

			// Load config once and store in context for all subcommands.
			cfg := config.LoadWithOverrides(overrides)
			cmd.SetContext(config.WithContext(cmd.Context(), cfg))

			// Checking documents and looking at a worklist are local work, and
			// nobody watches the health reporter, so they look for no update
			// either.
			if !isRootCommand(cmd, cmdNameValidate) && !isUnder(cmd, cmdNameWork) && !isAgentReporter(cmd) {
				maybeStartAgent(buildinfo.Version)
			}

			return nil
		},
		PersistentPostRunE: func(cmd *cobra.Command, _ []string) error {
			if shouldShowUpdateNotice(cmd) {
				renderUpdateNotice(output.FromContext(cmd.Context()), buildinfo.Version)
			}

			return nil
		},
	}

	rootCmd.SetHelpTemplate(rootCmd.HelpTemplate() + "\nDocs: https://docs.musher.dev/\n")

	rootCmd.PersistentFlags().BoolVar(&flags.jsonOutput, "json", false, "Output in JSON format")
	rootCmd.PersistentFlags().BoolVar(&flags.quiet, "quiet", false, "Minimal output (for CI)")
	rootCmd.PersistentFlags().BoolVar(&flags.noColor, "no-color", false, "Disable colored output")
	rootCmd.PersistentFlags().BoolVar(&flags.noInput, "no-input", false, "Disable interactive prompts")
	rootCmd.PersistentFlags().BoolVar(&flags.noTUI, "no-tui", false, "Print help instead of opening the interactive UI (or set MUSHER_NO_TUI)")
	rootCmd.PersistentFlags().StringVar(&flags.logLevel, "log-level", "", "Log level: error, warn, info, debug")
	rootCmd.PersistentFlags().StringVar(&flags.logFormat, "log-format", "", "Log format: json, text")
	rootCmd.PersistentFlags().StringVar(&flags.logFile, "log-file", "", "Optional structured log file path")
	rootCmd.PersistentFlags().StringVar(&flags.logStderr, "log-stderr", "", "Structured logging to stderr: auto, on, off")
	rootCmd.PersistentFlags().StringVar(&apiURL, "api-url", "", "Override Musher API URL for this command")
	rootCmd.PersistentFlags().StringVar(&apiKey, "api-key", "", "API key override (prefer MUSHER_API_KEY env var)")
	rootCmd.PersistentFlags().String("org", "", "Organization to act in, by name, handle or ID (or set MUSHER_ORG)")
	rootCmd.PersistentFlags().String("profile", "", "Configuration profile (or set MUSHER_PROFILE)")

	_ = rootCmd.PersistentFlags().MarkHidden("log-level")  //nolint:errcheck // MarkHidden cannot fail for registered flags
	_ = rootCmd.PersistentFlags().MarkHidden("log-format") //nolint:errcheck // MarkHidden cannot fail for registered flags
	_ = rootCmd.PersistentFlags().MarkHidden("log-file")   //nolint:errcheck // MarkHidden cannot fail for registered flags
	_ = rootCmd.PersistentFlags().MarkHidden("log-stderr") //nolint:errcheck // MarkHidden cannot fail for registered flags

	rootCmd.SuggestionsMinimumDistance = 2
	rootCmd.SetFlagErrorFunc(func(cmd *cobra.Command, err error) error {
		// `musher list --limit 5`: the unknown command is the mistake, and its
		// flag only the first thing to fail.
		if cmd.HasSubCommands() && cmd.Flags().NArg() > 0 {
			return groupArgs(cmd, cmd.Flags().Args())
		}

		return &clierrors.CLIError{
			Message: err.Error(),
			Hint:    fmt.Sprintf("Run '%s --help' for available flags", cmd.CommandPath()),
			Code:    clierrors.ExitUsage,
		}
	})

	registerRootCommands(rootCmd)

	return rootCmd
}

// isRootCommand reports whether cmd is `musher <name>`. A noun has verbs of the
// same names, such as `musher deployment update`.
func isRootCommand(cmd *cobra.Command, name string) bool {
	return cmd.HasParent() && !cmd.Parent().HasParent() && cmd.Name() == name
}

func warnIfRoot(cmd *cobra.Command, out *output.Writer) {
	if os.Geteuid() == 0 && !isRootCommand(cmd, cmdNameUpdate) {
		out.Warning("Running as root is not recommended. Files created will be owned by root.")

		if env.Get(env.SudoUser) != "" {
			out.Warning("Credentials from 'musher auth login' are stored per-user and won't be accessible under sudo.")
		}
	}
}

// buildConfigOverrides validates the --api-url/--api-key/--profile/--org flags and
// packages them as explicit config overrides.
//
// These used to be applied by mutating the process environment via os.Setenv,
// which leaked into any goroutine that read the environment concurrently and
// made the flags untestable without t.Setenv. Passing them through the config
// loader keeps the precedence explicit and the API key out of viper (and so out
// of anything Config.Set would persist to disk).
func buildConfigOverrides(cmd *cobra.Command, apiURL, apiKey string) (config.Overrides, error) {
	overrides := config.Overrides{APIKey: strings.TrimSpace(apiKey)}

	if profileFlag, err := cmd.Flags().GetString("profile"); err == nil {
		overrides.Profile = config.ResolveProfile(profileFlag)
	}

	if organization, err := cmd.Flags().GetString("org"); err == nil {
		overrides.Organization = strings.TrimSpace(organization)
	}

	if trimmed := strings.TrimSpace(apiURL); trimmed != "" {
		validatedURL, err := validateAPIURL(trimmed)
		if err != nil {
			return config.Overrides{}, &clierrors.CLIError{
				Message: fmt.Sprintf("Invalid API URL: %v", err),
				Hint:    "Use --api-url with a valid absolute URL, e.g. https://api.musher.dev",
				Code:    clierrors.ExitUsage,
			}
		}

		overrides.APIURL = validatedURL
	}

	return overrides, nil
}

func registerRootCommands(rootCmd *cobra.Command) {
	rootCmd.AddGroup(
		&cobra.Group{ID: groupProject, Title: "Project:"},
		&cobra.Group{ID: groupRun, Title: "Run:"},
		&cobra.Group{ID: groupConfigure, Title: "Configure:"},
		&cobra.Group{ID: groupDiscover, Title: "Discover:"},
		&cobra.Group{ID: groupOrganization, Title: "Organization:"},
		&cobra.Group{ID: groupMachine, Title: "This machine:"},
		&cobra.Group{ID: groupAgents, Title: "For agents:"},
	)

	addToGroup(rootCmd, groupProject, newInitCmd(), newValidateCmd(), newBuildCmd(), newDeployCmd())
	addToGroup(rootCmd, groupRun, newDeploymentCmd(), newDeploymentStatusCmd(), newDeploymentLogsCmd(), newReplicaCmd(), newAgentCmd())
	addToGroup(rootCmd, groupConfigure, newEnvironmentCmd(), newVariableCmd(),
		newCustomDomainCmd(), newEndpointCmd(), newVolumeCmd(), newSharedVolumeCmd(), newRegistryCredentialCmd())
	addToGroup(rootCmd, groupDiscover, newListingCmd(), newBlueprintCmd(), newComponentCmd())
	addToGroup(rootCmd, groupOrganization, newDeskCmd())
	addToGroup(rootCmd, groupMachine, newWorkCmd(),
		newAuthCmd(), newConfigCmd(), newDoctorCmd(), newUpdateCmd(), newVersionCmd(), newCompletionCmd())
	addToGroup(rootCmd, groupAgents, newMCPCmd())

	// Runner mode, hidden: the host agent runs it inside an isolation guest.
	rootCmd.AddCommand(newRunnerCmd())
}

func addToGroup(rootCmd *cobra.Command, group string, commands ...*cobra.Command) {
	for _, cmd := range commands {
		cmd.GroupID = group
		rootCmd.AddCommand(cmd)
	}
}

func validateAPIURL(raw string) (string, error) {
	validatedURL, err := validate.APIURL(raw)
	if err != nil {
		return "", clierrors.Wrap(clierrors.ExitConfig, "Invalid API URL", err)
	}

	return validatedURL, nil
}

// movedCommands names the new form of commands that were renamed. They are not
// aliases: the old name fails, and says what to type.
var movedCommands = map[string]string{
	"musher list":                  "musher deployment list",
	"musher ls":                    "musher deployment list",
	"musher config profile active": "musher config profile get",
}

// groupArgs is the argument validator of a command that only holds others: any
// argument is a subcommand it does not have.
func groupArgs(cmd *cobra.Command, args []string) error {
	if len(args) == 0 {
		return nil
	}

	hint := fmt.Sprintf("Run '%s --help' for its commands", cmd.CommandPath())
	if moved, ok := movedCommands[cmd.CommandPath()+" "+args[0]]; ok {
		hint = fmt.Sprintf("Use '%s'", moved)
	}

	return &clierrors.CLIError{
		Message: fmt.Sprintf("Unknown command '%s' for '%s'", args[0], cmd.CommandPath()),
		Hint:    hint,
		Code:    clierrors.ExitUsage,
	}
}
