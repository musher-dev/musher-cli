package main

import (
	"context"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/build"
	"github.com/musher-dev/musher-cli/internal/build/registry"
	"github.com/musher-dev/musher-cli/internal/config"
	"github.com/musher-dev/musher-cli/internal/deployspec"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/platform"
	"github.com/musher-dev/musher-cli/internal/project"
	"github.com/musher-dev/musher-cli/internal/prompt"
	"github.com/musher-dev/musher-cli/internal/safeio"
	"github.com/musher-dev/musher-cli/internal/workflow"
)

// exitInterrupted is the conventional shell code for a process killed by
// SIGINT (128 + 2). It is not in internal/errors because it is not a Musher
// exit code: it is the shell's.
const exitInterrupted = clierrors.ExitInterrupted

// doubleInterruptWindow is how quickly a second Ctrl-C means "stop pretending
// to be graceful".
const doubleInterruptWindow = 2 * time.Second

// waitTargets maps the --wait-for vocabulary onto the workflow's target.
var waitTargets = map[string]platform.WaitTarget{
	"ready": platform.WaitReady,
	"url":   platform.WaitURL,
}

// deployFlags holds the parsed command line for `musher deploy`.
type deployFlags struct {
	paramFlags

	image         string
	listing       string
	blueprint     string
	revision      int
	name          string
	repository    string
	environment   string
	kind          string
	size          string
	waitFor       string
	envPairs      []string
	envFile       string
	port          int
	replicas      int
	detach        bool
	watch         bool
	yes           bool
	force         bool
	noBuild       bool
	platform      string
	tag           string
	timeout       time.Duration
	degradedGrace time.Duration
}

func newDeployCmd() *cobra.Command {
	flags := &deployFlags{}

	cmd := &cobra.Command{
		Use:   "deploy [name]",
		Short: "Deploy a project, an image, a catalog app or a blueprint",
		Long: `Deploy a project, a container image, an app from the catalog or a blueprint.

With no --image, the project around the current directory is deployed: the
documents in the nearest .musher/, looking no further up than the root of the
git repository. They are checked first, as 'musher validate' does. Each
component with a build and no source is built and pushed, and then the
components, the blueprint and the deployment are published. They take their
names from the project's, so deploying again updates the same app.

'musher init' writes a project, and converts a musher.yaml. With --image, that
image is deployed as the flags describe it, and no project is read.

With --listing, an app from the catalog is deployed as it is. 'musher listing list'
finds one, and 'musher listing get' says what it needs and costs. With --blueprint,
it is one of your organization's own: its newest published version, or --revision.

Both deploy under their own name unless you give one, and always make a new
deployment: a name in use is refused, and 'musher deployment update' changes the one
there is. What they need from you is asked for on a terminal, or given with --param,
and a secret with --param-file. A model or a database connection cannot be given
here: the app uses the one set up for the organization, and is refused without it.

For a project, --env, --size and --repository apply when it has one component,
and --port and --kind are in its documents. --env gives a value to the input
that sets the variable: to the blueprint's parameter when one supplies it, so
that a secret never enters a document. A parameter that must have a value and
has none is refused before anything is built.

The deployment name is the natural key: deploying the same name again updates
the existing deployment in place, keeping its id, its timeline, and its URL.
An unchanged project is a no-op; --force rolls the deployment anyway.

The deployment runs the exact digest that was built. --no-build builds nothing,
and refuses a project that has something to build.

The documents are validated by the platform before anything is written, and
published as new revisions only when something changed. The platform numbers
the revisions: a revision written in a project's document is not used.`,
		Example: `  # Deploy an image directly
  musher deploy api --image ghcr.io/acme/api:v1.4.2 --port 8080

  # Deploy the project, building its images first
  musher deploy

  # Give a project's parameter its secret value
  musher deploy --env API_KEY="$API_KEY"

  # Deploy an app from the catalog
  musher deploy --listing n8n
  musher deploy --listing n8n --param-file adminPassword=./password.txt

  # Deploy your organization's own blueprint
  musher deploy shop-staging --blueprint shop --environment staging

  # Submit and return immediately
  musher deploy api --image ghcr.io/acme/api:v1.4.2 --detach

  # Machine-readable, one object on stdout
  musher deploy --json | jq -r '.url'`,
		Args: argumentsOf("[name]"),
		Annotations: calls(
			"list_organizations", "list_environments", "list_compute_profiles", "list_registry_credentials",
			"validate_component", "list_components", "create_component", "list_component_versions",
			"get_component_version", "create_component_version", "replace_component_version", "publish_component_version",
			"list_blueprints", "create_blueprint", "list_blueprint_versions", "get_blueprint_version",
			"create_blueprint_version", "replace_blueprint_version", "publish_blueprint_version",
			"get_blueprint", "get_catalog_listing", "get_catalog_listing_by_slug", "get_catalog_listing_cost_estimate", "get_blueprint_version_deploy_form",
			"get_deployment_by_name", "deploy_blueprint", "clone_deployment_from_listing", "update_deployment",
			"redeploy_deployment", "get_deployment", "list_deployment_replicas", "list_deployment_endpoints",
			"list_deployment_activity", "mint_deployment_events_ticket",
		),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runDeploy(cmd, args, flags)
		},
	}

	registerDeployFlags(cmd, flags)

	return cmd
}

func registerDeployFlags(cmd *cobra.Command, flags *deployFlags) {
	set := cmd.Flags()

	set.StringVar(&flags.image, "image", "", "Container image to run (a digest or version tag is recommended)")
	set.StringVar(&flags.listing, "listing", "", "App in the catalog to deploy, such as n8n")
	set.StringVar(&flags.blueprint, "blueprint", "", "Blueprint of the organization to deploy")
	set.IntVar(&flags.revision, "revision", 0, "Version of the blueprint (default: the newest that is published)")
	flags.register(set)
	set.StringVar(&flags.name, "name", "", "Deployment name (defaults to the positional argument, or the project)")
	set.StringVar(&flags.repository, "repository", "", "Image repository to push the built image to (overrides the project)")
	set.StringVar(&flags.environment, "environment", "", "Environment to deploy into (default: the default STANDARD one)")
	set.StringVar(&flags.kind, "kind", "", "Workload kind: SERVICE, WORKER, JOB")
	set.StringVar(&flags.size, "size", "", "Compute profile for the workload")
	set.IntVar(&flags.port, "port", 0, "Container port to serve (sets the endpoint's targetPort)")
	set.IntVar(&flags.replicas, "replicas", 0, "Number of replicas to run")
	set.StringArrayVarP(&flags.envPairs, "env", "e", nil, "Environment variable as KEY=VALUE (repeatable)")
	set.StringVar(&flags.envFile, "env-file", "", "File of KEY=VALUE environment variables")
	set.BoolVar(&flags.detach, "detach", false, "Submit the deployment and return immediately")
	set.BoolVar(&flags.watch, "watch", true, "Follow the deployment until it settles")
	set.DurationVar(&flags.timeout, "timeout", 0, "How long to watch before giving up (default: 15m)")
	set.DurationVar(&flags.degradedGrace, "degraded-grace", 0,
		"How long a running deployment may stay degraded (a replica unready or failed) before it is a failure (default: 1m)")
	set.StringVar(&flags.waitFor, "wait-for", "ready", "Success condition: ready or url")
	set.BoolVarP(&flags.yes, "yes", "y", false, "Do not ask for confirmation")
	set.BoolVar(&flags.force, "force", false, "Roll the deployment even when nothing changed")
	set.BoolVar(&flags.noBuild, "no-build", false, "Do not build from a recipe")
	set.StringVar(&flags.platform, "platform", "", "Platform to build for as os/arch (default: build.platform, linux/amd64)")
	set.StringVar(&flags.tag, "tag", "", "Tag for the built image (default: the git commit, or a timestamp)")
}

// runDeploy is the whole command: resolve intent, confirm, run, report.
func runDeploy(cmd *cobra.Command, args []string, flags *deployFlags) error {
	flags.listing, flags.blueprint = strings.TrimSpace(flags.listing), strings.TrimSpace(flags.blueprint)

	if err := flags.checkSource(cmd); err != nil {
		return err
	}

	if flags.listing != "" || flags.blueprint != "" {
		return runDeployApp(cmd, args, flags)
	}

	out := output.FromContext(cmd.Context())
	cfg := config.FromContext(cmd.Context())

	input, err := resolveDeployInput(out, args, flags, cfg)
	if err != nil {
		return err
	}

	opts, err := deployOptions(cmd, flags, cfg)
	if err != nil {
		return err
	}

	if input.Project != nil && !flags.noBuild {
		opts.Build = deployBuildOptions(flags, cfg)
	}

	opts.ImageIsPublic = registry.IsPublic

	if confirmErr := confirmDeploy(out, input, flags.yes); confirmErr != nil {
		return confirmErr
	}

	api, err := requireAuthFromContext(cmd.Context())
	if err != nil {
		return err
	}

	return executeDeploy(cmd.Context(), out, api, input, opts)
}

// executeDeploy runs the workflow under an interrupt guard and reports.
func executeDeploy(
	ctx context.Context,
	out *output.Writer,
	api workflow.DeployAPI,
	input *workflow.DeployInput,
	opts workflow.DeployOptions,
) error {
	watchCtx, guard, stop := watchWithInterrupt(ctx, out, input.Name)
	defer stop()

	reporter := &buildAwareReporter{Reporter: newDeployReporter(out), guard: guard}

	result, err := workflow.Deploy(watchCtx, api, reporter, *input, opts)

	if guard.interrupted() && result != nil {
		// A caller who pressed Ctrl-C asked to stop watching, not to stop
		// deploying. That is a detach, and a detach is a success.
		result.Detached = true

		return writeDeployAnswer(out, result)
	}

	if guard.aborted() {
		return &clierrors.CLIError{
			Message: "Interrupted",
			Code:    exitInterrupted,
		}
	}

	if result != nil {
		if writeErr := writeDeployAnswer(out, result); writeErr != nil {
			return writeErr
		}
	}

	if err != nil {
		return deployFailure(err, input.Name)
	}

	return nil
}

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

	found, err := findSource(".")
	if err != nil {
		return nil, err
	}

	if found.project == "" {
		return nil, &clierrors.CLIError{
			Message: "Nothing to deploy",
			Hint:    "Run 'musher init' to write a project here, or pass --image",
			Code:    clierrors.ExitUsage,
		}
	}

	found.warn(out)

	return resolveProjectInput(out, found.project, args, flags, cfg)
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

	if found, err := findSource("."); err == nil && found.project != "" {
		out.Warning("Not using the project in %s: --image deploys an image without its documents", shown(found.project))
	}

	input := newDeployInput(cfg)
	applyDeployFlags(input, flags)

	if flags.port > 0 {
		input.Endpoints = servePort(flags.port)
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

// newDeployInput is the request to deploy an image before flags apply: the
// configured context and the defaults every deploy starts from.
func newDeployInput(cfg *config.Config) *workflow.DeployInput {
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
				Hint:    "Set " + flag.place + " in " + shown(directory) + ", or deploy an image without the project by passing --image",
				Code:    clierrors.ExitUsage,
			}
		}
	}

	source, err := openProject(out, directory)
	if err != nil {
		return nil, err
	}

	if source.ConfigOnly() {
		return nil, &clierrors.CLIError{
			Message: "The project in " + shown(directory) + " has only its config.yaml, so there is nothing to deploy",
			Hint:    "Run 'musher init' where the app is to add it, or pass --image to deploy an image without the project",
			Code:    clierrors.ExitUsage,
		}
	}

	input := newProjectInput(source, cfg)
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
		if err := askRepositories(out, newInitPrompter(out), source, input.Project.DefaultRepository); err != nil {
			return nil, err
		}
	}

	return input, nil
}

// newProjectInput is the request to deploy a project before flags apply. It
// asks for no replica count: a new deployment gets the platform's, and one
// that runs keeps its own.
func newProjectInput(source *project.Project, cfg *config.Config) *workflow.DeployInput {
	return &workflow.DeployInput{
		Name:         source.Slug,
		Environment:  cfg.Scope().Environment,
		Organization: cfg.Scope().Organization,
		Project: &workflow.ProjectInput{
			Project:           source,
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

// servePort is the endpoint --port asks for.
func servePort(port int) map[string]workflow.DeployEndpoint {
	return map[string]workflow.DeployEndpoint{workflow.DefaultEndpointName: {TargetPort: port}}
}

// deployOptions turns the watch flags and config into workflow options.
func deployOptions(cmd *cobra.Command, flags *deployFlags, cfg *config.Config) (workflow.DeployOptions, error) {
	target, ok := waitTargets[strings.ToLower(strings.TrimSpace(flags.waitFor))]
	if !ok {
		return workflow.DeployOptions{}, &clierrors.CLIError{
			Message: "Unknown --wait-for value " + flags.waitFor,
			Hint:    "Use --wait-for ready or --wait-for url",
			Code:    clierrors.ExitUsage,
		}
	}

	watch := flags.watch
	if !cmd.Flags().Changed("watch") {
		watch = cfg.DeployWait()
	}

	timeout := flags.timeout
	if timeout <= 0 {
		timeout = cfg.DeployTimeout()
	}

	return workflow.DeployOptions{
		Force:         flags.force,
		Detach:        flags.detach,
		Watch:         watch && !flags.detach,
		Timeout:       timeout,
		DegradedGrace: flags.degradedGrace,
		WaitFor:       target,
	}, nil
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

// confirmDeploy shows the plan and asks before doing anything irreversible.
func confirmDeploy(out *output.Writer, input *workflow.DeployInput, yes bool) error {
	prompter := prompt.New(out)
	if yes || out.NoInput || out.JSON || out.Quiet || !prompter.CanPrompt() {
		return nil
	}

	out.Muted("Deploy %s", input.Name)

	if input.Project != nil {
		out.Muted("  project:     %s", shown(input.Project.Project.Directory))
	}

	images, err := imageLabels(input)
	if err != nil {
		return err
	}

	for _, image := range images {
		out.Muted("  image:       %s", image)
	}

	out.Muted("  environment: %s", environmentLabel(input.Environment))

	if input.Replicas > 0 {
		out.Muted("  replicas:    %d", input.Replicas)
	}

	return askToDeploy(prompter)
}

// askToDeploy asks whether to go on with what was just shown.
func askToDeploy(prompter *prompt.Prompter) error {
	confirmed, err := prompter.Confirm("Continue?", true)
	if err != nil {
		return clierrors.Wrap(clierrors.ExitGeneral, "Could not read the confirmation", err)
	}

	if !confirmed {
		return &clierrors.CLIError{
			Message: "Deploy canceled",
			Code:    clierrors.ExitSuccess,
		}
	}

	return nil
}

// imageLabels renders the image, or what will be built and where it is pushed.
func imageLabels(input *workflow.DeployInput) ([]string, error) {
	if input.Project == nil {
		return []string{input.Image}, nil
	}

	builds, err := workflow.ProjectBuilds(
		input.Project.Project, input.Project.Repository, input.Project.DefaultRepository, nil)
	if err != nil {
		return nil, deployFailure(err, input.Name)
	}

	labels := make([]string, len(builds))
	for i := range builds {
		labels[i] = builds[i].Name + " (built and pushed to " + builds[i].Recipe.Repository + ")"
	}

	return labels, nil
}

// environmentLabel renders an unset environment as the implied default.
func environmentLabel(name string) string {
	if strings.TrimSpace(name) == "" {
		return "(default)"
	}

	return name
}

// deployInterrupt turns Ctrl-C into a detach instead of a cancellation.
//
// A deployment is server-side work: canceling the CLI does not and must not
// cancel it. The first interrupt therefore stops watching and says so; only a
// second, deliberate one within a couple of seconds gives up on the process
// itself.
type deployInterrupt struct {
	mu    sync.Mutex
	first time.Time
	hard  bool
	// building is set while the deploy builds its image. A build is local
	// work, so an interrupt then cancels it instead of detaching.
	building bool
}

// setBuilding records whether a local build is running.
func (d *deployInterrupt) setBuilding(building bool) {
	d.mu.Lock()
	defer d.mu.Unlock()

	d.building = building
}

// cancelBuild reports whether a build was running, and if so turns the
// interrupt into an abort.
func (d *deployInterrupt) cancelBuild() bool {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.building {
		d.hard = true
	}

	return d.building
}

// record notes an interrupt and reports whether it was the deliberate second.
func (d *deployInterrupt) record(now time.Time) bool {
	d.mu.Lock()
	defer d.mu.Unlock()

	if !d.first.IsZero() && now.Sub(d.first) <= doubleInterruptWindow {
		d.hard = true

		return true
	}

	d.first = now

	return false
}

// interrupted reports whether the watch was detached by a first interrupt.
func (d *deployInterrupt) interrupted() bool {
	d.mu.Lock()
	defer d.mu.Unlock()

	return !d.first.IsZero() && !d.hard
}

// aborted reports whether a second interrupt asked the process to give up.
func (d *deployInterrupt) aborted() bool {
	d.mu.Lock()
	defer d.mu.Unlock()

	return d.hard
}

// watchWithInterrupt derives a watch context that a SIGINT detaches from.
func watchWithInterrupt(
	ctx context.Context,
	out *output.Writer,
	name string,
) (context.Context, *deployInterrupt, func()) {
	guard := &deployInterrupt{}
	watchCtx, cancel := context.WithCancel(ctx)

	signals := make(chan os.Signal, 2)
	signal.Notify(signals, os.Interrupt)

	done := make(chan struct{})

	go func() {
		for {
			select {
			case <-done:
				return
			case <-signals:
				if guard.cancelBuild() {
					out.Errorln()
					out.Warning("Build canceled. Nothing was deployed.")
					signal.Stop(signals)
					cancel()

					return
				}

				if guard.record(time.Now()) {
					// Hand SIGINT back to the runtime so a third one always
					// terminates, even if the watch is wedged.
					signal.Stop(signals)
					cancel()

					return
				}

				renderDetachNotice(out, name)
				cancel()
			}
		}
	}()

	var once sync.Once

	return watchCtx, guard, func() {
		once.Do(func() {
			signal.Stop(signals)
			close(done)
			cancel()
		})
	}
}

// renderDetachNotice explains, on stderr, that the deployment outlives the CLI.
func renderDetachNotice(out *output.Writer, name string) {
	out.Errorln()
	out.Warning("Stopped watching. The deployment is still running.")
	out.Muted("  Follow it:  musher status %s --watch", name)
	out.Muted("  Read logs:  musher logs %s --follow", name)
}

// buildAwareReporter tells the interrupt guard when the deploy is building,
// so Ctrl-C during a build cancels it rather than claiming a detach.
type buildAwareReporter struct {
	workflow.Reporter

	guard *deployInterrupt
}

// Step forwards the transition and tracks the build/push window.
func (b *buildAwareReporter) Step(id, state, note string) {
	if id == workflow.StepBuild || id == workflow.StepPush {
		finished := state == workflow.StateFailed || (id == workflow.StepPush && state != workflow.StateRunning)
		b.guard.setBuilding(!finished)
	}

	b.Reporter.Step(id, state, note)
}

// deployBuildOptions configures the deploy's build step. Engine progress is
// not drawn: the reporter summarizes the build under its checklist instead of
// interleaving a BuildKit display with it.
func deployBuildOptions(flags *deployFlags, cfg *config.Config) *workflow.DeployBuild {
	target := strings.TrimSpace(flags.platform)
	if target == "" {
		target = cfg.BuildPlatform()
	}

	return &workflow.DeployBuild{
		Engine:   engineFor(build.Options{BuildKitAddress: cfg.BuildKitHost()}),
		Tag:      strings.TrimSpace(flags.tag),
		Platform: target,
	}
}
