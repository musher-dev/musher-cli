package agent

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/musher-dev/musher-cli/internal/env"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/harness"
	"github.com/musher-dev/musher-cli/internal/safeio"
)

// readOpenClaw asks OpenClaw how it is set up here. It asks one thing at a time: two
// OpenClaws that start at once on a machine where it has not run yet get in each other's
// way, and one of them then cannot read its settings. Each question takes it some seconds,
// so what the settings themselves rule out is not asked.
func readOpenClaw(ctx context.Context, options *harness.Options) error {
	ctx, stop := context.WithTimeout(ctx, openClawPatience)
	defer stop()

	file, state, err := openClawFolders(ctx)
	if err != nil {
		return err
	}

	content, exists, err := safeio.ReadFileIfExists(file)
	if err != nil {
		return unreadable(file, err)
	}

	if !exists {
		return &clierrors.CLIError{
			Message: "OpenClaw is not set up here, so " + notStarted,
			Hint:    "Run 'openclaw onboard' first, and see that 'openclaw gateway' starts by itself",
			Code:    clierrors.ExitConfig,
		}
	}

	agents, err := askOpenClaw(ctx, "agents", "list", "--json")
	if err != nil {
		return openClawSilent(err)
	}

	settings := string(content)

	var limits []byte

	if mayState(settings, "bootstrapMaxChars") {
		if limits, err = askOpenClaw(ctx, "config", "get", "agents", "--json"); err != nil {
			return openClawSilent(err)
		}
	}

	plugins, err := askOpenClaw(ctx, "plugins", "list", "--json")
	if err != nil {
		return openClawSilent(err)
	}

	// OpenClaw takes no file that a link leads out of the folders it may include from.
	if found, linkErr := filepath.EvalSymlinks(file); linkErr == nil {
		file = found
	}

	gateway, err := harness.OpenClawSays(agents, limits, plugins)
	if clierrors.ExitsWith(err, clierrors.ExitConfig) {
		return err //nolint:wrapcheck // it says what stands in the way
	}

	if err != nil {
		return openClawSilent(err)
	}

	gateway.Settings, gateway.State = file, state
	gateway.IncludeRoots = env.Get(env.OpenClawIncludeRoots)
	options.Gateway = gateway
	options.OwnInstructions = namesOtherFiles(settings)

	return nil
}

// openClawFolders are the file of the person's own settings, and the folder where OpenClaw
// keeps all else.
func openClawFolders(ctx context.Context) (settings, state string, err error) {
	// OpenClaw reads both as they are when they are whole.
	settings, state = env.Get(env.OpenClawConfigPath), env.Get(env.OpenClawStateDir)

	for _, named := range []string{settings, state} {
		if named != "" && !filepath.IsAbs(named) {
			return "", "", clierrors.New(clierrors.ExitConfig, env.OpenClawConfigPath+" and "+env.OpenClawStateDir+
				" have to be whole paths for musher, so "+notStarted)
		}
	}

	if settings != "" && state != "" {
		return settings, state, nil
	}

	if state != "" {
		return filepath.Join(state, "openclaw.json"), state, nil
	}

	// Its usual file is in the folder of all else, wherever a profile or another home puts
	// that.
	answer, err := askOpenClawWith(ctx, map[string]string{env.OpenClawConfigPath: ""}, "config", "file")
	usual := strings.TrimSpace(string(answer))

	if err == nil && !filepath.IsAbs(usual) {
		err = clierrors.Errorf("it did not say where its settings are")
	}

	if err != nil {
		return "", "", openClawSilent(err)
	}

	state = filepath.Dir(usual)

	switch {
	case settings == "":
		return usual, state, nil
	case filepath.Dir(settings) == state:
		return settings, state, nil
	default:
		// It then takes some of a person's things from beside the settings, and some from
		// its usual folder. A run could only name one of the two.
		return "", "", &clierrors.CLIError{
			Message: env.OpenClawConfigPath + " names settings outside the folder where OpenClaw keeps all else, so " + notStarted,
			Hint:    "Set " + env.OpenClawStateDir + " too, to the folder that it is to use",
			Code:    clierrors.ExitConfig,
		}
	}
}

// mayState reports whether settings can hold a word, in this file or in one they include.
func mayState(settings, word string) bool {
	return strings.Contains(settings, word) || strings.Contains(settings, "$include")
}

// namesOtherFiles reports whether settings may add files by a name that the ones of a run
// replace. A mention elsewhere counts too, which warns more than it has to.
func namesOtherFiles(settings string) bool {
	_, hook, found := strings.Cut(settings, "bootstrap-extra-files")
	hook, _, _ = strings.Cut(hook, "}")

	return found && (strings.Contains(hook, "patterns") || strings.Contains(hook, "files"))
}

func openClawSilent(cause error) error {
	return &clierrors.CLIError{
		Message: "OpenClaw did not say how it is set up here, so " + notStarted,
		Hint:    "See what 'openclaw config validate' and 'openclaw agents list' say",
		Cause:   cause,
		Code:    clierrors.ExitConfig,
	}
}

// openClawPatience is for all the questions together, also on a small machine.
const openClawPatience = 90 * time.Second

func askOpenClaw(ctx context.Context, arguments ...string) ([]byte, error) {
	return askOpenClawWith(ctx, nil, arguments...)
}

// askOpenClawWith asks with some variables set. An empty one is none to OpenClaw.
func askOpenClawWith(ctx context.Context, environment map[string]string, arguments ...string) ([]byte, error) {
	ask := exec.CommandContext(ctx, harness.OpenClaw{}.Program(), arguments...) //nolint:gosec // a harness of ours, and arguments that no shell reads
	ask.Env = withEnvironment(os.Environ(), environment)
	// Something it started could keep its stdout open after it was killed.
	ask.WaitDelay = time.Second

	return ask.Output() //nolint:wrapcheck // the caller says what failed
}
