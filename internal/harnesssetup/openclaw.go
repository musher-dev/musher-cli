package harnesssetup

import (
	"context"
	"encoding/json"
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

// ReadOpenClaw asks OpenClaw how it is set up here. It asks one thing at a time: two
// OpenClaws that start at once on a machine where it has not run yet get in each other's
// way, and one of them then cannot read its settings. Each question takes it some seconds,
// so what the settings themselves rule out is not asked.
func ReadOpenClaw(ctx context.Context, options *harness.Options, kept bool) error {
	ctx, stop := context.WithTimeout(ctx, OpenClawPatience)
	defer stop()

	file, state, err := openClawFolders(ctx, kept)
	if err != nil {
		return err
	}

	content, exists, err := safeio.ReadFileIfExists(file)
	if err != nil {
		return Unreadable(file, err)
	}

	if !exists {
		return &clierrors.CLIError{
			Message: "OpenClaw is not set up here, so " + NotStarted,
			Hint:    "Run 'openclaw onboard' first, and see that 'openclaw gateway' starts by itself",
			Code:    clierrors.ExitConfig,
		}
	}

	said, err := askAboutAgents(ctx, string(content), kept)
	if err != nil {
		return openClawSilent(err)
	}

	// OpenClaw takes no file that a link leads out of the folders it may include from.
	if found, linkErr := filepath.EvalSymlinks(file); linkErr == nil {
		file = found
	}

	gateway, err := harness.OpenClawSays(said)
	if clierrors.ExitsWith(err, clierrors.ExitConfig) {
		return err //nolint:wrapcheck // it says what stands in the way
	}

	if err != nil {
		return openClawSilent(err)
	}

	gateway.Settings, gateway.State = file, state
	gateway.IncludeRoots = env.Get(env.OpenClawIncludeRoots)
	options.Gateway = gateway
	options.OwnInstructions = namesOtherFiles(string(content))

	return nil
}

// askAboutAgents asks for its agents and for the settings that matter to them. Settings
// that are kept have to tell the briefing themselves, so more of them matters.
func askAboutAgents(ctx context.Context, settings string, kept bool) (*harness.OpenClawAnswers, error) {
	said := &harness.OpenClawAnswers{Kept: kept}

	var err error

	if said.Agents, err = AskOpenClaw(ctx, "agents", "list", "--json"); err != nil {
		return nil, err
	}

	if kept || mayState(settings, "bootstrapMaxChars") {
		if said.Limits, err = askSetting(ctx, "agents"); err != nil {
			return nil, err
		}
	}

	if kept {
		if said.Hooks, err = askSetting(ctx, "hooks"); err != nil {
			return nil, err
		}
	}

	if said.Plugins, err = AskOpenClaw(ctx, "plugins", "list", "--json"); err != nil {
		return nil, err
	}

	return said, nil
}

// askSetting asks for a setting, and answers nothing for one that nobody ever chose.
func askSetting(ctx context.Context, name string) ([]byte, error) {
	answer, err := AskOpenClaw(ctx, "config", "get", name, "--json")
	if err != nil && isUnset(answer) {
		return nil, nil
	}

	return answer, err
}

// openClawFolders are the file of the person's own settings, and the folder where OpenClaw
// keeps all else.
func openClawFolders(ctx context.Context, kept bool) (settings, state string, err error) {
	// OpenClaw reads both as they are when they are whole.
	settings, state = env.Get(env.OpenClawConfigPath), env.Get(env.OpenClawStateDir)

	for _, named := range []string{settings, state} {
		if named != "" && !filepath.IsAbs(named) {
			return "", "", clierrors.New(clierrors.ExitConfig, env.OpenClawConfigPath+" and "+env.OpenClawStateDir+
				" have to be whole paths for musher, so "+NotStarted)
		}
	}

	// A run that keeps them names neither, so OpenClaw finds all as it does by itself.
	if settings != "" && (kept || state != "") {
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
	case sameFolder(filepath.Dir(settings), state):
		return settings, state, nil
	default:
		// It then takes some of a person's things from beside the settings, and some from
		// its usual folder. A run could only name one of the two.
		return "", "", &clierrors.CLIError{
			Message: env.OpenClawConfigPath + " names settings outside the folder where OpenClaw keeps all else, so " + NotStarted,
			Hint: "Set " + env.OpenClawStateDir + " too, to the folder that it is to use. It then finds no skills, hooks or plugins beside those settings. " +
				"With --keep-settings it uses both folders as it does by itself, and those settings have to name the briefing",
			Code: clierrors.ExitConfig,
		}
	}
}

// sameFolder reports whether two paths lead to one folder, whatever links they go through.
func sameFolder(one, other string) bool {
	if one == other {
		return true
	}

	first, err := os.Stat(one)
	if err != nil {
		return false
	}

	second, err := os.Stat(other)

	return err == nil && os.SameFile(first, second)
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
		Message: "OpenClaw did not say how it is set up here, so " + NotStarted,
		Hint:    "See what 'openclaw config validate' and 'openclaw agents list' say",
		Cause:   cause,
		Code:    clierrors.ExitConfig,
	}
}

// OpenClawPatience is for all the questions together, also on a small machine.
const OpenClawPatience = 90 * time.Second

// AskOpenClaw asks OpenClaw one thing, and answers what it says.
func AskOpenClaw(ctx context.Context, arguments ...string) ([]byte, error) {
	return askOpenClawWith(ctx, nil, arguments...)
}

// askOpenClawWith asks with some variables set. An empty one is none to OpenClaw.
func askOpenClawWith(ctx context.Context, environment map[string]string, arguments ...string) ([]byte, error) {
	ask := exec.CommandContext(ctx, harness.OpenClaw{}.Program(), arguments...) //nolint:gosec // a harness of ours, and arguments that no shell reads
	ask.Env = WithEnvironment(os.Environ(), environment)
	// Something it started could keep its stdout open after it was killed.
	ask.WaitDelay = time.Second

	return ask.Output() //nolint:wrapcheck // the caller says what failed
}

// isUnset reports whether OpenClaw failed because nobody ever chose a setting. Any other
// failure says nothing about the setting.
func isUnset(answer []byte) bool {
	var refusal struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}

	return json.Unmarshal(answer, &refusal) == nil && strings.HasPrefix(refusal.Error.Message, "Config path is valid but unset")
}
