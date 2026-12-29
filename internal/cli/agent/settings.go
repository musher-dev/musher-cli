package agent

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/musher-dev/musher-cli/internal/env"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/harness"
	"github.com/musher-dev/musher-cli/internal/safeio"
	"github.com/musher-dev/musher-cli/internal/wording"
)

// readSettings finds the settings of a harness that could replace the briefing: the
// person's own, and those of the project here and of every folder above, of which the
// harness may read fewer. Only whether they name the setting is looked at.
func readSettings(settings *harness.Settings, options *harness.Options) error {
	if settings == nil {
		return nil
	}

	home, err := homeOf(settings)
	if err != nil {
		return clierrors.Wrap(clierrors.ExitConfig, "Could not find the settings folder of the harness, so "+notStarted, err)
	}

	here, err := os.Getwd()
	if err != nil {
		return clierrors.Wrap(clierrors.ExitConfig, "Could not find the folder this runs in, so "+notStarted, err)
	}

	own := filepath.Join(home, settings.File)
	options.Home = home

	if options.OwnInstructions, err = names(own, settings.Instructions); err != nil {
		return unreadable(own, err)
	}

	for folder := here; ; folder = filepath.Dir(folder) {
		file := filepath.Join(folder, settings.Folder, settings.File)

		found, err := names(file, settings.Instructions)
		if err != nil {
			return unreadable(file, err)
		}

		// Work in the person's home, or below it, meets their own settings again.
		if found && !isSame(file, own) {
			options.Overriding = append(options.Overriding, wording.Printable(file))
		}

		if folder == filepath.Dir(folder) {
			return nil
		}
	}
}

// homeOf is the person's folder of settings. Links are followed: the harness finds the
// same files by either name.
func homeOf(settings *harness.Settings) (string, error) {
	home := env.Get(settings.HomeVariable)

	if home == "" {
		user, err := os.UserHomeDir()
		if err != nil {
			return "", err //nolint:wrapcheck // the caller says what failed
		}

		home = filepath.Join(user, settings.Folder)
	}

	home, err := filepath.Abs(home)
	if err != nil {
		return "", err //nolint:wrapcheck // the caller says what failed
	}

	if found, err := filepath.EvalSymlinks(home); err == nil {
		return found, nil
	}

	return home, nil
}

// names reports whether a file of settings, if there is one, has a word in it. A comment
// counts too, which refuses more than it has to.
func names(file, word string) (bool, error) {
	content, exists, err := safeio.ReadFileIfExists(file)

	return exists && strings.Contains(string(content), word), err //nolint:wrapcheck // the caller says what failed
}

func isSame(one, other string) bool {
	first, err := os.Stat(one)
	if err != nil {
		return false
	}

	second, err := os.Stat(other)

	return err == nil && os.SameFile(first, second)
}

func unreadable(file string, cause error) error {
	return clierrors.Wrap(clierrors.ExitConfig, "Could not read "+wording.Printable(file)+", which can replace the agent's charter, so "+notStarted, cause)
}

// makeHome makes the folder that a harness makes itself when it first runs. One that the
// person names has to be there, as it has for the harness.
func makeHome(settings *harness.Settings, home string) error {
	if settings == nil || env.Get(settings.HomeVariable) != "" {
		return nil
	}

	return safeio.MkdirAll(home, 0o700) //nolint:wrapcheck // the caller says what failed
}

// answerPatience is how long a harness may take to say what it would tell the agent.
const answerPatience = 30 * time.Second

// checkTold asks the harness what it would tell the agent, and refuses the start when the
// briefing is not in it, whole. The files and arguments of a run can be right and
// something else on the machine still count for more.
func checkTold(ctx context.Context, plan *runPlan) error {
	if plan.Check == nil {
		return nil
	}

	ctx, stop := context.WithTimeout(ctx, answerPatience)
	defer stop()

	ask := exec.CommandContext(ctx, plan.Check.Command[0], plan.Check.Command[1:]...) //nolint:gosec // a harness of ours, and arguments that no shell reads
	ask.Env = withEnvironment(os.Environ(), plan.Environment)
	// Something it started could keep its stdout open after it was killed.
	ask.WaitDelay = time.Second

	answer, err := ask.Output()

	var told any
	if err == nil {
		err = json.Unmarshal(answer, &told)
	}

	if err != nil {
		return &clierrors.CLIError{
			Message: plan.Harness.Product + " did not say what it would tell the agent, so " + notStarted,
			Hint: "musher asked it with '" + strings.Join(plan.Check.Command[len(plan.Check.Command)-2:], " ") +
				"'. See whether " + plan.Harness.Product + " starts by itself, and update it",
			Cause: err,
			Code:  clierrors.ExitConfig,
		}
	}

	if !holds(told, strings.TrimSpace(plan.Check.Holds)) {
		return &clierrors.CLIError{
			Message: plan.Harness.Product + " would not tell the agent its charter, so " + notStarted,
			Hint:    "Other settings on this machine count for more, such as those your organization manages",
			Code:    clierrors.ExitConfig,
		}
	}

	return nil
}

// holds reports whether a text is in a JSON value, at any depth.
func holds(value any, text string) bool {
	switch value := value.(type) {
	case string:
		return strings.Contains(value, text)
	case []any:
		return slices.ContainsFunc(value, func(each any) bool { return holds(each, text) })
	case map[string]any:
		for _, each := range value {
			if holds(each, text) {
				return true
			}
		}
	}

	return false
}
