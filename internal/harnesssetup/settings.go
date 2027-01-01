// Package harnesssetup reads how a harness is set up on this machine, as far as it decides
// whether an agent can be told its charter. It changes nothing.
package harnesssetup

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/musher-dev/musher-cli/internal/env"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/harness"
	"github.com/musher-dev/musher-cli/internal/safeio"
	"github.com/musher-dev/musher-cli/internal/wording"
)

// NotStarted ends what a person is told when an agent cannot be started.
const NotStarted = "the agent was not started"

// ReadSettings finds the settings of a harness that could replace the briefing: the
// person's own, and those of the project here and of every folder above, of which the
// harness may read fewer. Only whether they name the setting is looked at.
func ReadSettings(settings *harness.Settings, options *harness.Options) error {
	if settings == nil {
		return nil
	}

	home, err := homeOf(settings)
	if err != nil {
		return clierrors.Wrap(clierrors.ExitConfig, "Could not find the settings folder of the harness, so "+NotStarted, err)
	}

	here, err := os.Getwd()
	if err != nil {
		return clierrors.Wrap(clierrors.ExitConfig, "Could not find the folder this runs in, so "+NotStarted, err)
	}

	own := filepath.Join(home, settings.File)
	options.Home = home

	if options.OwnInstructions, err = names(own, settings.Instructions); err != nil {
		return Unreadable(own, err)
	}

	for folder := here; ; folder = filepath.Dir(folder) {
		file := filepath.Join(folder, settings.Folder, settings.File)

		found, err := names(file, settings.Instructions)
		if err != nil {
			return Unreadable(file, err)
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

// Unreadable is about a file that could not be read, and might have replaced the briefing.
func Unreadable(file string, cause error) error {
	return clierrors.Wrap(clierrors.ExitConfig, "Could not read "+wording.Printable(file)+", which can replace the agent's charter, so "+NotStarted, cause)
}

// WithEnvironment is the environment with some variables set, and with no other value of
// theirs.
func WithEnvironment(inherited []string, added map[string]string) []string {
	environment := make([]string, 0, len(inherited)+len(added))

	for _, each := range inherited {
		name, _, _ := strings.Cut(each, "=")
		if _, replaced := added[name]; !replaced {
			environment = append(environment, each)
		}
	}

	for name, value := range added {
		environment = append(environment, name+"="+value)
	}

	return environment
}
