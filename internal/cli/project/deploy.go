package project

import (
	"context"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/build"
	"github.com/musher-dev/musher-cli/internal/build/registry"
	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/cli/meta"
	"github.com/musher-dev/musher-cli/internal/config"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/platform"
	"github.com/musher-dev/musher-cli/internal/session"
	"github.com/musher-dev/musher-cli/internal/workflow"
)

// waitTargets maps the --wait-for vocabulary onto the workflow's target.
var waitTargets = map[string]platform.WaitTarget{
	"ready": platform.WaitReady,
	"url":   platform.WaitURL,
}

// deployFlags holds the parsed command line for `musher deploy`.
type deployFlags struct {
	kit.ParamFlags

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

// deployHelp is what `musher deploy --help` explains.
const deployHelp = `Deploy a project, a container image, an app from the catalog, a blueprint or an agent.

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

A project with an agent.yaml, and nothing to run, is an agent. Its spec is put in
force in Musher, whole and byte for byte, and the agent has the name, the title and
the charter that it says. The slug in the spec says which agent it is, and the
organization gets a new one when it has none of that slug. Deploying the same spec
again changes nothing, so a build server can do it on every push. It grants the agent
nothing: the command lists what the spec asks a person to do first. An agent that
Musher runs goes on with the revision it runs until the new one is applied. The
agent's sponsor or an admin may deploy it, or an API key that may change every agent,
and never the agent itself. Of the flags below, only --yes applies.

The deployment name is the natural key: deploying the same name again updates
the existing deployment in place, keeping its id, its timeline, and its URL.
An unchanged project is a no-op; --force rolls the deployment anyway.

The deployment runs the exact digest that was built. --no-build builds nothing,
and refuses a project that has something to build.

The documents are validated by the platform before anything is written, and
published as new revisions only when something changed. The platform numbers
the revisions: a revision written in a project's document is not used.`

// NewDeploy makes `musher deploy`.
func NewDeploy() *cobra.Command {
	flags := &deployFlags{}

	cmd := &cobra.Command{
		Use:   "deploy [name]",
		Short: "Deploy a project, an image, a catalog app, a blueprint or an agent",
		Long:  deployHelp,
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

  # Deploy the agent whose spec is .musher/agent.yaml, from a build server
  musher deploy --yes

  # Submit and return immediately
  musher deploy api --image ghcr.io/acme/api:v1.4.2 --detach

  # Machine-readable, one object on stdout
  musher deploy --json | jq -r '.url'`,
		Args: meta.ArgumentsOf("[name]"),
		Annotations: meta.Calls(
			"list_organizations", "list_environments", "list_compute_profiles", "list_registry_credentials",
			"validate_component", "list_components", "create_component", "list_component_versions",
			"get_component_version", "create_component_version", "replace_component_version", "publish_component_version",
			"list_blueprints", "create_blueprint", "list_blueprint_versions", "get_blueprint_version",
			"create_blueprint_version", "replace_blueprint_version", "publish_blueprint_version",
			"get_blueprint", "get_catalog_listing", "get_catalog_listing_by_slug", "get_catalog_listing_cost_estimate", "get_blueprint_version_deploy_form",
			"get_deployment_by_name", "deploy_blueprint", "clone_deployment_from_listing", "update_deployment",
			"redeploy_deployment", "get_deployment", "list_deployment_replicas", "list_deployment_endpoints",
			"list_deployment_activity", "mint_deployment_events_ticket",
			"list_organization_agents", "add_agent", "import_agent_spec", "get_agent_setup",
			"get_organization_features",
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
	flags.Register(set)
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

	if strings.TrimSpace(flags.image) == "" {
		if directory := agentProject(); directory != "" {
			return runDeployAgent(cmd, args, flags, directory)
		}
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

	api, err := session.RequireAuthFromContext(cmd.Context())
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
	watchCtx, guard, stop := kit.WatchWithInterrupt(ctx, out, input.Name)
	defer stop()

	reporter := &buildAwareReporter{Reporter: newDeployReporter(out), guard: guard}

	result, err := workflow.Deploy(watchCtx, api, reporter, *input, opts)

	if guard.Interrupted() && result != nil {
		// A caller who pressed Ctrl-C asked to stop watching, not to stop
		// deploying. That is a detach, and a detach is a success.
		result.Detached = true

		return writeDeployAnswer(out, result)
	}

	if guard.Aborted() {
		return &clierrors.CLIError{
			Message: "Interrupted",
			Code:    clierrors.ExitInterrupted,
		}
	}

	if result != nil {
		if writeErr := writeDeployAnswer(out, result); writeErr != nil {
			return writeErr
		}
	}

	if err != nil {
		return workflow.ExplainDeploy(err, input.Name) //nolint:wrapcheck // it says what failed
	}

	return nil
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

// buildAwareReporter tells the interrupt guard when the deploy is building,
// so Ctrl-C during a build cancels it rather than claiming a detach.
type buildAwareReporter struct {
	workflow.Reporter

	guard *kit.DeployInterrupt
}

// Step forwards the transition and tracks the build/push window.
func (b *buildAwareReporter) Step(id, state, note string) {
	if id == workflow.StepBuild || id == workflow.StepPush {
		finished := state == workflow.StateFailed || (id == workflow.StepPush && state != workflow.StateRunning)
		b.guard.SetBuilding(!finished)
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
		Engine:   Engine(cfg),
		Tag:      strings.TrimSpace(flags.tag),
		Platform: target,
	}
}

// Engine is the configured builder, which draws nothing: whoever has it says how
// a build goes.
func Engine(cfg *config.Config) workflow.BuildEngine {
	return engineFor(build.Options{BuildKitAddress: cfg.BuildKitHost()})
}
