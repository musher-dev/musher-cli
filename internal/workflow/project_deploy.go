package workflow

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/musher-dev/musher-cli/internal/build"
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/deployspec"
	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
)

// executeProject deploys a .musher/ project. Unlike a deploy from musher.yaml
// it asks the platform about its target before it builds, so a deploy that
// cannot succeed fails before anything is built or pushed.
func (r *deployRun) executeProject(ctx context.Context, input *DeployInput) (*DeployResult, error) {
	plan, err := r.checkProject(ctx, input)
	if err != nil {
		return nil, err
	}

	// Until the images are known this plan only names the documents.
	r.plan = plan.plan()

	environment, err := r.resolveProject(ctx, input, plan)
	if err != nil {
		return nil, err
	}

	existing, err := r.lookupOwned(ctx, input.Name)
	if err != nil {
		return nil, err
	}

	if missingErr := r.checkParameters(ctx, plan, existing); missingErr != nil {
		return nil, missingErr
	}

	built, err := r.buildProject(ctx, plan)
	if err != nil {
		return nil, err
	}

	r.plan = plan.plan()

	for _, component := range r.plan.components {
		r.checkRegistryCredential(ctx, component.image)
	}

	deployment, err := r.submit(ctx, input, environment)
	if err != nil {
		return nil, err
	}

	result := &DeployResult{Replicas: r.replicas(ctx, input.Replicas, existing), Built: built}

	for i, component := range r.plan.components {
		result.Components = append(result.Components, DeployedComponent{
			Name: plan.components[i].name, Slug: component.slug, Image: component.image,
			Revision: r.published[component.slug].revision,
		})
	}

	if len(result.Components) == 1 {
		result.Image = result.Components[0].Image
	}

	return r.conclude(ctx, result, deployment, environment)
}

// checkProject runs every check that needs no network, including those of
// each build, so that the second image is not found to be impossible after the
// first was pushed.
func (r *deployRun) checkProject(ctx context.Context, input *DeployInput) (*projectPlan, error) {
	r.rep.Step(StepValidate, StateRunning, "")

	fail := func(note string, err error) (*projectPlan, error) {
		r.rep.Step(StepValidate, StateFailed, note)

		return nil, err
	}

	if strings.TrimSpace(input.Name) == "" {
		return fail("no deployment name", &UsageError{Err: repoerrors.Errorf("deployment name is required")})
	}

	plan, err := planProject(input)
	if err != nil {
		return fail("the project cannot be deployed as it is", err)
	}

	for _, component := range plan.components {
		if component.recipe == nil {
			if warning := deployspec.FloatingTagWarning(component.image()); component.image() != "" && warning != "" {
				r.rep.Note(NoteWarn, "%s", warning)
			}

			continue
		}

		cfg := r.opts.Build
		if cfg == nil || cfg.Engine == nil {
			return fail("no image to deploy", &UsageError{Err: repoerrors.Errorf(
				"the component %s is built from the project, but this deploy does not build", component.name)})
		}

		buildInput := r.buildInput(plan, component)
		if _, err := checkBuild(ctx, &buildInput, &BuildOptions{LookupEnv: cfg.LookupEnv}); err != nil {
			return fail("the image of "+component.name+" cannot be built", err)
		}
	}

	r.rep.Step(StepValidate, StateDone, plan.project.Slug)

	return plan, nil
}

// resolveProject picks the target, and the compute profile of the nodes that
// name none.
func (r *deployRun) resolveProject(
	ctx context.Context, input *DeployInput, plan *projectPlan,
) (*client.Environment, error) {
	environment, err := r.resolveTarget(ctx, input)
	if err != nil {
		return nil, err
	}

	note := environment.Label()

	if len(plan.unsized()) > 0 {
		r.profile, err = r.resolveProfile(ctx, input.Project.DefaultSize)
		if err != nil {
			r.rep.Step(StepResolve, StateFailed, err.Error())

			return nil, err
		}

		note += ", " + r.profile
	}

	r.rep.Step(StepResolve, StateDone, note)

	return environment, nil
}

// checkParameters refuses a deploy that leaves a required parameter without a
// value. An existing deployment keeps the values it was given, so a parameter
// that its own revision already required has one.
func (r *deployRun) checkParameters(ctx context.Context, plan *projectPlan, existing *client.Deployment) error {
	required := requiredParameters(plan.blueprint, func(node map[string]any) map[string]any {
		if component := plan.componentOf(node); component != nil {
			return component.document
		}

		return r.publishedComponent(ctx, node)
	})

	held := map[string]bool{}

	if existing != nil && len(required) > 0 {
		running, err := r.api.GetBlueprintVersion(ctx, existing.Spec.BlueprintID, existing.Spec.BlueprintVersion)
		if err != nil {
			return repoerrors.Errorf("read the blueprint the deployment runs: %w", err)
		}

		for _, name := range requiredParameters(decoded(running.Document), func(node map[string]any) map[string]any {
			return r.publishedComponent(ctx, node)
		}) {
			held[name] = true
		}
	}

	var missing []string

	for _, name := range required {
		if _, given := plan.parameters[name]; !given && !held[name] {
			missing = append(missing, name)
		}
	}

	if len(missing) == 0 {
		return nil
	}

	noun := "parameter"
	if len(missing) > 1 {
		noun = "parameters"
	}

	return &MissingParametersError{Names: missing, message: "the blueprint's " + noun + " " + strings.Join(missing, ", ") +
		" must be given a value, and nothing supplies one"}
}

// MissingParametersError means that a deployment could not be created, because
// required parameters of its blueprint have no value.
type MissingParametersError struct {
	Names   []string
	message string
}

func (e *MissingParametersError) Error() string { return e.message }

// componentOf is the project's component that a node of its blueprint runs.
func (p *projectPlan) componentOf(node map[string]any) *projectComponent {
	found := p.project.Component(text(node, fieldComponent))

	for _, component := range p.components {
		if found != nil && component.source == found.Document {
			return component
		}
	}

	return nil
}

// publishedComponent reads the component a node pins, or nil when it cannot be
// read: the platform then has the last word about its inputs.
func (r *deployRun) publishedComponent(ctx context.Context, node map[string]any) map[string]any {
	var revision int

	switch written := node[fieldRevision].(type) {
	case int64:
		revision = int(written)
	case float64:
		revision = int(written)
	}

	version, err := r.api.GetComponentVersion(ctx, text(node, fieldComponent), revision)
	if err != nil || version == nil {
		return nil
	}

	return decoded(version.Document)
}

// decoded is a stored document as JSON values, or nil.
func decoded(raw json.RawMessage) map[string]any {
	var document map[string]any
	if json.Unmarshal(raw, &document) != nil {
		return nil
	}

	return document
}

// buildInput is the build of one component of a project: the project's
// directory is the source root (project v2 §5).
func (r *deployRun) buildInput(plan *projectPlan, component *projectComponent) BuildInput {
	return BuildInput{
		Recipe:   *component.recipe,
		Root:     plan.project.Source,
		Tag:      r.opts.Build.Tag,
		Platform: r.opts.Build.Platform,
	}
}

// buildProject builds and pushes the image of each component that has a
// recipe, and puts the pushed digest in its document. It returns the result
// when there was exactly one build.
func (r *deployRun) buildProject(ctx context.Context, plan *projectPlan) (*build.Result, error) {
	var results []build.Result

	for _, component := range plan.components {
		if component.recipe == nil {
			continue
		}

		// The reader sees where the image will go before anything is pushed
		// (project v2 §9).
		note := component.name + " with " + recipeLabel(component.recipe) + ", to push to " + component.recipe.Repository

		result, err := r.runBuild(ctx, r.buildInput(plan, component), note)
		if err != nil {
			return nil, err
		}

		component.setImage(result.Ref)
		component.built = true

		results = append(results, *result)
	}

	if len(results) != 1 {
		return nil, nil //nolint:nilnil // none, or no single one to report
	}

	return &results[0], nil
}

// replicas is the replica count to report: what was asked for, else what an
// existing deployment runs, else the platform's default for a new one.
func (r *deployRun) replicas(ctx context.Context, wanted int, existing *client.Deployment) int {
	if wanted > 0 {
		return wanted
	}

	count := 1

	if existing != nil {
		groups, err := r.api.ListReplicas(ctx, existing.Metadata.ID)
		if err == nil {
			for _, group := range groups {
				count = max(count, group.Desired)
			}
		}
	}

	return count
}
