package agent

import (
	"bytes"
	"context"
	"encoding/json"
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

	file, err := openClawSettings(ctx)
	if err != nil {
		return openClawSilent(err)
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

	var limits, codex []byte

	if mayState(settings, "bootstrapMaxChars") {
		if limits, err = askOpenClaw(ctx, "config", "get", "agents", "--json"); err != nil {
			return openClawSilent(err)
		}
	}

	if mayState(settings, "codex") {
		codex, err = askOpenClaw(ctx, "config", "get", "plugins.entries.codex.enabled", "--json")
		if err != nil && !isUnset(codex) {
			return openClawSilent(err)
		}
	}

	// OpenClaw takes no file that a link leads out of the folders it may include from.
	if found, linkErr := filepath.EvalSymlinks(file); linkErr == nil {
		file = found
	}

	gateway, err := harness.OpenClawSays(file, agents, limits, string(bytes.TrimSpace(codex)) == "true")
	if clierrors.ExitsWith(err, clierrors.ExitConfig) {
		return err //nolint:wrapcheck // it says what stands in the way
	}

	if err != nil {
		return openClawSilent(err)
	}

	gateway.IncludeRoots = env.Get(env.OpenClawIncludeRoots)
	options.Gateway = gateway
	options.OwnInstructions = namesOtherFiles(settings)

	return nil
}

// openClawSettings is the file of the person's own settings.
func openClawSettings(ctx context.Context) (string, error) {
	if named := env.Get(env.OpenClawConfigPath); filepath.IsAbs(named) {
		return named, nil
	}

	answer, err := askOpenClaw(ctx, "config", "file")

	return strings.TrimSpace(string(answer)), err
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
	ask := exec.CommandContext(ctx, harness.OpenClaw{}.Program(), arguments...) //nolint:gosec // a harness of ours, and arguments that no shell reads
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
