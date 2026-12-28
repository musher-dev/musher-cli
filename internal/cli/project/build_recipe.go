package project

import (
	"maps"
	"strconv"
	"strings"

	"github.com/musher-dev/musher-cli/internal/build"
	"github.com/musher-dev/musher-cli/internal/cli/source"
	"github.com/musher-dev/musher-cli/internal/config"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/workflow"
)

// resolveBuilds finds what to build: a project's images, or the one image of a
// one-off build.
func resolveBuilds(out *output.Writer, args []string, flags *buildFlags, cfg *config.Config) ([]namedBuild, error) {
	directory := "."
	if len(args) == 1 {
		directory = args[0]
	}

	found, err := source.FindSource(directory)
	if err != nil {
		return nil, err
	}

	found.Warn(out)

	if found.Project != "" {
		return resolveProjectBuilds(out, found.Project, flags, cfg)
	}

	return resolveOneOffBuild(directory, &clierrors.CLIError{
		Message: "No build recipe",
		Hint:    "Run 'musher init' to write a project with one, or pass --dockerfile or --builder for a one-off build",
		Code:    clierrors.ExitUsage,
	}, flags, cfg)
}

// resolveProjectBuilds is every build of a project. Flags that change a recipe
// apply when there is one.
func resolveProjectBuilds(
	out *output.Writer, directory string, flags *buildFlags, cfg *config.Config,
) ([]namedBuild, error) {
	loaded, err := source.OpenProject(out, directory)
	if err != nil {
		return nil, err
	}

	if strings.TrimSpace(flags.repository) == "" {
		if askErr := askRepositories(out, newInitPrompter(out), loaded, cfg.BuildRepository()); askErr != nil {
			return nil, askErr
		}
	}

	found, err := workflow.ProjectBuilds(loaded, flags.repository, cfg.BuildRepository(),
		func(recipe *build.Recipe) error { return applyBuildFlags(recipe, flags) })
	if err != nil {
		return nil, workflow.ExplainBuild(err, "build") //nolint:wrapcheck // it says what failed
	}

	if loaded.ConfigOnly() {
		return resolveOneOffBuild(loaded.Source, &clierrors.CLIError{
			Message: "The project in " + source.Shown(directory) + " has only its config.yaml, so there is nothing to build",
			Hint:    "Run 'musher init' where the app is to add it, or pass --dockerfile or --builder for a one-off build",
			Code:    clierrors.ExitUsage,
		}, flags, cfg)
	}

	if len(found) == 0 {
		return resolveOneOffBuild(loaded.Source, &clierrors.CLIError{
			Message: "The project has nothing to build",
			Hint: "Give a component a spec.workload.build and no source, " +
				"or pass --dockerfile or --builder for a one-off build",
			Code: clierrors.ExitUsage,
		}, flags, cfg)
	}

	if len(found) > 1 && changesRecipe(flags) {
		return nil, &clierrors.CLIError{
			Message: "--dockerfile, --builder, --build-arg and --secret change one recipe, and the project has " + strconv.Itoa(len(found)),
			Hint:    "Change the component documents in " + source.Shown(directory) + " instead",
			Code:    clierrors.ExitUsage,
		}
	}

	builds := make([]namedBuild, len(found))
	for i := range found {
		builds[i] = namedBuild{component: found[i].Name, input: buildInputFor(&found[i].Recipe, loaded.Source, flags, cfg)}
	}

	return builds, nil
}

// resolveOneOffBuild builds what the flags describe, where no document has a
// recipe. When they describe nothing it returns none: guessing how to build is
// how a wrong image ships.
func resolveOneOffBuild(root string, none error, flags *buildFlags, cfg *config.Config) ([]namedBuild, error) {
	if strings.TrimSpace(flags.dockerfile) == "" && strings.TrimSpace(flags.builder) == "" {
		return nil, none
	}

	recipe := &build.Recipe{}
	if err := applyBuildFlags(recipe, flags); err != nil {
		return nil, err
	}

	if recipe.Repository == "" {
		recipe.Repository = cfg.BuildRepository()
	}

	if recipe.Repository == "" {
		return nil, &clierrors.CLIError{
			Message: "No image repository to push to",
			Hint:    "Pass --repository (e.g. ghcr.io/acme/web), or run 'musher config set build.repository ...'",
			Code:    clierrors.ExitUsage,
		}
	}

	return []namedBuild{{input: buildInputFor(recipe, root, flags, cfg)}}, nil
}

func changesRecipe(flags *buildFlags) bool {
	return strings.TrimSpace(flags.dockerfile) != "" || strings.TrimSpace(flags.builder) != "" ||
		len(flags.buildArgs) > 0 || len(flags.secrets) > 0
}

// buildInputFor is the request to build a finished recipe.
func buildInputFor(recipe *build.Recipe, root string, flags *buildFlags, cfg *config.Config) workflow.BuildInput {
	platform := strings.TrimSpace(flags.platform)
	if platform == "" {
		platform = cfg.BuildPlatform()
	}

	return workflow.BuildInput{
		Recipe:   *recipe,
		Root:     root,
		Tag:      strings.TrimSpace(flags.tag),
		Platform: platform,
	}
}

// applyBuildFlags overlays the command line onto the recipe.
func applyBuildFlags(recipe *build.Recipe, flags *buildFlags) error {
	dockerfile := strings.TrimSpace(flags.dockerfile)
	builder := strings.TrimSpace(flags.builder)

	switch {
	case dockerfile != "" && builder != "":
		return &clierrors.CLIError{
			Message: "--dockerfile and --builder are mutually exclusive",
			Hint:    "Pass one: a Dockerfile build or a buildpacks build",
			Code:    clierrors.ExitUsage,
		}
	case dockerfile != "":
		recipe.Dockerfile = dockerfile
		recipe.Buildpacks = nil
	case builder != "":
		recipe.Buildpacks = &build.Buildpacks{BuilderImage: builder}
		recipe.Dockerfile = ""
	}

	if repository := strings.TrimSpace(flags.repository); repository != "" {
		recipe.Repository = repository
	}

	args, err := parseBuildArgs(flags.buildArgs)
	if err != nil {
		return err
	}

	if len(args) > 0 {
		if recipe.Arguments == nil {
			recipe.Arguments = map[string]string{}
		}

		maps.Copy(recipe.Arguments, args)
	}

	secrets, err := parseBuildSecrets(flags.secrets)
	if err != nil {
		return err
	}

	if len(secrets) > 0 {
		if recipe.Secrets == nil {
			recipe.Secrets = map[string]build.SecretSource{}
		}

		maps.Copy(recipe.Secrets, secrets)
	}

	return nil
}

// parseBuildArgs reads repeated --build-arg KEY=VALUE values.
func parseBuildArgs(pairs []string) (map[string]string, error) {
	args := make(map[string]string, len(pairs))

	for _, pair := range pairs {
		key, value, found := strings.Cut(pair, "=")
		if !found || strings.TrimSpace(key) == "" {
			return nil, &clierrors.CLIError{
				Message: "Invalid --build-arg value: it does not start with KEY=",
				Hint:    "Use --build-arg KEY=VALUE",
				Code:    clierrors.ExitUsage,
			}
		}

		args[strings.TrimSpace(key)] = value
	}

	return args, nil
}

// parseBuildSecrets reads repeated --secret id=ID,env=VAR|src=PATH values.
func parseBuildSecrets(specs []string) (map[string]build.SecretSource, error) {
	secrets := make(map[string]build.SecretSource, len(specs))

	for _, spec := range specs {
		id, src, ok := parseBuildSecret(spec)
		if !ok {
			return nil, &clierrors.CLIError{
				Message: "Invalid --secret value",
				Hint:    "Use --secret id=ID,env=VAR or --secret id=ID,src=PATH",
				Code:    clierrors.ExitUsage,
			}
		}

		secrets[id] = src
	}

	return secrets, nil
}

// parseBuildSecret parses one --secret value. Exactly one source is required.
func parseBuildSecret(spec string) (id string, src build.SecretSource, ok bool) {
	for field := range strings.SplitSeq(spec, ",") {
		key, value, found := strings.Cut(strings.TrimSpace(field), "=")
		value = strings.TrimSpace(value)

		if !found || value == "" {
			return "", build.SecretSource{}, false
		}

		switch strings.ToLower(key) {
		case "id":
			id = value
		case "env":
			src.Env = value
		case "src", "source":
			src.File = value
		default:
			return "", build.SecretSource{}, false
		}
	}

	if id == "" || (src.Env == "") == (src.File == "") {
		return "", build.SecretSource{}, false
	}

	return id, src, true
}
