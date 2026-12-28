package home

import (
	"context"
	"errors"
	"path/filepath"
	"strconv"

	"github.com/musher-dev/musher-cli/internal/build/core"
	"github.com/musher-dev/musher-cli/internal/cli/source"
	"github.com/musher-dev/musher-cli/internal/config"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/project"
	"github.com/musher-dev/musher-cli/internal/tui"
	"github.com/musher-dev/musher-cli/internal/workflow"
)

// tuiBuild adapts the build workflow to tui.BuildService.
type tuiBuild struct {
	dir    string
	cfg    *config.Config
	engine workflow.BuildEngine
}

// BuildDefaults implements tui.BuildService.
func (b *tuiBuild) BuildDefaults(context.Context) tui.BuildDefaults {
	defaults := tui.BuildDefaults{Platform: b.cfg.BuildPlatform(), Repository: b.cfg.BuildRepository()}

	found, err := source.FindSource(b.dir)
	if err != nil {
		defaults.Err = err

		return defaults
	}

	defaults.Warning = found.Warning

	if found.Project != "" {
		b.projectDefaults(&defaults, found.Project)
	}

	return defaults
}

// projectDefaults describes the one image a project builds.
func (b *tuiBuild) projectDefaults(defaults *tui.BuildDefaults, directory string) {
	loaded, err := tuiProject(directory)
	if err != nil {
		defaults.Err = err

		return
	}

	// The form asks for the repository, so having none yet is no error here.
	builds, err := workflow.ProjectBuilds(loaded, "", b.cfg.BuildRepository(), nil)

	switch len(builds) {
	case 0:
		defaults.Err = err
		defaults.Notice = "Every component of the project in " + source.Shown(directory) + " runs an image that exists, so there is nothing to build."

		if loaded.ConfigOnly() {
			defaults.Notice = "The project in " + source.Shown(directory) + " has only its config.yaml, so there is nothing to build. Init adds an app."
		}
	case 1:
		defaults.Path = source.Shown(filepath.Join(directory, "components", builds[0].Name+".yaml"))
		defaults.Recipe = describeRecipe(&builds[0].Recipe)
		defaults.Repository = builds[0].Recipe.Repository
	default:
		defaults.Notice = "The project in " + source.Shown(directory) + " builds " + strconv.Itoa(len(builds)) +
			" images. Run 'musher build' to build them, or open Deploy, which builds them first."
	}
}

// tuiProject loads a project for a screen, which has room for one problem.
func tuiProject(directory string) (*project.Project, error) {
	loaded, err := source.LoadProject(directory)

	var invalid *source.InvalidProjectError
	if errors.As(err, &invalid) {
		message := invalid.Error()
		if lines := source.Problems(invalid.Report); len(lines) > 0 {
			message = lines[0]
		}

		return nil, &clierrors.CLIError{
			Message: message,
			Hint:    "Run 'musher validate' to list every problem of the project",
			Code:    clierrors.ExitInvalidSpec,
		}
	}

	return loaded, err
}

// describeRecipe names a recipe for humans.
func describeRecipe(recipe *core.Recipe) string {
	if recipe.Buildpacks != nil {
		return "buildpacks " + recipe.Buildpacks.BuilderImage
	}

	return "Dockerfile " + recipe.Dockerfile
}

// Build implements tui.BuildService.
func (b *tuiBuild) Build(ctx context.Context, req tui.BuildRequest, events func(core.Event)) (core.Result, error) {
	recipe, root, err := b.recipe(req.Repository)
	if err != nil {
		return core.Result{}, err
	}

	result, err := workflow.Build(ctx, workflow.BuildInput{
		Recipe:   *recipe,
		Root:     root,
		Tag:      req.Tag,
		Platform: req.Platform,
	}, workflow.BuildOptions{Engine: b.engine, Events: events})
	if err != nil {
		var buildErr *workflow.BuildError
		if errors.As(err, &buildErr) && buildErr.Reason == workflow.BuildCanceled {
			return core.Result{}, context.Canceled
		}

		return core.Result{}, workflow.ExplainBuild(err, "build") //nolint:wrapcheck // it says what failed
	}

	return result, nil
}

// recipe reads the recipe again when the form is submitted, and the directory
// it builds from.
func (b *tuiBuild) recipe(repository string) (recipe *core.Recipe, root string, err error) {
	found, err := source.FindSource(b.dir)
	if err != nil {
		return nil, "", err
	}

	if found.Project != "" {
		loaded, loadErr := tuiProject(found.Project)
		if loadErr != nil {
			return nil, "", loadErr
		}

		builds, buildsErr := workflow.ProjectBuilds(loaded, repository, "", nil)
		if buildsErr != nil {
			return nil, "", workflow.ExplainBuild(buildsErr, "build") //nolint:wrapcheck // it says what failed
		}

		if len(builds) == 1 {
			recipe, root = &builds[0].Recipe, loaded.Source
		}
	}

	if recipe == nil {
		return nil, "", &clierrors.CLIError{
			Message: "No build recipe",
			Hint:    "Run Init to write a project with one",
			Code:    clierrors.ExitUsage,
		}
	}

	recipe.Repository = repository

	return recipe, root, nil
}
