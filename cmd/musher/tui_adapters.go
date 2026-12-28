package main

import (
	"bytes"
	"context"
	"errors"
	"maps"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/musher-dev/musher-cli/internal/build/core"
	"github.com/musher-dev/musher-cli/internal/build/detect"
	"github.com/musher-dev/musher-cli/internal/build/registry"
	projectcmd "github.com/musher-dev/musher-cli/internal/cli/project"
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/config"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/platform"
	"github.com/musher-dev/musher-cli/internal/project"
	"github.com/musher-dev/musher-cli/internal/tui"
	"github.com/musher-dev/musher-cli/internal/workflow"
)

const (
	// tuiListLimit is how many deployments the TUI list reads.
	tuiListLimit = 50
	// tuiActivityLimit is how many timeline entries the detail screen reads.
	tuiActivityLimit = 10
	// tuiRedeployReason is recorded on redeploys requested from the TUI.
	tuiRedeployReason = "musher tui redeploy"
)

// tuiPlatform adapts the platform's use cases to tui.DeploymentsService and
// tui.LogsService.
type tuiPlatform struct{ service *platform.Service }

// tuiFailure maps an unauthenticated error onto the TUI's sign-in state.
func tuiFailure(err error) error {
	if errors.Is(err, client.ErrUnauthenticated) {
		return &signInRequiredError{err: err}
	}

	return err
}

// signInRequiredError is a failure the TUI renders as its sign-in state. It
// matches both tui.ErrNotAuthenticated and the underlying cause.
type signInRequiredError struct{ err error }

func (e *signInRequiredError) Error() string { return e.err.Error() }

func (e *signInRequiredError) Unwrap() []error { return []error{tui.ErrNotAuthenticated, e.err} }

// ListDeployments implements tui.DeploymentsService.
func (p *tuiPlatform) ListDeployments(ctx context.Context) ([]tui.DeploymentSummary, error) {
	page, err := p.service.ListDeployments(ctx, platform.ListDeploymentsInput{
		Limit: tuiListLimit,
	})
	if err != nil {
		return nil, tuiFailure(err)
	}

	rows := make([]tui.DeploymentSummary, 0, len(page.Data))
	for index := range page.Data {
		rows = append(rows, tuiSummary(&page.Data[index]))
	}

	return rows, nil
}

// tuiSummary projects a deployment onto a list row.
func tuiSummary(deployment *platform.DeploymentSummary) tui.DeploymentSummary {
	return tui.DeploymentSummary{
		ID:          deployment.ID,
		Name:        deployment.Name,
		Phase:       deployment.Phase,
		Health:      deployment.Health,
		Readiness:   deployment.Readiness,
		Environment: deployment.Environment,
		UpdatedAt:   deployment.UpdatedAt,
	}
}

// GetDeployment implements tui.DeploymentsService.
func (p *tuiPlatform) GetDeployment(ctx context.Context, deploymentID string) (*tui.DeploymentDetail, error) {
	deployment, err := p.service.GetDeploymentByID(ctx, deploymentID)
	if err != nil {
		return nil, tuiFailure(err)
	}

	detail, err := p.service.DescribeDeployment(ctx, deployment,
		platform.DetailOptions{Environment: true, Replicas: true, Activity: tuiActivityLimit})
	if err != nil {
		return nil, tuiFailure(err)
	}

	summary := tuiSummary(&detail.Summary)
	summary.URL = client.PublicURL(detail.Endpoints)

	return &tui.DeploymentDetail{
		Summary:         summary,
		Reason:          deployment.Status.Reason,
		Conditions:      deployment.Status.Conditions,
		Error:           deployment.Status.Error,
		Replicas:        detail.Replicas,
		Endpoints:       detail.Endpoints,
		Activity:        detail.Activity,
		RedeployBlocked: redeployBlocked(deployment.Status.AllowedActions),
	}, nil
}

// redeployBlocked returns the server's reason a redeploy is refused, or "".
// An empty permission set means the server did not say, so it is allowed.
func redeployBlocked(actions client.AllowedActions) string {
	for _, entry := range actions {
		if !strings.EqualFold(entry.Action, client.ActionRedeploy) || entry.IsAllowed {
			continue
		}

		return messageOr(entry.Reason, "the platform does not allow it right now")
	}

	return ""
}

// Redeploy implements tui.DeploymentsService with `deploy --force` semantics
// for a digest-pinned image: replay what the deployment already records.
func (p *tuiPlatform) Redeploy(ctx context.Context, deploymentID string) error {
	return tuiFailure(p.service.RedeployDeployment(ctx, deploymentID, tuiRedeployReason))
}

// RecentLogs implements tui.LogsService.
func (p *tuiPlatform) RecentLogs(ctx context.Context, deploymentID, logStream string, limit int) ([]client.LogEntry, error) {
	entries, err := p.service.RecentLogs(ctx, deploymentID, platform.LogQuery{Stream: logStream}, limit)

	return entries, tuiFailure(err)
}

// TailLogs implements tui.LogsService.
func (p *tuiPlatform) TailLogs(ctx context.Context, deploymentID, logStream string, sink func(client.LogEntry)) error {
	return tuiFailure(p.service.TailLogs(ctx, deploymentID, platform.LogQuery{Stream: logStream},
		func(entry *client.LogEntry) { sink(*entry) }))
}

// tuiBuild adapts the build workflow to tui.BuildService.
type tuiBuild struct {
	dir    string
	cfg    *config.Config
	engine workflow.BuildEngine
}

// BuildDefaults implements tui.BuildService.
func (b *tuiBuild) BuildDefaults(context.Context) tui.BuildDefaults {
	defaults := tui.BuildDefaults{Platform: b.cfg.BuildPlatform(), Repository: b.cfg.BuildRepository()}

	found, err := findSource(b.dir)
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
	source, err := tuiProject(directory)
	if err != nil {
		defaults.Err = err

		return
	}

	// The form asks for the repository, so having none yet is no error here.
	builds, err := workflow.ProjectBuilds(source, "", b.cfg.BuildRepository(), nil)

	switch len(builds) {
	case 0:
		defaults.Err = err
		defaults.Notice = "Every component of the project in " + shown(directory) + " runs an image that exists, so there is nothing to build."

		if source.ConfigOnly() {
			defaults.Notice = "The project in " + shown(directory) + " has only its config.yaml, so there is nothing to build. Init adds an app."
		}
	case 1:
		defaults.Path = shown(filepath.Join(directory, "components", builds[0].Name+".yaml"))
		defaults.Recipe = describeRecipe(&builds[0].Recipe)
		defaults.Repository = builds[0].Recipe.Repository
	default:
		defaults.Notice = "The project in " + shown(directory) + " builds " + strconv.Itoa(len(builds)) +
			" images. Run 'musher build' to build them, or open Deploy, which builds them first."
	}
}

// tuiProject loads a project for a screen, which has room for one problem.
func tuiProject(directory string) (*project.Project, error) {
	source, err := loadProject(directory)

	var invalid *invalidProjectError
	if errors.As(err, &invalid) {
		message := invalid.Error()
		if lines := problems(invalid.Report); len(lines) > 0 {
			message = lines[0]
		}

		return nil, &clierrors.CLIError{
			Message: message,
			Hint:    "Run 'musher validate' to list every problem of the project",
			Code:    clierrors.ExitInvalidSpec,
		}
	}

	return source, err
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

		return core.Result{}, projectcmd.BuildFailure(err, "build") //nolint:wrapcheck // it says what failed
	}

	return result, nil
}

// recipe reads the recipe again when the form is submitted, and the directory
// it builds from.
func (b *tuiBuild) recipe(repository string) (recipe *core.Recipe, root string, err error) {
	found, err := findSource(b.dir)
	if err != nil {
		return nil, "", err
	}

	if found.Project != "" {
		source, loadErr := tuiProject(found.Project)
		if loadErr != nil {
			return nil, "", loadErr
		}

		builds, buildsErr := workflow.ProjectBuilds(source, repository, "", nil)
		if buildsErr != nil {
			return nil, "", projectcmd.BuildFailure(buildsErr, "build") //nolint:wrapcheck // it says what failed
		}

		if len(builds) == 1 {
			recipe, root = &builds[0].Recipe, source.Source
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

// tuiDeploy adapts the deploy workflow to tui.DeployService.
type tuiDeploy struct {
	dir    string
	cfg    *config.Config
	api    workflow.DeployAPI
	engine workflow.BuildEngine
	probe  workflow.ImageProbe
	// tune adjusts the options of every run; tests use it to drop the watch.
	tune func(*workflow.DeployOptions)

	mu   sync.Mutex
	base *workflow.DeployInput
}

// DeployDefaults implements tui.DeployService.
func (d *tuiDeploy) DeployDefaults(context.Context) tui.DeployDefaults {
	input := projectcmd.NewDeployInput(d.cfg)

	found, err := findSource(d.dir)
	if err != nil {
		return tui.DeployDefaults{Err: err}
	}

	defaults := tui.DeployDefaults{Warning: found.Warning}

	if found.Project != "" {
		d.projectDefaults(&defaults, found.Project)

		return defaults
	}

	d.mu.Lock()
	d.base = input
	d.mu.Unlock()

	defaults.Name = input.Name
	defaults.Image = input.Image
	defaults.Environment = input.Environment
	defaults.Size = input.Size
	defaults.Replicas = input.Replicas

	return defaults
}

// projectDefaults prefills the form from a project, and keeps the request it
// makes for the deploy.
func (d *tuiDeploy) projectDefaults(defaults *tui.DeployDefaults, directory string) {
	defaults.Path = shown(directory)

	source, err := tuiProject(directory)
	if err != nil {
		defaults.Err = err

		return
	}

	input := projectcmd.NewProjectInput(source, d.cfg)

	d.mu.Lock()
	d.base = input
	d.mu.Unlock()

	defaults.Project = true
	defaults.Name = input.Name
	defaults.Environment = input.Environment

	// The deploy itself says what is wrong with where an image goes.
	builds, _ := workflow.ProjectBuilds(source, "", d.cfg.BuildRepository(), nil) //nolint:errcheck // see above

	switch len(builds) {
	case 0:
	case 1:
		defaults.Recipe = describeRecipe(&builds[0].Recipe)
	default:
		defaults.Recipe = strconv.Itoa(len(builds)) + " recipes of the project"
	}
}

// ComputeProfiles implements tui.DeployService.
func (d *tuiDeploy) ComputeProfiles(ctx context.Context) ([]string, error) {
	profiles, err := d.api.ListComputeProfiles(ctx)
	if err != nil {
		return nil, platform.Failure("Could not list sizes", err) //nolint:wrapcheck // the use case says what failed
	}

	slugs := make([]string, 0, len(profiles))

	for idx := range profiles {
		if profiles[idx].Slug != "" {
			slugs = append(slugs, profiles[idx].Slug)
		}
	}

	return slugs, nil
}

// request overlays the form onto the base input from the project.
func (d *tuiDeploy) request(req *tui.DeployRequest) (*workflow.DeployInput, error) {
	d.mu.Lock()
	base := d.base
	d.mu.Unlock()

	if base == nil {
		base = projectcmd.NewDeployInput(d.cfg)
	}

	input := *base
	input.Env = maps.Clone(base.Env)

	input.Name = req.Name
	input.Image = req.Image
	input.Environment = req.Environment
	input.Size = req.Size

	if req.Replicas > 0 {
		input.Replicas = req.Replicas
	}

	if input.Project != nil {
		// The form does not ask for a port: the documents have them.
		return &input, nil
	}

	if req.Port > 0 {
		input.Endpoints = workflow.ServePort(req.Port)
	}

	return &input, nil
}

// Deploy implements tui.DeployService. A canceled ctx is reported as such
// with whatever outcome the platform accepted, so the screen can call it a
// detach (while watching) or a canceled build (while building).
func (d *tuiDeploy) Deploy(ctx context.Context, req *tui.DeployRequest, rep tui.DeployReporter) (*tui.DeployOutcome, error) {
	input, err := d.request(req)
	if err != nil {
		return nil, err
	}

	opts := workflow.DeployOptions{
		Watch:         d.cfg.DeployWait(),
		Timeout:       d.cfg.DeployTimeout(),
		WaitFor:       platform.WaitReady,
		ImageIsPublic: d.probe,
	}

	if input.Project != nil && strings.TrimSpace(input.Image) == "" {
		opts.Build = &workflow.DeployBuild{
			Engine:   d.engine,
			Platform: d.cfg.BuildPlatform(),
			Events:   rep.BuildEvent,
		}
	}

	if d.tune != nil {
		d.tune(&opts)
	}

	result, err := workflow.Deploy(ctx, d.api, rep, *input, opts)
	outcome := outcomeOf(result)

	switch {
	case err == nil:
		return outcome, nil
	case ctx.Err() != nil:
		return outcome, context.Canceled
	default:
		return outcome, projectcmd.DeployFailure(err, input.Name) //nolint:wrapcheck // it says what failed
	}
}

// outcomeOf projects a deploy result for the screen.
func outcomeOf(result *workflow.DeployResult) *tui.DeployOutcome {
	if result == nil {
		return nil
	}

	outcome := &tui.DeployOutcome{
		DeploymentID: result.DeploymentID,
		Name:         result.Name,
		URL:          result.URL,
		Phase:        result.Phase,
		Image:        result.Image,
		Revision:     result.Revision,
		Unchanged:    result.Unchanged,
	}

	if result.Built != nil {
		outcome.BuiltRef = result.Built.Ref
	}

	return outcome
}

// tuiInit adapts `musher init` to tui.InitService.
type tuiInit struct {
	dir string
	pin func(ctx context.Context, ref string) (string, error)
	// size names the compute profile of a new app. Nil leaves it out.
	size func(ctx context.Context) (string, error)
}

// open reads the directory again, so that what is written fits what is there.
func (i *tuiInit) open(req *tui.InitRequest) (*workflow.ProjectInit, error) {
	opened, err := workflow.OpenInit(workflow.InitOptions{Directory: i.dir, Repository: req.Repository})
	if err != nil {
		return nil, projectcmd.InitFailure(err) //nolint:wrapcheck // it says what failed
	}

	if opened.DirectoryName != "" && req.Name != "" {
		opened.Slug = req.Name
	}

	if err := projectcmd.WaitForApp(opened, i.dir); err != nil {
		return nil, err //nolint:wrapcheck // it says what failed
	}

	return opened, nil
}

// DetectInit implements tui.InitService.
func (i *tuiInit) DetectInit(context.Context) (tui.InitDetection, error) {
	opened, err := i.open(&tui.InitRequest{})
	if err != nil {
		return tui.InitDetection{}, err
	}

	det, err := detect.Detect(i.dir)
	if err != nil {
		return tui.InitDetection{}, clierrors.Wrap(clierrors.ExitUsage, "Cannot inspect the project", err)
	}

	detection := tui.InitDetection{
		Target:        shown(filepath.Join(i.dir, project.Directory)),
		Finished:      opened.Finished(),
		NeedsRecipe:   opened.NeedsRecipe(),
		NothingYet:    opened.Waits(),
		Dockerfiles:   det.Dockerfiles,
		LanguageHints: det.LanguageHints,
		Builder:       detect.DefaultBuilder,
		Name:          opened.Slug,
		NameFixed:     opened.DirectoryName == "",
	}

	if opened.Converts != "" {
		detection.Converts = shown(opened.Converts)
	}

	return detection, nil
}

// files are the documents for req. size is the compute profile of a new app, or
// "".
func (i *tuiInit) files(req *tui.InitRequest, size string) (*workflow.InitFiles, error) {
	opened, err := i.open(req)
	if err != nil {
		return nil, err
	}

	opened.Size = size

	recipe := core.Recipe{Context: core.DefaultContext, Dockerfile: req.Dockerfile}
	if req.Dockerfile == "" {
		recipe.Buildpacks = &core.Buildpacks{BuilderImage: builderOf(req)}
	}

	planned, err := opened.Files(&workflow.ScaffoldInput{Kind: req.Kind, Port: req.Port, Recipe: recipe})
	if err != nil {
		return nil, projectcmd.InitFailure(err) //nolint:wrapcheck // it says what failed
	}

	if opened.Converts != "" {
		planned.Notes = append(planned.Notes, "Nothing reads "+shown(opened.Converts)+" any more: check the new files, then delete it")
	}

	return planned, nil
}

func builderOf(req *tui.InitRequest) string {
	if builder := strings.TrimSpace(req.Builder); builder != "" {
		return builder
	}

	return detect.DefaultBuilder
}

// RenderInit implements tui.InitService.
func (i *tuiInit) RenderInit(req *tui.InitRequest) ([]byte, error) {
	planned, err := i.files(req, "")
	if err != nil {
		return nil, err
	}

	var preview bytes.Buffer

	for _, file := range planned.Files {
		if file.Content == nil {
			continue
		}

		if preview.Len() > 0 {
			preview.WriteString("\n")
		}

		preview.WriteString("# " + file.Path + "\n")
		preview.Write(file.Content)
	}

	return preview.Bytes(), nil
}

// WriteInit implements tui.InitService: pin the builder (best effort, like
// `musher init`), render, and write what is missing.
func (i *tuiInit) WriteInit(ctx context.Context, original *tui.InitRequest) (tui.InitWritten, error) {
	var written tui.InitWritten

	req := *original

	opened, err := i.open(&req)
	if err != nil {
		return written, err
	}

	if opened.NeedsRecipe() && req.Dockerfile == "" && i.pin != nil {
		builder := builderOf(&req)

		pinned, pinErr := i.pin(ctx, builder)
		if pinErr != nil {
			written.Warning = "Could not pin " + builder + " to a digest; wrote the tag instead (" + pinErr.Error() + ")"
		} else {
			req.Builder = pinned
		}
	}

	var size string

	if opened.NeedsSize() && i.size != nil {
		if size, err = i.size(ctx); err != nil {
			unsized := "Could not ask Musher which compute profile it recommends, so none is written (" + err.Error() + ")"
			written.Warning = strings.TrimPrefix(written.Warning+". "+unsized, ". ")
		}
	}

	planned, err := i.files(&req, size)
	if err != nil {
		return written, err
	}

	statuses, err := project.Write(i.dir, planned.Files, project.WriteOptions{})
	if err != nil {
		return written, projectcmd.InitFailure(err) //nolint:wrapcheck // it says what failed
	}

	for index, status := range statuses {
		written.Files = append(written.Files,
			string(status)+" "+shown(filepath.Join(i.dir, filepath.FromSlash(planned.Files[index].Path))))
	}

	written.Notes = planned.Notes
	for _, lost := range planned.Lost {
		written.Notes = append(written.Notes, "Not in the project: "+lost)
	}

	source, err := tuiProject(filepath.Join(i.dir, project.Directory))
	if err != nil {
		return written, err
	}

	for index := range source.Unfinished {
		written.Notes = append(written.Notes, "Still to add: "+problem(&source.Unfinished[index]))
	}

	written.Builds, written.Deploys = workflow.HasBuilds(source), workflow.HasNodes(source)

	return written, nil
}

// newTUIServices wires the screen adapters onto deps for the working directory.
func newTUIServices(deps *tui.HomeDeps, cfg *config.Config, dir string, api *client.Client) {
	engine := projectcmd.Engine(cfg)

	deps.Build = &tuiBuild{dir: dir, cfg: cfg, engine: engine}
	deps.Init = &tuiInit{dir: dir, pin: detect.PinImage, size: projectcmd.InitialSize(cfg)}

	if api == nil {
		return
	}

	adapter := &tuiPlatform{service: platform.New(api, scopeOf(cfg))}
	deps.Deployments = adapter
	deps.Logs = adapter
	deps.Deploy = &tuiDeploy{dir: dir, cfg: cfg, api: api, engine: engine, probe: registry.IsPublic}
}
