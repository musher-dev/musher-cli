package project

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strings"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/build"
	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/cli/meta"
	"github.com/musher-dev/musher-cli/internal/config"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/workflow"
)

// progressQuiet is the --progress value that draws nothing.
const progressQuiet = "quiet"

// buildFlags holds the parsed command line for `musher build`.
type buildFlags struct {
	repository   string
	tag          string
	platform     string
	dockerfile   string
	builder      string
	progress     string
	buildkitHost string
	buildArgs    []string
	secrets      []string
}

// NewBuild makes `musher build`.
func NewBuild() *cobra.Command {
	flags := &buildFlags{}

	cmd := &cobra.Command{
		Use:   "build [dir]",
		Short: "Build and push a project's images",
		Long: `Build container images from a project's recipes and push them.

A project is a .musher/ directory, found from the current directory up to the
root of the git repository. Every component there with a build and no source is
built, from the directory that holds .musher/. 'musher init' writes a project,
and converts a musher.yaml.

A recipe is the build of a workload: a Dockerfile (built with BuildKit) or a
Cloud Native Buildpacks builder. Flags override the recipe's fields for one
run, when there is one image to build. Without a recipe, pass --dockerfile or
--builder for a one-off build; the recipe is never guessed.

An image goes to --repository, else to spec.images of the project's
config.yaml, else to the build.repository setting. On a terminal, build asks
for the repository of a project that names none. A project's build secret is
read from the environment variable named as its ID, unless --secret says
otherwise.

stdout carries only each pushed reference (repository:tag@sha256:...) on its
own line, so the result can be fed straight to a deploy. Progress goes to
stderr.`,
		Example: `  # Build and push the images of the project
  musher build

  # Build, then deploy exactly that digest
  musher deploy web --port 8080 --image "$(musher build -q)"

  # One-off Dockerfile build
  musher build --dockerfile Dockerfile --repository ghcr.io/acme/web

  # Pass a build argument and a secret from the environment
  musher build --build-arg NODE_ENV=production --secret id=NPM_TOKEN,env=NPM_TOKEN`,
		Args:        meta.ArgumentsOf("[dir]"),
		Annotations: meta.Calls(),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runBuild(cmd, args, flags)
		},
	}

	set := cmd.Flags()
	set.StringVar(&flags.repository, "repository", "", "Image repository to push to (overrides the project and build.repository)")
	set.StringVar(&flags.tag, "tag", "", "Image tag (default: the git commit, or a timestamp)")
	set.StringVar(&flags.platform, "platform", "", "Target platform as os/arch (default: build.platform, linux/amd64)")
	set.StringVar(&flags.dockerfile, "dockerfile", "", "Build with this Dockerfile, relative to the context")
	set.StringVar(&flags.builder, "builder", "", "Build with this Cloud Native Buildpacks builder image")
	set.StringArrayVar(&flags.buildArgs, "build-arg", nil, "Build argument as KEY=VALUE (repeatable)")
	set.StringArrayVar(&flags.secrets, "secret", nil, "Build secret as id=ID,env=VAR or id=ID,src=PATH (repeatable)")
	set.StringVar(&flags.progress, "progress", "auto", "Progress output: auto, plain, tty or quiet")
	set.StringVar(&flags.buildkitHost, "buildkit-host", "", "Standalone buildkitd address (default: build.buildkit_host, or Docker)")

	return cmd
}

// runBuild resolves the recipe, then builds under a SIGINT-cancelable context:
// unlike a deployment, a build is local work, and Ctrl-C should stop it.
func runBuild(cmd *cobra.Command, args []string, flags *buildFlags) error {
	out := output.FromContext(cmd.Context())
	cfg := config.FromContext(cmd.Context())

	builds, err := resolveBuilds(out, args, flags, cfg)
	if err != nil {
		return err
	}

	engine, err := buildEngine(out, cfg, flags.buildkitHost, flags.progress)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt)
	defer stop()

	return executeBuilds(ctx, out, builds, engine)
}

// buildEngine returns the engine that draws BuildKit/pack progress on stderr,
// or nothing at all in --quiet and --json modes.
func buildEngine(out *output.Writer, cfg *config.Config, host, mode string) (workflow.BuildEngine, error) {
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode == "" {
		mode = "auto"
	}

	switch mode {
	case "auto", "plain", "tty", progressQuiet:
	default:
		return nil, &clierrors.CLIError{
			Message: "Unknown --progress value " + mode,
			Hint:    "Use --progress auto, plain, tty or quiet",
			Code:    clierrors.ExitUsage,
		}
	}

	progress := out.Err
	if out.Quiet || out.JSON || mode == progressQuiet {
		progress = nil
	}

	if strings.TrimSpace(host) == "" {
		host = cfg.BuildKitHost()
	}

	return engineFor(build.Options{BuildKitAddress: host, Progress: progress, ProgressMode: mode}), nil
}

// engineFor adapts build.New to the workflow's engine signature.
//
//nolint:gocritic // hugeParam: options are captured once per command.
func engineFor(opts build.Options) workflow.BuildEngine {
	return func(recipe build.Recipe) (build.Builder, error) {
		return build.New(recipe, opts)
	}
}

// namedBuild is one image to build. component is the project's component it
// is for, or empty when it is not a project's.
type namedBuild struct {
	component string
	input     workflow.BuildInput
}

// executeBuilds runs the builds in turn and writes an answer for each. It
// checks them all first, so that a build which cannot work is refused before
// another is pushed.
func executeBuilds(ctx context.Context, out *output.Writer, builds []namedBuild, engine workflow.BuildEngine) error {
	if len(builds) > 1 {
		for i := range builds {
			if err := workflow.CheckBuild(ctx, builds[i].input, workflow.BuildOptions{}); err != nil {
				return BuildFailure(&workflow.UsageError{Err: clierrors.Errorf("%s: %w", builds[i].component, err)}, "build")
			}
		}
	}

	for i := range builds {
		if err := executeBuild(ctx, out, &builds[i], engine); err != nil {
			return err
		}
	}

	return nil
}

// executeBuild runs one build and writes the answer.
func executeBuild(ctx context.Context, out *output.Writer, wanted *namedBuild, engine workflow.BuildEngine) error {
	if !out.Quiet && !out.JSON {
		what := ""
		if wanted.component != "" {
			what = wanted.component + ", to push to "
		}

		out.Muted("Building %s%s for %s", what, wanted.input.Recipe.Repository, platformOrDefault(wanted.input.Platform))
	}

	result, err := workflow.Build(ctx, wanted.input, workflow.BuildOptions{Engine: engine})
	if err != nil {
		return BuildFailure(err, "build")
	}

	return writeBuildAnswer(out, wanted.component, &result)
}

func platformOrDefault(platform string) string {
	if strings.TrimSpace(platform) == "" {
		return build.DefaultPlatform
	}

	return platform
}

// buildPayload is the JSON object `musher build --json` writes for each image.
type buildPayload struct {
	// Component is the project's component the image is for. It is absent when
	// the recipe is not a project's.
	Component    string `json:"component,omitempty"`
	Ref          string `json:"ref"`
	Repository   string `json:"repository"`
	Tag          string `json:"tag"`
	Digest       string `json:"digest"`
	Platform     string `json:"platform"`
	RecipeDigest string `json:"recipeDigest"`
	DurationMS   int64  `json:"durationMs"`
}

// writeBuildAnswer writes the pushed reference, or one JSON line. It writes
// even under --quiet: the reference is the answer, not narration.
func writeBuildAnswer(out *output.Writer, component string, result *build.Result) error {
	if !out.JSON {
		fmt.Fprintln(out.Out, result.Ref)

		return nil
	}

	return kit.WriteJSONLine(out, buildPayload{
		Component:    component,
		Ref:          result.Ref,
		Repository:   result.Repository,
		Tag:          result.Tag,
		Digest:       result.Digest,
		Platform:     result.Platform,
		RecipeDigest: result.RecipeDigest,
		DurationMS:   result.Duration.Milliseconds(),
	})
}

// BuildFailure maps a workflow build error onto the CLI's error contract. It
// returns nil when err is not a build error. command names the verb for the
// usage hint.
func BuildFailure(err error, command string) error {
	var usageErr *workflow.UsageError
	if errors.As(err, &usageErr) {
		return &clierrors.CLIError{
			Message: usageErr.Error(),
			Hint:    "Run 'musher " + command + " --help' for the accepted forms",
			Code:    clierrors.ExitUsage,
		}
	}

	var buildErr *workflow.BuildError
	if !errors.As(err, &buildErr) {
		return clierrors.Wrap(clierrors.ExitExecution, "Build failed", err)
	}

	switch buildErr.Reason {
	case workflow.BuildCanceled:
		return &clierrors.CLIError{Message: "Build canceled", Code: clierrors.ExitInterrupted}
	case workflow.BuildUnreachable:
		return clierrors.Wrap(clierrors.ExitExecution, "Cannot reach the image builder", buildErr.Err).
			WithHint("Run 'musher doctor' to check Docker and BuildKit")
	case workflow.BuildPushDenied:
		return clierrors.Wrap(clierrors.ExitExecution, "The registry refused the push", buildErr.Err).
			WithHint("Run 'docker login " + buildErr.Host + "', then try again")
	default:
		return clierrors.Wrap(clierrors.ExitExecution, "Build failed", buildErr.Err)
	}
}
