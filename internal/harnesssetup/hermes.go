package harnesssetup

import (
	"path/filepath"
	"runtime"
	"strings"

	"github.com/musher-dev/musher-cli/internal/env"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/harness"
	"github.com/musher-dev/musher-cli/internal/safeio"
	"github.com/musher-dev/musher-cli/internal/wording"
)

// ReadHermes finds where Hermes keeps its files, and those that could replace the
// briefing. What Hermes reads from a file counts for more than the variable it was started
// with, and it says nothing of that.
func ReadHermes(options *harness.Options) error {
	home, err := HermesHome()
	if err != nil {
		return err
	}

	options.Home = home
	folders := []string{home}

	// A profile that was chosen for good is a folder of its own, without an argument.
	saved := filepath.Join(home, "active_profile")

	content, _, err := safeio.ReadFileIfExists(saved)
	if err != nil {
		return Unreadable(saved, err)
	}

	if profile := strings.TrimSpace(string(content)); profile != "" && profile != "default" {
		folders = append(folders, filepath.Join(home, "profiles", profile))
	}

	if managed := env.Get(env.HermesManagedDir); managed != "" {
		folders = append(folders, managed)
	} else if runtime.GOOS != "windows" {
		folders = append(folders, "/etc/hermes")
	}

	for _, folder := range folders {
		// The settings can name a store of secrets to take a variable from.
		for _, name := range []string{".env", "config.yaml"} {
			file := filepath.Join(folder, name)

			found, err := names(file, harness.HermesPrompt)
			if err != nil {
				return Unreadable(file, err)
			}

			if found {
				options.Overriding = append(options.Overriding, wording.Printable(file))
			}
		}
	}

	return nil
}

// HermesHome is where Hermes keeps its files.
func HermesHome() (string, error) {
	home, err := homeOf(&harness.Settings{HomeVariable: env.HermesHome, Folder: ".hermes"})
	if err != nil {
		return "", clierrors.Wrap(clierrors.ExitConfig, "Could not find the folder of Hermes, so "+NotStarted, err)
	}

	return home, nil
}
