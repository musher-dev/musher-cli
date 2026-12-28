package project

import (
	"path/filepath"
	"strings"

	"github.com/musher-dev/musher-cli/internal/cli/source"
	"github.com/musher-dev/musher-cli/internal/deployspec"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/project"
	"github.com/musher-dev/musher-cli/internal/prompt"
	"github.com/musher-dev/musher-cli/internal/workflow"
)

// initPrompter is the slice of the prompt package that commands ask with. It
// is nil when prompting is not possible, so every call site has a
// non-interactive answer.
type initPrompter interface {
	Select(message string, options []string) (int, error)
	Input(message, defaultValue string) (string, error)
}

// newInitPrompter returns what to ask with, or nil when nobody can answer. The
// questions go to stderr: stdout has the command's answer, which is often
// captured while the terminal is still there to ask on.
func newInitPrompter(out *output.Writer) initPrompter {
	if out.NoInput || out.JSON || out.Quiet {
		return nil
	}

	asking := *out
	asking.Out = out.Err

	if prompter := prompt.New(&asking); prompter.CanPrompt() {
		return prompter
	}

	return nil
}

// askRepositories asks where to push each image that the project builds and
// nothing says where to. The answers are for this run: the config is a shared
// file, so its owner is told what to add. Without a prompter the project stays
// as it is, and ProjectBuilds then says what is missing.
func askRepositories(out *output.Writer, prompter initPrompter, loaded *project.Project, fallback string) error {
	if prompter == nil {
		return nil
	}

	// An error here is about where images go, which is what is asked.
	builds, _ := workflow.ProjectBuilds(loaded, "", fallback, nil) //nolint:errcheck // see above

	var answers []string

	for i := range builds {
		if builds[i].Recipe.Repository != "" {
			continue
		}

		answer, err := prompter.Input("Image repository to push "+builds[i].Name+" to (e.g. ghcr.io/acme/"+builds[i].Name+")", "")
		if err != nil {
			return clierrors.Wrap(clierrors.ExitGeneral, "Could not read the image repository", err)
		}

		if answer = strings.TrimSpace(answer); answer == "" {
			return nil
		}

		if err := deployspec.ValidateRepository(answer); err != nil {
			return clierrors.Wrap(clierrors.ExitUsage, "Invalid image repository", err).
				WithHint("Give a repository without a tag, like ghcr.io/acme/" + builds[i].Name)
		}

		if loaded.Images == nil {
			loaded.Images = map[string]string{}
		}

		loaded.Images[builds[i].Name] = answer
		answers = append(answers, builds[i].Name+": "+answer)
	}

	if len(answers) > 0 {
		out.Info("To push there every time, add to spec.images in %s: %s",
			source.Shown(filepath.Join(loaded.Directory, project.ConfigFile)), strings.Join(answers, ", "))
	}

	return nil
}
