package home

import (
	"context"
	"maps"
	"strconv"
	"strings"
	"sync"

	"github.com/musher-dev/musher-cli/internal/cli/source"
	"github.com/musher-dev/musher-cli/internal/config"
	"github.com/musher-dev/musher-cli/internal/platform"
	"github.com/musher-dev/musher-cli/internal/tui"
	"github.com/musher-dev/musher-cli/internal/workflow"
)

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
	input := workflow.NewDeployInput(d.cfg)

	found, err := source.FindSource(d.dir)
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
	defaults.Path = source.Shown(directory)

	loaded, err := tuiProject(directory)
	if err != nil {
		defaults.Err = err

		return
	}

	input := workflow.NewProjectInput(loaded, d.cfg)

	d.mu.Lock()
	d.base = input
	d.mu.Unlock()

	defaults.Project = true
	defaults.Name = input.Name
	defaults.Environment = input.Environment

	// The deploy itself says what is wrong with where an image goes.
	builds, _ := workflow.ProjectBuilds(loaded, "", d.cfg.BuildRepository(), nil) //nolint:errcheck // see above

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
		base = workflow.NewDeployInput(d.cfg)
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
		return outcome, workflow.ExplainDeploy(err, input.Name) //nolint:wrapcheck // it says what failed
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
