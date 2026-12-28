package project

import (
	"context"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/musher-dev/musher-cli/internal/build"
	"github.com/musher-dev/musher-cli/internal/build/detect"
	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/workflow"
)

// initApp asks what cannot be detected about the app.
func initApp(
	ctx context.Context, out *output.Writer, dir string, flags *initFlags, deps *initDeps,
) (*workflow.ScaffoldInput, error) {
	det, err := detect.Detect(dir)
	if err != nil {
		return nil, clierrors.Wrap(clierrors.ExitUsage, "Cannot inspect the project", err)
	}

	recipe, err := initRecipe(ctx, out, dir, &det, flags, deps)
	if err != nil {
		return nil, err
	}

	kind := strings.ToUpper(strings.TrimSpace(flags.kind))
	if kind == "" {
		kind = client.ComponentTypeService
	}

	port, err := initPort(kind, flags.port, deps.prompter)
	if err != nil {
		return nil, err
	}

	switch {
	case len(det.Dockerfiles) > 0:
		out.Muted("Found %s", strings.Join(det.Dockerfiles, ", "))
	case len(det.LanguageHints) > 0:
		out.Muted("No Dockerfile; detected %s", strings.Join(det.LanguageHints, ", "))
	default:
		out.Muted("No Dockerfile found")
	}

	if recipe.Buildpacks != nil {
		out.Info("Recipe: buildpacks with %s", recipe.Buildpacks.BuilderImage)
	} else {
		out.Info("Recipe: Dockerfile %s", recipe.Dockerfile)
	}

	if port > 0 {
		out.Info("Port: %d. Pass --port for another", port)
	}

	return &workflow.ScaffoldInput{Kind: kind, Port: port, Recipe: recipe}, nil
}

// initRecipe picks the build strategy: flags first, then detection, asking
// only when detection is ambiguous.
func initRecipe(
	ctx context.Context,
	out *output.Writer,
	dir string,
	det *detect.Detection,
	flags *initFlags,
	deps *initDeps,
) (build.Recipe, error) {
	dockerfile := strings.TrimSpace(flags.dockerfile)
	if dockerfile != "" {
		dockerfile = path.Clean(filepath.ToSlash(dockerfile))
	}

	switch {
	case dockerfile != "" && deps.buildpacksSet:
		return build.Recipe{}, &clierrors.CLIError{
			Message: "--dockerfile and --buildpacks are mutually exclusive",
			Hint:    "Pass one: a Dockerfile build or a buildpacks build",
			Code:    clierrors.ExitUsage,
		}
	case dockerfile != "":
		if info, err := os.Stat(filepath.Join(dir, filepath.FromSlash(dockerfile))); err != nil || info.IsDir() {
			return build.Recipe{}, &clierrors.CLIError{
				Message: "Dockerfile " + dockerfile + " not found in " + dir,
				Hint:    "Pass a path relative to the project directory",
				Code:    clierrors.ExitUsage,
			}
		}

		return build.Recipe{Context: build.DefaultContext, Dockerfile: dockerfile}, nil
	case deps.buildpacksSet:
		return buildpacksRecipe(ctx, out, flags.buildpacks, flags.noPin, deps), nil
	case det.Ambiguous():
		return chooseDockerfile(det, deps.prompter)
	case det.Suggested.Buildpacks != nil:
		return buildpacksRecipe(ctx, out, det.Suggested.Buildpacks.BuilderImage, flags.noPin, deps), nil
	default:
		return det.Suggested, nil
	}
}

// chooseDockerfile asks which Dockerfile to build, or explains how to say.
func chooseDockerfile(det *detect.Detection, prompter initPrompter) (build.Recipe, error) {
	if prompter == nil {
		return build.Recipe{}, &clierrors.CLIError{
			Message: "Found several Dockerfiles: " + strings.Join(det.Dockerfiles, ", "),
			Hint:    "Pass --dockerfile to choose one, e.g. --dockerfile " + det.Dockerfiles[0],
			Code:    clierrors.ExitUsage,
		}
	}

	index, err := prompter.Select("Which Dockerfile builds this app?", det.Dockerfiles)
	if err != nil {
		return build.Recipe{}, clierrors.Wrap(clierrors.ExitGeneral, "Could not read the selection", err)
	}

	return build.Recipe{Context: build.DefaultContext, Dockerfile: det.Dockerfiles[index]}, nil
}

// buildpacksRecipe pins the builder to a digest unless asked not to. Offline,
// it warns and keeps the tag rather than failing: the file is still useful.
func buildpacksRecipe(ctx context.Context, out *output.Writer, builder string, noPin bool, deps *initDeps) build.Recipe {
	builder = strings.TrimSpace(builder)
	if builder == "" {
		builder = detect.DefaultBuilder
	}

	if !noPin && deps.pin != nil {
		pinned, err := deps.pin(ctx, builder)
		if err != nil {
			out.Warning("Could not pin %s to a digest; writing the tag instead (%v)", builder, err)
			out.Muted("  Put a digest in the component's builderImage later, or run 'musher init --force' online")
		} else {
			builder = pinned
		}
	}

	return build.Recipe{Context: build.DefaultContext, Buildpacks: &build.Buildpacks{BuilderImage: builder}}
}

// initPort returns the SERVICE port: the flag, an answer, or the default.
// Other kinds get an endpoint only when --port asks for one.
func initPort(kind string, flag int, prompter initPrompter) (int, error) {
	if flag < 0 || flag > 65535 {
		return 0, &clierrors.CLIError{
			Message: "Invalid port " + strconv.Itoa(flag),
			Hint:    "Pass a number between 1 and 65535 to --port",
			Code:    clierrors.ExitUsage,
		}
	}

	if flag > 0 || kind != client.ComponentTypeService {
		return flag, nil
	}

	if prompter == nil {
		return workflow.DefaultServicePort, nil
	}

	answer, err := prompter.Input("Port the app listens on", strconv.Itoa(workflow.DefaultServicePort))
	if err != nil {
		return 0, clierrors.Wrap(clierrors.ExitGeneral, "Could not read the port", err)
	}

	port, err := strconv.Atoi(strings.TrimSpace(answer))
	if err != nil || port < 1 || port > 65535 {
		return 0, &clierrors.CLIError{
			Message: "Invalid port " + strconv.Quote(answer),
			Hint:    "Enter a number between 1 and 65535, or pass --port",
			Code:    clierrors.ExitUsage,
		}
	}

	return port, nil
}
