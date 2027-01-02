package cli

import (
	"fmt"
	"log/slog"
	"strings"

	"github.com/google/uuid"
	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/buildinfo"
	"github.com/musher-dev/musher-cli/internal/cli/meta"
	"github.com/musher-dev/musher-cli/internal/env"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/observability"
	"github.com/musher-dev/musher-cli/internal/output"
)

// rootFlags are the persistent flag values the root command hands to
// configureRootRuntime.
type rootFlags struct {
	jsonOutput bool
	quiet      bool
	noInput    bool
	noColor    bool
	noTUI      bool
	logLevel   string
	logFormat  string
	logFile    string
	logStderr  string
}

type rootRuntimeState struct {
	out *output.Writer

	// launchTUI reports that this invocation is a bare `musher` that will
	// open the interactive home screen rather than print help.
	launchTUI bool
}

func configureRootRuntime(cmd *cobra.Command, out *output.Writer, flags *rootFlags, home Home) (*rootRuntimeState, error) {
	out.JSON = meta.PickBoolFlagOrEnv(flags.jsonOutput, env.JSON)
	out.Quiet = meta.PickBoolFlagOrEnv(flags.quiet, env.Quiet)
	out.NoInput = meta.PickBoolFlagOrEnv(flags.noInput, env.NoInput) || meta.PickBoolFlagOrEnv(false, env.CI)

	if flags.noColor {
		out.SetNoColor(true)
	}

	// Decided before the logger exists: the home screen owns the terminal
	// through the alternate screen, and structured logs written to stderr
	// would draw over it.
	launchTUI := home != nil && cmd == cmd.Root() && home.Opens(out, flags.noTUI)

	// With --json stderr has one object, the error. Logs still go to the file, and
	// --log-stderr on asks for them here too.
	stderrLogs := meta.PickFlagOrEnv(flags.logStderr, env.LogStderr, "")
	if stderrLogs == "" && out.JSON {
		stderrLogs = "off"
	}

	keepsOff := launchTUI || meta.LifecycleOf(cmd).HandsOver
	logCfg := observability.Config{
		Level:          meta.PickFlagOrEnv(flags.logLevel, env.LogLevel, "info"),
		Format:         meta.PickFlagOrEnv(flags.logFormat, env.LogFormat, "json"),
		LogFile:        meta.PickFlagOrEnv(flags.logFile, env.LogFile, ""),
		StderrMode:     quietStderrMode(stderrLogs, keepsOff),
		InteractiveTTY: keepsOff,
		SessionID:      uuid.NewString(),
		CommandPath:    cmd.CommandPath(),
		Version:        buildinfo.Version,
		Commit:         buildinfo.Commit,
	}

	logger, cleanup, err := observability.NewLogger(&logCfg)
	if err != nil {
		return nil, &clierrors.CLIError{
			Message: fmt.Sprintf("Invalid logging configuration: %v", err),
			Hint:    "Use --log-level (error|warn|info|debug), --log-format (json|text), --log-stderr (auto|on|off), and/or --log-file",
			Code:    clierrors.ExitUsage,
		}
	}

	// Packages that have no context log through slog itself. Without this their
	// lines ignore every setting above and reach a terminal that is another
	// program's.
	slog.SetDefault(logger)

	ctx := out.WithContext(cmd.Context())
	ctx = observability.WithLogger(ctx, logger)
	cmd.SetContext(ctx)

	if cleanup != nil {
		cmd.PostRunE = wrapPostRunCleanup(cmd.PostRunE, cleanup)
	}

	return &rootRuntimeState{out: out, launchTUI: launchTUI}, nil
}

// quietStderrMode keeps structured logs off stderr while another screen has the
// terminal, the TUI's or that of a program the command starts: "auto"
// already resolves to off for an interactive terminal, and an explicit "on"
// is downgraded because it would corrupt that screen. Logs still go
// to --log-file or the default log file. Unknown values pass through so the
// logger reports them.
func quietStderrMode(mode string, keepsOff bool) string {
	if !keepsOff {
		return mode
	}

	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "on", "true", "1":
		return "off"
	default:
		return mode
	}
}

func wrapPostRunCleanup(postRun func(*cobra.Command, []string) error, cleanup func() error) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		if postRun != nil {
			if err := postRun(cmd, args); err != nil {
				_ = cleanup() //nolint:errcheck // best-effort cleanup
				return err
			}
		}

		if err := cleanup(); err != nil {
			return clierrors.Wrap(clierrors.ExitGeneral, "cleanup logger resources", err)
		}

		return nil
	}
}
