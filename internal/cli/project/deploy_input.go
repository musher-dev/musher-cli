package project

import (
	"strconv"
	"strings"

	"github.com/musher-dev/musher-cli/internal/cli/source"
	"github.com/musher-dev/musher-cli/internal/config"
	"github.com/musher-dev/musher-cli/internal/deployspec"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/project"
	"github.com/musher-dev/musher-cli/internal/safeio"
	"github.com/musher-dev/musher-cli/internal/workflow"
)

// resolveDeployInput is the request to deploy the project here, or the image
// that --image names.
func resolveDeployInput(
	out *output.Writer,
	args []string,
	flags *deployFlags,
	cfg *config.Config,
) (*workflow.DeployInput, error) {
	if strings.TrimSpace(flags.image) != "" {
		return resolveImageInput(out, args, flags, cfg)
	}

	found, err := source.FindSource(".")
	if err != nil {
		return nil, err
	}

	if found.Project == "" {
		return nil, &clierrors.CLIError{
			Message: "Nothing to deploy",
			Hint:    "Run 'musher init' to write a project here, or pass --image",
			Code:    clierrors.ExitUsage,
		}
	}

	found.Warn(out)

	return resolveProjectInput(out, found.Project, args, flags, cfg)
}

// resolveImageInput is the request to deploy an image that exists, as the
// flags describe it. It is a complete request, so no document is read.
func resolveImageInput(
	out *output.Writer, args []string, flags *deployFlags, cfg *config.Config,
) (*workflow.DeployInput, error) {
	if strings.TrimSpace(flags.repository) != "" {
		return nil, &clierrors.CLIError{
			Message: "--repository says where to push a built image, and --image deploys one that exists",
			Hint:    "Leave out one of them",
			Code:    clierrors.ExitUsage,
		}
	}

	if found, err := source.FindSource("."); err == nil && found.Project != "" {
		out.Warning("Not using the project in %s: --image deploys an image without its documents", source.Shown(found.Project))
	}

	input := NewDeployInput(cfg)
	applyDeployFlags(input, flags)

	if flags.port > 0 {
		input.Endpoints = workflow.ServePort(flags.port)
	}

	if len(args) == 1 {
		input.Name = args[0]
	}

	if input.Name == "" {
		return nil, &clierrors.CLIError{
			Message: "No deployment name",
			Hint:    "Pass a name: musher deploy NAME --image ...",
			Code:    clierrors.ExitUsage,
		}
	}

	env, err := collectEnv(flags)
	if err != nil {
		return nil, err
	}

	if len(env) > 0 {
		input.Env = env
	}

	return input, nil
}

// NewDeployInput is the request to deploy an image before flags apply: the
// configured context and the defaults every deploy starts from.
func NewDeployInput(cfg *config.Config) *workflow.DeployInput {
	return &workflow.DeployInput{
		Kind:         deployspec.KindService,
		Replicas:     1,
		Environment:  cfg.Scope().Environment,
		Organization: cfg.Scope().Organization,
		Size:         cfg.DeploySize(),
	}
}

// resolveProjectInput is the request to deploy a project. Flags that say what
// its documents say are refused: a value in two places is how they disagree.
func resolveProjectInput(
	out *output.Writer, directory string, args []string, flags *deployFlags, cfg *config.Config,
) (*workflow.DeployInput, error) {
	for _, flag := range []struct {
		name, place string
		set         bool
	}{
		{"--port", "the endpoints of a component's spec.workload", flags.port > 0},
		{"--kind", "a component's spec.type", strings.TrimSpace(flags.kind) != ""},
	} {
		if flag.set {
			return nil, &clierrors.CLIError{
				Message: flag.name + " does not apply to a project",
				Hint:    "Set " + flag.place + " in " + source.Shown(directory) + ", or deploy an image without the project by passing --image",
				Code:    clierrors.ExitUsage,
			}
		}
	}

	loaded, err := source.OpenProject(out, directory)
	if err != nil {
		return nil, err
	}

	if loaded.ConfigOnly() {
		return nil, &clierrors.CLIError{
			Message: "The project in " + source.Shown(directory) + " has only its config.yaml, so there is nothing to deploy",
			Hint:    "Run 'musher init' where the app is to add it, or pass --image to deploy an image without the project",
			Code:    clierrors.ExitUsage,
		}
	}

	input := NewProjectInput(loaded, cfg)
	input.Project.Repository = strings.TrimSpace(flags.repository)

	applyDeployFlags(input, flags)

	if len(args) == 1 {
		input.Name = args[0]
	}

	input.Env, err = collectEnv(flags)
	if err != nil {
		return nil, err
	}

	if !flags.noBuild && input.Project.Repository == "" {
		if err := askRepositories(out, newInitPrompter(out), loaded, input.Project.DefaultRepository); err != nil {
			return nil, err
		}
	}

	return input, nil
}

// NewProjectInput is the request to deploy a project before flags apply. It
// asks for no replica count: a new deployment gets the platform's, and one
// that runs keeps its own.
func NewProjectInput(loaded *project.Project, cfg *config.Config) *workflow.DeployInput {
	return &workflow.DeployInput{
		Name:         loaded.Slug,
		Environment:  cfg.Scope().Environment,
		Organization: cfg.Scope().Organization,
		Project: &workflow.ProjectInput{
			Project:           loaded,
			DefaultRepository: cfg.BuildRepository(),
			DefaultSize:       cfg.DeploySize(),
		},
	}
}

// applyDeployFlags overlays the command line onto the request.
func applyDeployFlags(input *workflow.DeployInput, flags *deployFlags) {
	overlay := []struct {
		value  string
		target *string
	}{
		{flags.image, &input.Image},
		{flags.name, &input.Name},
		{flags.environment, &input.Environment},
		{flags.size, &input.Size},
		{strings.ToUpper(strings.TrimSpace(flags.kind)), &input.Kind},
	}

	for _, field := range overlay {
		if trimmed := strings.TrimSpace(field.value); trimmed != "" {
			*field.target = trimmed
		}
	}

	if flags.replicas > 0 {
		input.Replicas = flags.replicas
	}
}

// collectEnv merges --env-file and --env into one map, with --env winning.
func collectEnv(flags *deployFlags) (map[string]string, error) {
	env := map[string]string{}

	if path := strings.TrimSpace(flags.envFile); path != "" {
		data, err := safeio.ReadFile(path)
		if err != nil {
			return nil, clierrors.Wrap(clierrors.ExitConfig, "Cannot read the env file", err)
		}

		if err := parseEnvLines(string(data), env); err != nil {
			return nil, err
		}
	}

	for _, pair := range flags.envPairs {
		key, value, found := strings.Cut(pair, "=")
		if !found || strings.TrimSpace(key) == "" {
			return nil, &clierrors.CLIError{
				Message: "Invalid --env value: it does not start with KEY=",
				Hint:    "Use --env KEY=VALUE",
				Code:    clierrors.ExitUsage,
			}
		}

		env[strings.TrimSpace(key)] = value
	}

	return env, nil
}

// parseEnvLines reads a KEY=VALUE file, ignoring blanks and # comments.
func parseEnvLines(content string, env map[string]string) error {
	for index, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}

		key, value, found := strings.Cut(trimmed, "=")
		if !found || strings.TrimSpace(key) == "" {
			return &clierrors.CLIError{
				Message: "Invalid env file entry on line " + strconv.Itoa(index+1),
				Hint:    "Each line must be KEY=VALUE, blank, or a # comment",
				Code:    clierrors.ExitConfig,
			}
		}

		env[strings.TrimSpace(key)] = strings.Trim(strings.TrimSpace(value), `"'`)
	}

	return nil
}
