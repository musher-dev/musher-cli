// Package cli is the root command: its flags, what runs before and after every command,
// and how a failure becomes a message and an exit code. It knows no command. A program,
// such as cmd/musher, gives it them.
package cli

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/buildinfo"
	"github.com/musher-dev/musher-cli/internal/cli/meta"
	"github.com/musher-dev/musher-cli/internal/config"
	"github.com/musher-dev/musher-cli/internal/env"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/validate"
)

func init() {
	cobra.EnableCommandSorting = false
}

// Program is what one build of the CLI is made of. The root command knows no command:
// a program gives it them.
type Program struct {
	// Long is what its help begins with. Without one it is the full edition's.
	Long   string
	Groups []Group
	// Hidden are the commands that no help lists.
	Hidden []*cobra.Command
	// Lacks are the commands of the full edition that this one has not, by what is typed
	// after musher. The command above each is one that this edition has. Each fails
	// and says so, or it would read as a typing error.
	Lacks []string
	// Updates looks for a new version of the program. Without it nothing does.
	Updates Updates
	// Home is what the program opens when it is run on its own. Without one it prints help.
	Home Home
}

// Group is a heading of the help, and the commands under it.
type Group struct {
	ID       string
	Title    string
	Commands []*cobra.Command
}

// Updates runs beside every command that leaves room for it (meta.Lifecycle).
type Updates interface {
	// Look starts looking for a new version, and does not wait for the answer.
	Look()
	// Tell says that there is one.
	Tell(out *output.Writer)
}

// Home is an interactive UI.
type Home interface {
	// Opens reports whether it opens here, and not the help.
	Opens(out *output.Writer, noTUI bool) bool
	Run(ctx context.Context, out *output.Writer) error
}

// root is the state of the root command while a command line runs.
type root struct {
	out       *output.Writer
	updates   Updates
	home      Home
	flags     rootFlags
	apiURL    string
	apiKey    string
	launchTUI bool
}

// NewRoot returns the root command of a program, which writes to out.
func NewRoot(out *output.Writer, program *Program) *cobra.Command {
	r := &root{out: out, updates: program.Updates, home: program.Home}

	rootCmd := &cobra.Command{
		Use:   "musher",
		Short: "Deploy containers to the Musher platform",
		Long: `Deploy and manage containerized applications on the Musher platform.

Run 'musher auth login' to get started. Run 'musher' on its own in a
terminal to open the interactive UI.`,
		SilenceUsage:       true,
		SilenceErrors:      true,
		Args:               meta.GroupArgs,
		RunE:               r.run,
		PersistentPreRunE:  r.before,
		PersistentPostRunE: r.after,
	}

	rootCmd.SetHelpTemplate(rootCmd.HelpTemplate() + "\nDocs: https://docs.musher.dev/\n")
	r.addFlags(rootCmd)

	rootCmd.SuggestionsMinimumDistance = 2
	rootCmd.SetFlagErrorFunc(flagError)

	for index := range program.Groups {
		group := &program.Groups[index]
		rootCmd.AddGroup(&cobra.Group{ID: group.ID, Title: group.Title})

		for _, cmd := range group.Commands {
			cmd.GroupID = group.ID
			rootCmd.AddCommand(cmd)
		}
	}

	rootCmd.AddCommand(program.Hidden...)

	for _, name := range program.Lacks {
		above, words := rootCmd, strings.Fields(name)
		last := len(words) - 1

		for _, word := range words[:last] {
			above = childOf(above, word)
		}

		above.AddCommand(newLackingCmd(name, words[last]))
	}

	if program.Long != "" {
		rootCmd.Long = program.Long
	}

	if program.Home == nil {
		_ = rootCmd.PersistentFlags().MarkHidden("no-tui") //nolint:errcheck // MarkHidden cannot fail for registered flags
	}

	return rootCmd
}

// childOf is the command of that name below another. A list that names none is a mistake in
// the program.
func childOf(cmd *cobra.Command, name string) *cobra.Command {
	for _, child := range cmd.Commands() {
		if child.Name() == name {
			return child
		}
	}

	panic("no command " + name + " below " + cmd.CommandPath())
}

// newLackingCmd stands for a command that only the full edition has. It reads no flag, so
// that its --help fails too. A help text and exit code 0 would say that it is there.
func newLackingCmd(name, last string) *cobra.Command {
	const install = "https://github.com/musher-dev/musher-cli#install"

	refuse := func(*cobra.Command, []string) error {
		return clierrors.UsageFailure(
			fmt.Sprintf("This is the %s edition of musher, which has no '%s'", buildinfo.Edition, name),
			"The full edition has it: "+install)
	}

	cmd := &cobra.Command{Use: last, Hidden: true, DisableFlagParsing: true, Args: refuse, RunE: refuse}
	cmd.SetHelpTemplate("Only the full edition of musher has '" + name + "': " + install + "\n") // for `musher help <name>`

	return cmd
}

func (r *root) addFlags(rootCmd *cobra.Command) {
	persistent := rootCmd.PersistentFlags()

	persistent.BoolVar(&r.flags.jsonOutput, "json", false, "Output in JSON format")
	persistent.BoolVar(&r.flags.quiet, "quiet", false, "Minimal output (for CI)")
	persistent.BoolVar(&r.flags.noColor, "no-color", false, "Disable colored output")
	persistent.BoolVar(&r.flags.noInput, "no-input", false, "Disable interactive prompts")
	persistent.BoolVar(&r.flags.noTUI, "no-tui", false, "Print help instead of opening the interactive UI (or set MUSHER_NO_TUI)")
	persistent.StringVar(&r.flags.logLevel, "log-level", "", "Log level: error, warn, info, debug")
	persistent.StringVar(&r.flags.logFormat, "log-format", "", "Log format: json, text")
	persistent.StringVar(&r.flags.logFile, "log-file", "", "Optional structured log file path")
	persistent.StringVar(&r.flags.logStderr, "log-stderr", "", "Structured logging to stderr: auto, on, off")
	persistent.StringVar(&r.apiURL, "api-url", "", "Override Musher API URL for this command")
	persistent.StringVar(&r.apiKey, "api-key", "", "API key override (prefer MUSHER_API_KEY env var)")
	persistent.String("org", "", "Organization to act in, by name, handle or ID (or set MUSHER_ORG)")
	persistent.String("profile", "", "Configuration profile (or set MUSHER_PROFILE)")

	_ = persistent.MarkHidden("log-level")  //nolint:errcheck // MarkHidden cannot fail for registered flags
	_ = persistent.MarkHidden("log-format") //nolint:errcheck // MarkHidden cannot fail for registered flags
	_ = persistent.MarkHidden("log-file")   //nolint:errcheck // MarkHidden cannot fail for registered flags
	_ = persistent.MarkHidden("log-stderr") //nolint:errcheck // MarkHidden cannot fail for registered flags
}

// run is a bare `musher`.
func (r *root) run(cmd *cobra.Command, _ []string) error {
	if !r.launchTUI {
		return cmd.Help() //nolint:wrapcheck // Cobra's own
	}

	return r.home.Run(cmd.Context(), r.out) //nolint:wrapcheck // it says what failed
}

// before runs before every command, and gives it what its lifecycle declares that it needs.
func (r *root) before(cmd *cobra.Command, _ []string) error {
	warnIfRoot(cmd, r.out)

	overrides, err := buildConfigOverrides(cmd, r.apiURL, r.apiKey)
	if err != nil {
		return err
	}

	state, err := configureRootRuntime(cmd, r.out, &r.flags, r.home)
	if err != nil {
		return err
	}

	r.launchTUI = state.launchTUI

	runs := meta.LifecycleOf(cmd)
	if runs.NoConfig {
		return nil
	}

	// Load config once and store in context for all subcommands.
	cfg := config.LoadWithOverrides(overrides)
	cmd.SetContext(config.WithContext(cmd.Context(), cfg))

	if r.updates != nil && !runs.NoUpdates {
		r.updates.Look()
	}

	return nil
}

// after runs after every command that did not fail.
func (r *root) after(cmd *cobra.Command, _ []string) error {
	if runs := meta.LifecycleOf(cmd); r.updates != nil && !runs.NoConfig && !runs.NoUpdates {
		r.updates.Tell(output.FromContext(cmd.Context()))
	}

	return nil
}

func flagError(cmd *cobra.Command, err error) error {
	// `musher list --limit 5`: the unknown command is the mistake, and its
	// flag only the first thing to fail.
	if cmd.HasSubCommands() && cmd.Flags().NArg() > 0 {
		return meta.GroupArgs(cmd, cmd.Flags().Args())
	}

	return &clierrors.CLIError{
		Message: err.Error(),
		Hint:    fmt.Sprintf("Run '%s --help' for available flags", cmd.CommandPath()),
		Code:    clierrors.ExitUsage,
	}
}

func warnIfRoot(cmd *cobra.Command, out *output.Writer) {
	if os.Geteuid() == 0 && !meta.LifecycleOf(cmd).RootOK {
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
// loader keeps the precedence explicit and the API key out of the settings (and so
// out of anything Config.Set would persist to disk).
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

func validateAPIURL(raw string) (string, error) {
	validatedURL, err := validate.APIURL(raw)
	if err != nil {
		return "", clierrors.Wrap(clierrors.ExitConfig, "Invalid API URL", err)
	}

	return validatedURL, nil
}
