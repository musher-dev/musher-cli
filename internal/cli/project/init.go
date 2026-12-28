// Package project makes the commands that write, check, build and deploy a project.
package project

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/build/detect"
	"github.com/musher-dev/musher-cli/internal/cli/meta"
	"github.com/musher-dev/musher-cli/internal/cli/source"
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/config"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/project"
	"github.com/musher-dev/musher-cli/internal/session"
	"github.com/musher-dev/musher-cli/internal/wording"
	"github.com/musher-dev/musher-cli/internal/workflow"
)

// sizeTimeout bounds asking the platform which compute profile it recommends.
const sizeTimeout = 10 * time.Second

// initFlags holds the parsed command line for `musher init`.
type initFlags struct {
	name       string
	repository string
	dockerfile string
	buildpacks string
	kind       string
	port       int
	bare       bool
	force      bool
	dryRun     bool
	noPin      bool
}

// initDeps are init's side effects, injectable for tests.
type initDeps struct {
	prompter initPrompter
	// pin resolves an image tag to a digest-pinned reference.
	pin func(ctx context.Context, ref string) (string, error)
	// size names the compute profile of a new app. Nil leaves it out.
	size func(ctx context.Context) (string, error)
	// defaultRepository is the configured build.repository.
	defaultRepository string
	// buildpacksSet and kindSet report whether --buildpacks and --kind were
	// passed.
	buildpacksSet, kindSet bool
}

// NewInit makes `musher init`.
func NewInit() *cobra.Command {
	flags := &initFlags{}

	cmd := &cobra.Command{
		Use:   "init [dir]",
		Short: "Write a project's .musher/ directory",
		Long: `Make a directory a Musher project, by writing the documents it lacks:

  .musher/blueprint.yaml          what runs, and who can reach it
  .musher/components/<name>.yaml  how it is built, and the ports it serves
  .musher/config.yaml             the project's name, and where its image goes

The recipe comes from what is there. A Dockerfile is built with it; an app
without one is built with Cloud Native Buildpacks, with the builder pinned to a
digest. It is written out in full, so 'musher build' and 'musher deploy' never
have to guess. --bare writes only config.yaml, for a repository that has
documents of its own. The same is written where there is nothing to build yet:
run this again once there is an app.

A file that exists is left alone, so running this again changes nothing, and an
interrupted run can be repeated. --force replaces the three files above and no
others.

A musher.yaml is converted: deploying the project updates the same app. The
file stays where it is, and what the documents cannot hold is listed. A public
endpoint gets the readiness probe that the platform asks for. Nothing reads the
file any more, so delete it once you have checked them.

The app gets the compute profile 'musher deploy' would pick: your deploy.size
setting, or else the one Musher recommends. Offline it is left out. What is left
out is listed, and 'musher validate' asks for it.

The image repository is optional. Without one, 'musher build' and
'musher deploy' ask for it.

stdout has a line for each file, with what became of it: found, created or
replaced. Everything else goes to stderr.`,
		Example: `  # Detect how the app here is built, and write its project
  musher init

  # Say where its image goes, and which Dockerfile builds it
  musher init --repository ghcr.io/acme/api --dockerfile docker/api.Dockerfile

  # See the files without writing them
  musher init --dry-run

  # Only mark the repository as a project
  musher init --bare --name catalog`,
		Args:        meta.ArgumentsOf("[dir]"),
		Annotations: meta.Calls("list_compute_profiles"),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runInit(cmd, args, flags)
		},
	}

	set := cmd.Flags()
	set.StringVar(&flags.name, "name", "", "Project name, which its app is deployed under (default: the directory name)")
	set.StringVar(&flags.repository, "repository", "", "Image repository to push to, written to config.yaml")
	set.IntVar(&flags.port, "port", 0, "Port a SERVICE listens on (default: 8080)")
	set.StringVar(&flags.dockerfile, "dockerfile", "", "Build with this Dockerfile")
	set.StringVar(&flags.buildpacks, "buildpacks", "", "Build with Cloud Native Buildpacks, optionally naming the builder")
	set.Lookup("buildpacks").NoOptDefVal = detect.DefaultBuilder
	set.StringVar(&flags.kind, "kind", client.ComponentTypeService, "Workload kind: SERVICE, WORKER, JOB")
	set.BoolVar(&flags.bare, "bare", false, "Write only config.yaml")
	set.BoolVar(&flags.force, "force", false, "Replace the files that init writes when they exist")
	set.BoolVar(&flags.dryRun, "dry-run", false, "Print the files, and write nothing")
	set.BoolVar(&flags.noPin, "no-pin", false, "Write the buildpacks builder tag without resolving it to a digest")

	return cmd
}

func runInit(cmd *cobra.Command, args []string, flags *initFlags) error {
	out := output.FromContext(cmd.Context())
	cfg := config.FromContext(cmd.Context())

	dir := "."
	if len(args) == 1 {
		dir = args[0]
	}

	return executeInit(cmd.Context(), out, dir, flags, &initDeps{
		prompter:          newInitPrompter(out),
		pin:               detect.PinImage,
		size:              InitialSize(cfg),
		defaultRepository: cfg.BuildRepository(),
		buildpacksSet:     cmd.Flags().Changed("buildpacks"),
		kindSet:           cmd.Flags().Changed("kind"),
	})
}

// executeInit decides which documents the directory lacks, writes them, and
// checks the project they make.
func executeInit(ctx context.Context, out *output.Writer, dir string, flags *initFlags, deps *initDeps) error {
	recipeFlags := recipeFlagsOf(flags, deps)

	if flags.bare && (len(recipeFlags) > 0 || strings.TrimSpace(flags.repository) != "") {
		return &clierrors.CLIError{
			Message: "--bare writes only config.yaml, so nothing uses the flags that describe an app",
			Hint:    "Leave out --bare, or keep only --name, --force and --dry-run with it",
			Code:    clierrors.ExitUsage,
		}
	}

	opened, err := workflow.OpenInit(workflow.InitOptions{
		Directory: dir, Name: flags.name, Repository: flags.repository, Bare: flags.bare, Force: flags.force,
	})
	if err != nil {
		return InitFailure(err)
	}

	if opened.Converts != "" && len(recipeFlags) > 0 {
		return &clierrors.CLIError{
			Message: strings.Join(recipeFlags, ", ") + " would change what " + source.Shown(opened.Converts) + " says",
			Hint:    "Run 'musher init' without them, then change the documents it writes",
			Code:    clierrors.ExitUsage,
		}
	}

	if len(recipeFlags) == 0 && !deps.kindSet {
		if waitErr := WaitForApp(opened, dir); waitErr != nil {
			return waitErr
		}
	}

	if nameErr := initName(out, opened, deps.prompter); nameErr != nil {
		return nameErr
	}

	var app *workflow.ScaffoldInput
	if opened.NeedsRecipe() {
		if app, err = initApp(ctx, out, dir, flags, deps); err != nil {
			return err
		}
	} else if len(recipeFlags) > 0 {
		out.Muted("Not using %s: the project has its component already", strings.Join(recipeFlags, ", "))
	}

	initSize(ctx, out, opened, deps)

	planned, err := opened.Files(app)
	if err != nil {
		return InitFailure(err)
	}

	statuses, err := project.Write(dir, planned.Files, project.WriteOptions{Replace: flags.force, DryRun: flags.dryRun})
	if err != nil {
		return InitFailure(err)
	}

	if answerErr := writeInitAnswer(out, dir, opened, planned, statuses, flags.dryRun); answerErr != nil {
		return answerErr
	}

	renderInitSummary(out, opened, planned, flags, deps.defaultRepository)

	if flags.dryRun {
		return nil
	}

	return checkWritten(out, dir)
}

// initSize gives a new app its compute profile. Offline, it warns and leaves the
// profile out rather than failing: the files are still useful.
func initSize(ctx context.Context, out *output.Writer, opened *workflow.ProjectInit, deps *initDeps) {
	if !opened.NeedsSize() || deps.size == nil {
		return
	}

	size, err := deps.size(ctx)
	if err != nil {
		out.Warning("Could not ask Musher which compute profile it recommends, so none is written (%v)", err)

		return
	}

	opened.Size = size
	out.Info("Compute: %s. Change compute.profile in %s for another", size, project.BlueprintFile)
}

// InitialSize names the compute profile that deploy would run a new app on: the
// deploy.size setting, or else the one the platform recommends. Asking for it
// takes no login, and gives up before anyone minds.
func InitialSize(cfg *config.Config) func(context.Context) (string, error) {
	return func(ctx context.Context) (string, error) {
		if size := cfg.DeploySize(); size != "" {
			return size, nil
		}

		askCtx, cancel := context.WithTimeout(ctx, sizeTimeout)
		defer cancel()

		return session.NewPublicAPIClient(cfg.APIURL()).GetRecommendedComputeProfile(askCtx)
	}
}

// WaitForApp leaves the app out of a new project when the directory holds
// nothing to build: a recipe for it would be a guess.
func WaitForApp(opened *workflow.ProjectInit, dir string) error {
	if !opened.IsNew() {
		return nil
	}

	det, err := detect.Detect(dir)
	if err != nil {
		return clierrors.Wrap(clierrors.ExitUsage, "Cannot inspect the project", err)
	}

	if det.Empty() {
		opened.WaitForApp()
	}

	return nil
}

// recipeFlagsOf are the flags on the command line that describe a component.
func recipeFlagsOf(flags *initFlags, deps *initDeps) []string {
	var set []string

	for _, flag := range []struct {
		name string
		set  bool
	}{
		{"--dockerfile", strings.TrimSpace(flags.dockerfile) != ""},
		{"--buildpacks", deps.buildpacksSet},
		{"--kind", flags.kind != "" && !strings.EqualFold(flags.kind, client.ComponentTypeService)},
		{"--port", flags.port != 0},
	} {
		if flag.set {
			set = append(set, flag.name)
		}
	}

	return set
}

// InitFailure maps an error about the directory or the flags onto the CLI's
// error contract.
func InitFailure(err error) error {
	var invalid *workflow.InvalidAppError
	if errors.As(err, &invalid) {
		return clierrors.Wrap(clierrors.ExitInvalidSpec, "Cannot convert "+source.Shown(invalid.Path), invalid.Err).
			WithHint("Fix the file and run 'musher init' again, or move it away to start afresh")
	}

	var unusable *project.PathError
	if errors.As(err, &unusable) {
		return &clierrors.CLIError{
			Message: source.Shown(unusable.Path) + " " + unusable.Reason,
			Hint:    "Nothing was written. Mend it, or move it away, and run 'musher init' again",
			Code:    clierrors.ExitUsage,
		}
	}

	var usage *workflow.UsageError
	if errors.As(err, &usage) {
		return &clierrors.CLIError{
			Message: "Cannot write the project: " + usage.Error(),
			Hint:    "Nothing was written. Run 'musher init --help' for what the flags accept",
			Code:    clierrors.ExitUsage,
		}
	}

	return clierrors.Wrap(clierrors.ExitGeneral, "Cannot write the project", err).
		WithHint("Run 'musher init' again: it keeps what is there")
}

// initName settles the project's name, asking when the directory's does not
// say what it should be.
func initName(out *output.Writer, opened *workflow.ProjectInit, prompter initPrompter) error {
	if opened.Slug != "" {
		if opened.DirectoryName != "" && opened.DirectoryName != opened.Slug {
			out.Info("Named the project %s, from the directory %s. Pass --name for another", opened.Slug, wording.Printable(opened.DirectoryName))
		}

		return nil
	}

	if prompter == nil {
		return &clierrors.CLIError{
			Message: "The directory name " + strconv.Quote(opened.DirectoryName) + " does not make a project name",
			Hint:    "Pass --name with 2 to 63 lowercase letters, digits and hyphens, starting with a letter",
			Code:    clierrors.ExitUsage,
		}
	}

	answer, err := prompter.Input("Project name (lowercase letters, digits and hyphens)", "")
	if err != nil {
		return clierrors.Wrap(clierrors.ExitGeneral, "Could not read the name", err)
	}

	opened.Slug = strings.TrimSpace(answer)

	return nil
}
