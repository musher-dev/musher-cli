package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/build"
	"github.com/musher-dev/musher-cli/internal/build/detect"
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/config"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/project"
	"github.com/musher-dev/musher-cli/internal/prompt"
	"github.com/musher-dev/musher-cli/internal/workflow"
)

const (
	// defaultServicePort is the port a SERVICE is assumed to listen on when
	// nobody says otherwise.
	defaultServicePort = workflow.DefaultServicePort
	// pinTimeout bounds resolving the buildpacks builder to a digest.
	pinTimeout = 20 * time.Second
	// sizeTimeout bounds asking the platform which compute profile it
	// recommends.
	sizeTimeout = 10 * time.Second
)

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

func newInitCmd() *cobra.Command {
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
		Args:        cobra.MaximumNArgs(1),
		Annotations: calls("list_compute_profiles"),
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
		size:              initialSize(cfg),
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
		return initFailure(err)
	}

	if opened.Converts != "" && len(recipeFlags) > 0 {
		return &clierrors.CLIError{
			Message: strings.Join(recipeFlags, ", ") + " would change what " + shown(opened.Converts) + " says",
			Hint:    "Run 'musher init' without them, then change the documents it writes",
			Code:    clierrors.ExitUsage,
		}
	}

	if len(recipeFlags) == 0 && !deps.kindSet {
		if waitErr := waitForApp(opened, dir); waitErr != nil {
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
		return initFailure(err)
	}

	statuses, err := project.Write(dir, planned.Files, project.WriteOptions{Replace: flags.force, DryRun: flags.dryRun})
	if err != nil {
		return initFailure(err)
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

	size, err := sizeOf(ctx, deps.size)
	if err != nil {
		out.Warning("Could not ask Musher which compute profile it recommends, so none is written (%v)", err)

		return
	}

	opened.Size = size
	out.Info("Compute: %s. Change compute.profile in %s for another", size, project.BlueprintFile)
}

// initialSize names the compute profile that deploy would run a new app on: the
// deploy.size setting, or else the one the platform recommends. Asking for it
// takes no login.
func initialSize(cfg *config.Config) func(context.Context) (string, error) {
	return func(ctx context.Context) (string, error) {
		if size := cfg.DeploySize(); size != "" {
			return size, nil
		}

		return newPublicAPIClient(cfg.APIURL()).GetRecommendedComputeProfile(ctx)
	}
}

// sizeOf asks for the compute profile, and gives up before anyone minds.
func sizeOf(ctx context.Context, size func(context.Context) (string, error)) (string, error) {
	sizeCtx, cancel := context.WithTimeout(ctx, sizeTimeout)
	defer cancel()

	return size(sizeCtx)
}

// checkWritten checks the project init has left, and says what to do next.
func checkWritten(out *output.Writer, dir string) error {
	written, err := openProject(out, filepath.Join(dir, project.Directory))
	if err != nil {
		return err
	}

	if out.JSON {
		return nil
	}

	if len(written.Unfinished) > 0 {
		out.Info("Still to add before 'musher validate' accepts the project:")
	}

	for i := range written.Unfinished {
		out.Muted("  %s", problem(&written.Unfinished[i]))
	}

	if next := nextCommands(written); next != "" {
		out.Muted("Next: %s", next)
	}

	return nil
}

// nextCommands says which commands have something to do with a project, or ""
// when none has.
func nextCommands(source *project.Project) string {
	builds, deploys := workflow.HasBuilds(source), workflow.HasNodes(source)

	switch {
	case builds && deploys:
		return "'musher build' to build and push, or 'musher deploy' to build and deploy"
	case builds:
		return "'musher build' to build and push"
	case deploys:
		return "'musher deploy' to deploy. No component has a recipe, so there is nothing to build"
	default:
		return ""
	}
}

// waitForApp leaves the app out of a new project when the directory holds
// nothing to build: a recipe for it would be a guess.
func waitForApp(opened *workflow.ProjectInit, dir string) error {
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

// initFailure maps an error about the directory or the flags onto the CLI's
// error contract.
func initFailure(err error) error {
	var invalid *workflow.InvalidAppError
	if errors.As(err, &invalid) {
		return clierrors.Wrap(clierrors.ExitInvalidSpec, "Cannot convert "+shown(invalid.Path), invalid.Err).
			WithHint("Fix the file and run 'musher init' again, or move it away to start afresh")
	}

	var unusable *project.PathError
	if errors.As(err, &unusable) {
		return &clierrors.CLIError{
			Message: shown(unusable.Path) + " " + unusable.Reason,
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
			out.Info("Named the project %s, from the directory %s. Pass --name for another", opened.Slug, printable(opened.DirectoryName))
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
		pinCtx, cancel := context.WithTimeout(ctx, pinTimeout)
		defer cancel()

		pinned, err := deps.pin(pinCtx, builder)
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
		return defaultServicePort, nil
	}

	answer, err := prompter.Input("Port the app listens on", strconv.Itoa(defaultServicePort))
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

// initPayload is the single JSON object `musher init --json` writes.
type initPayload struct {
	Slug   string `json:"slug"`
	DryRun bool   `json:"dryRun"`
	// ConvertedFrom is the musher.yaml whose app the documents describe.
	ConvertedFrom string     `json:"convertedFrom,omitempty"`
	Files         []initFile `json:"files"`
	// Lost says what musher.yaml set that the documents cannot hold.
	Lost []string `json:"lost,omitempty"`
	// Notes say what is left to do.
	Notes []string `json:"notes,omitempty"`
}

type initFile struct {
	Path   string              `json:"path"`
	Status project.WriteStatus `json:"status"`
	// Content is there in a dry run, for a file that would be written.
	Content string `json:"content,omitempty"`
}

// writeInitAnswer says what became of each file: a line for each, or one JSON
// line. A dry run prints the files themselves.
func writeInitAnswer(
	out *output.Writer, dir string, opened *workflow.ProjectInit, planned *workflow.InitFiles,
	statuses []project.WriteStatus, dryRun bool,
) error {
	payload := initPayload{Slug: opened.Slug, DryRun: dryRun, Lost: planned.Lost, Notes: planned.Notes, Files: []initFile{}}
	if opened.Converts != "" {
		payload.ConvertedFrom = shown(opened.Converts)
	}

	for i := range planned.Files {
		file := initFile{Path: shown(filepath.Join(dir, filepath.FromSlash(planned.Files[i].Path))), Status: statuses[i]}
		if dryRun && file.Status != project.StatusFound {
			file.Content = string(planned.Files[i].Content)
		}

		payload.Files = append(payload.Files, file)
	}

	if out.JSON {
		return writeJSONLine(out, payload)
	}

	for i, file := range payload.Files {
		switch {
		case !dryRun:
			fmt.Fprintf(out.Out, "%-8s %s\n", file.Status, file.Path)
		case file.Content == "":
			fmt.Fprintf(out.Out, "# %s: %s\n", file.Path, file.Status)
		default:
			fmt.Fprintf(out.Out, "# %s: would be %s\n%s", file.Path, file.Status, file.Content)
		}

		if dryRun && i < len(payload.Files)-1 {
			fmt.Fprintln(out.Out)
		}
	}

	return nil
}

// renderInitSummary tells the rest on stderr.
func renderInitSummary(
	out *output.Writer, opened *workflow.ProjectInit, planned *workflow.InitFiles, flags *initFlags, repository string,
) {
	if out.JSON {
		return
	}

	for _, note := range planned.Notes {
		out.Warning("%s", note)
	}

	if len(planned.Lost) > 0 {
		out.Warning("The project does not hold everything that %s sets:", shown(opened.Converts))

		for _, lost := range planned.Lost {
			out.Muted("  %s", lost)
		}
	}

	switch {
	case flags.dryRun:
		out.Muted("Nothing was written")

		return
	case opened.Converts != "":
		out.Info("Converted %s. Nothing reads it any more: check the new files, then delete it", shown(opened.Converts))
	case opened.Unread != "" && flags.bare:
		out.Warning("%s was not converted, and nothing reads it any more: run 'musher init' without --bare to convert it", shown(opened.Unread))
	case opened.Unread != "":
		out.Warning("Nothing reads %s any more: delete it", shown(opened.Unread))
	}

	if opened.NeedsRecipe() && strings.TrimSpace(flags.repository) == "" {
		if repository == "" {
			out.Muted("No image repository yet: 'musher build' and 'musher deploy' ask for it. To state it, set spec.images in config.yaml")
		} else {
			out.Muted("The image goes to %s, from your build.repository setting. To state it for everyone, set spec.images in config.yaml", repository)
		}
	}
}
