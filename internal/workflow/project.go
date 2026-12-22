package workflow

import (
	"regexp"
	"slices"
	"strings"

	"github.com/musher-dev/musher-cli/internal/build"
	"github.com/musher-dev/musher-cli/internal/deployspec"
	"github.com/musher-dev/musher-cli/internal/document"
	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/project"
)

// slugPattern is core v2 §5.1's grammar for a slug.
var slugPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,61}[a-z0-9]$`)

// ProjectError is a project whose documents are valid one by one and cannot be
// deployed as they are.
type ProjectError struct{ Err error }

func (e *ProjectError) Error() string { return e.Err.Error() }
func (e *ProjectError) Unwrap() error { return e.Err }

// ProjectInput is a project to deploy, and what applies where its documents
// say nothing.
type ProjectInput struct {
	Project *project.Project
	// Repository is where to push the image, over what the project says. It is
	// refused when the project builds several images.
	Repository string
	// DefaultRepository is where to push when the project does not say.
	DefaultRepository string
	// DefaultSize is the compute profile of a node that names none. Empty
	// selects the server's recommended profile.
	DefaultSize string
}

// ComponentBuild is a component of a project whose image is built from it.
type ComponentBuild struct {
	// Name is the component file's name, without its ending.
	Name   string
	Recipe build.Recipe
}

// ProjectBuilds lists what a project builds, in the order of its files: each
// component with a build and no source (project v2 §5). The image goes to
// repository, else to where the project's config says, else to
// defaultRepository.
//
// adjust, when set, changes each recipe before it is checked. A build secret
// is read from the environment variable named as its ID: the document names
// the input the platform would read, and nothing about this machine.
//
// An error about where an image goes comes with the builds, for a caller that
// asks for the repository.
func ProjectBuilds(
	source *project.Project, repository, defaultRepository string, adjust func(*build.Recipe) error,
) ([]ComponentBuild, error) {
	var builds []ComponentBuild

	for _, component := range source.Components {
		if !awaitsBuild(component.Document.Value()) {
			continue
		}

		recipe := recipeOf(object(component.Document.Value(), fieldSpec, fieldWorkload, fieldBuild))

		for _, candidate := range []string{repository, source.Images[component.Stem], defaultRepository} {
			if recipe.Repository = strings.TrimSpace(candidate); recipe.Repository != "" {
				break
			}
		}

		if adjust != nil {
			if err := adjust(&recipe); err != nil {
				return nil, err
			}
		}

		builds = append(builds, ComponentBuild{Name: component.Stem, Recipe: recipe})
	}

	if strings.TrimSpace(repository) != "" && len(builds) > 1 {
		return nil, &UsageError{Err: repoerrors.Errorf(
			"--repository names one repository, and the project builds %d images (%s); set spec.images in its config.yaml",
			len(builds), buildNames(builds))}
	}

	return builds, checkRepositories(builds)
}

// HasBuilds says whether a component of the project has an image to build.
func HasBuilds(source *project.Project) bool {
	return slices.ContainsFunc(source.Components, func(component *project.Component) bool {
		return awaitsBuild(component.Document.Value())
	})
}

// HasNodes says whether the project has a blueprint that runs something, which
// is what a deploy needs.
func HasNodes(source *project.Project) bool {
	return source.Blueprint != nil && len(object(source.Blueprint.Value(), fieldSpec, fieldNodes)) > 0
}

// checkRepositories refuses a build with nowhere to push to, and two that
// would push over each other.
func checkRepositories(builds []ComponentBuild) error {
	taken := map[string]string{}

	for i := range builds {
		name, repository := builds[i].Name, builds[i].Recipe.Repository

		if repository == "" {
			return &UsageError{Err: repoerrors.Errorf(
				"no image repository to push %s to; set spec.images.%s in the project's config.yaml, or pass --repository",
				name, name)}
		}

		if err := deployspec.ValidateRepository(repository); err != nil {
			return &UsageError{Err: repoerrors.Errorf("the image repository of %s: %w", name, err)}
		}

		if other, clash := taken[repository]; clash {
			return &UsageError{Err: repoerrors.Errorf(
				"%s and %s would both be pushed to %s; give each its own repository in spec.images of the project's config.yaml",
				other, name, repository)}
		}

		taken[repository] = name
	}

	return nil
}

func buildNames(builds []ComponentBuild) string {
	names := make([]string, len(builds))
	for i := range builds {
		names[i] = builds[i].Name
	}

	return strings.Join(names, ", ")
}

// recipeOf reads a component's build. The structural phase has checked it.
func recipeOf(written map[string]any) build.Recipe {
	recipe := build.Recipe{Context: text(written, "context"), Dockerfile: text(written, "dockerfile")}

	if buildpacks := object(written, "buildpacks"); buildpacks != nil {
		recipe.Buildpacks = &build.Buildpacks{BuilderImage: text(buildpacks, "builderImage")}
	}

	if arguments := object(written, "arguments"); len(arguments) > 0 {
		recipe.Arguments = make(map[string]string, len(arguments))
		for name := range arguments {
			recipe.Arguments[name] = text(arguments, name)
		}
	}

	if secrets := object(written, fieldSecrets); len(secrets) > 0 {
		recipe.Secrets = make(map[string]build.SecretSource, len(secrets))
		for id := range secrets {
			recipe.Secrets[id] = build.SecretSource{Env: id, Input: text(object(secrets[id]), fieldInput)}
		}
	}

	return recipe
}

// ComponentSlug is the slug a project's component is published under. The
// component named after the project keeps the project's slug, which is the one
// that `musher deploy` used before projects, so an app that was deployed then
// is updated. Any other is prefixed with the project's slug.
//
// That does not make it unique in the organization: component "web" of project
// "shop" and the project "shop-web" both publish "shop-web". The two then share
// one component, and each deploy publishes its own document as the next revision
// when the other's is the newest. Each blueprint pins the revision it was
// deployed with, so neither runs the other's.
func ComponentSlug(projectSlug, stem string) string {
	if stem == projectSlug {
		return projectSlug
	}

	return projectSlug + "-" + stem
}

// projectPlan is a project's documents on their way to the platform.
type projectPlan struct {
	project    *project.Project
	components []*projectComponent
	blueprint  map[string]any
	parameters map[string]any
}

// projectComponent is a component document that the blueprint uses.
type projectComponent struct {
	name, slug string
	source     *document.Document
	document   map[string]any
	nodes      []string
	// recipe is nil when nothing is built for the component.
	recipe *build.Recipe
	built  bool
}

// planProject resolves everything a deploy of a project needs that is on this
// machine. It changes copies of the documents, and leaves the image of each
// component that is still to be built out of them.
func planProject(input *DeployInput) (*projectPlan, error) {
	source := input.Project.Project

	if source.ConfigOnly() {
		return nil, &UsageError{Err: repoerrors.Errorf(
			"the project has only its config.yaml, so there is nothing to deploy; run 'musher init' where the app is to add it")}
	}

	if source.Blueprint == nil {
		return nil, &UsageError{Err: repoerrors.Errorf(
			"the project has no blueprint.yaml, which says what to run and who can reach it, so there is nothing to deploy")}
	}

	plan := &projectPlan{
		project: source, blueprint: cloneObject(source.Blueprint.Value()), parameters: map[string]any{},
	}

	if err := plan.useComponents(); err != nil {
		return nil, err
	}

	if err := plan.useBuilds(input); err != nil {
		return nil, err
	}

	if err := plan.applySize(input.Size); err != nil {
		return nil, err
	}

	if err := plan.applyEnv(input.Env); err != nil {
		return nil, err
	}

	return plan, nil
}

// nodes are the blueprint's nodes by name.
func (p *projectPlan) nodes() map[string]any {
	return object(p.blueprint, fieldSpec, fieldNodes)
}

// useComponents finds the component documents the nodes name, and gives each
// its slug.
func (p *projectPlan) useComponents() error {
	nodes := p.nodes()
	if len(nodes) == 0 {
		return p.refuse("/spec/nodes", "the blueprint has no nodes, so there is nothing to deploy")
	}

	used := map[*project.Component]*projectComponent{}
	slugs := map[string]*projectComponent{}

	for _, node := range sortedKeys(nodes) {
		reference := text(object(nodes[node]), fieldComponent)

		found := p.project.Component(reference)
		if found == nil {
			if strings.HasPrefix(reference, ".") {
				return p.refuse(document.Pointer(fieldSpec, fieldNodes, node, fieldComponent), "%s is not a component document", reference)
			}

			continue
		}

		if component := used[found]; component != nil {
			component.nodes = append(component.nodes, node)

			continue
		}

		component := &projectComponent{
			name: found.Stem, slug: ComponentSlug(p.project.Slug, found.Stem), source: found.Document,
			document: cloneObject(found.Document.Value()), nodes: []string{node},
		}

		place, _ := writtenAt{found.Document}.lookup("")

		if !slugPattern.MatchString(component.slug) {
			return &ProjectError{Err: repoerrors.Errorf(
				"%s: the component would be published as %q, which is not a slug; name the file with lowercase letters, "+
					"digits and hyphens, and keep it under 64 characters with the project's slug", place, component.slug)}
		}

		if other := slugs[component.slug]; other != nil {
			return &ProjectError{Err: repoerrors.Errorf(
				"%s: two component files would be published as %q; rename one of them", place, component.slug)}
		}

		used[found], slugs[component.slug] = component, component
		p.components = append(p.components, component)
	}

	return nil
}

// refuse is an error about a place in the blueprint.
func (p *projectPlan) refuse(pointer, format string, args ...any) error {
	place, _ := writtenAt{p.project.Blueprint}.lookup(pointer)

	return &ProjectError{Err: repoerrors.Errorf("%s: %w", place, repoerrors.Errorf(format, args...))}
}

// useBuilds decides which images are built, and takes the recipes out of the
// documents.
func (p *projectPlan) useBuilds(input *DeployInput) error {
	image := strings.TrimSpace(input.Image)

	if image != "" {
		return p.useImage(image)
	}

	builds, err := ProjectBuilds(p.project, input.Project.Repository, input.Project.DefaultRepository, nil)
	if err != nil {
		return err
	}

	for _, component := range p.components {
		if !awaitsBuild(component.document) {
			continue
		}

		index := slices.IndexFunc(builds, func(found ComponentBuild) bool { return found.Name == component.name })
		component.recipe = &builds[index].Recipe
		p.dropBuild(component)
	}

	return nil
}

// useImage runs an image that exists already in place of the one the
// project's one component builds.
func (p *projectPlan) useImage(image string) error {
	if err := deployspec.ValidateImageRef(image); err != nil {
		return &UsageError{Err: err}
	}

	component, err := p.only("an image")
	if err != nil {
		return err
	}

	if object(component.document, fieldSpec, fieldWorkload) == nil {
		return &UsageError{Err: repoerrors.Errorf("the component %s runs nothing, so it has no image", component.name)}
	}

	p.dropBuild(component)
	component.setImage(image)

	return nil
}

func (p *projectPlan) dropBuild(component *projectComponent) {
	dropped := dropBuild(component.document)

	for _, node := range component.nodes {
		dropBindings(p.blueprint, node, dropped)
	}
}

func (c *projectComponent) setImage(image string) {
	object(c.document, fieldSpec, fieldWorkload)[fieldSource] = map[string]any{"image": image}
}

func (c *projectComponent) image() string {
	return text(object(c.document, fieldSpec, fieldWorkload, fieldSource), "image")
}

// runs says whether the component is a workload, which takes a compute
// profile and an environment.
func (c *projectComponent) runs() bool { return runs(c.document) }

func runs(component any) bool {
	return text(object(component, fieldSpec), "type") != typeExternal
}

// only is the project's one component, when one node runs it and nothing else.
// what names the thing that applies to no particular component of several.
func (p *projectPlan) only(what string) (*projectComponent, error) {
	if len(p.project.Components) == 1 && len(p.nodes()) == 1 && len(p.components) == 1 {
		return p.components[0], nil
	}

	return nil, &UsageError{Err: repoerrors.Errorf(
		"%s applies to a project with one component, and the blueprint of this one has %d nodes; set it in the project's documents",
		what, len(p.nodes()))}
}

// applySize runs the project's one component on a compute profile.
func (p *projectPlan) applySize(size string) error {
	size = strings.TrimSpace(size)
	if size == "" {
		return nil
	}

	component, err := p.only("--size")
	if err != nil {
		return err
	}

	if !component.runs() {
		return &UsageError{Err: repoerrors.Errorf("--size: the component %s runs nothing", component.name)}
	}

	ensureObject(object(p.nodes(), component.nodes[0]), fieldCompute)["profile"] = size

	return nil
}

// applyEnv gives the project's one component environment variables.
func (p *projectPlan) applyEnv(env map[string]string) error {
	if len(env) == 0 {
		return nil
	}

	component, err := p.only("--env")
	if err != nil {
		return err
	}

	if !component.runs() {
		return &UsageError{Err: repoerrors.Errorf("--env: the component %s runs nothing", component.name)}
	}

	for _, key := range sortedKeys(env) {
		parameter, value, err := setEnv(component.document, p.blueprint, component.nodes[0], key, env[key])
		if err != nil {
			return &UsageError{Err: err}
		}

		if parameter != "" {
			p.parameters[parameter] = value
		}
	}

	pruneEmpty(object(p.nodes(), component.nodes[0]), fieldBindings)

	return nil
}

// unsized are the nodes that run a component of the project and name no
// compute profile.
func (p *projectPlan) unsized() []string {
	var names []string

	for _, component := range p.components {
		for _, node := range component.nodes {
			if component.runs() && object(p.nodes(), node, fieldCompute) == nil {
				names = append(names, node)
			}
		}
	}

	return names
}

// plan is the documents as a deployPlan. Every image must be known by now.
func (p *projectPlan) plan() *deployPlan {
	plan := &deployPlan{
		slug: p.project.Slug, blueprint: p.render, blueprintSource: writtenAt{p.project.Blueprint},
		project: true, parameters: p.parameters,
	}

	for _, component := range p.components {
		plan.components = append(plan.components, &componentPlan{
			slug:   component.slug,
			source: writtenAt{component.source},
			render: func(revision int) any { return atRevision(component.document, revision) },
			image:  component.image(),
			built:  component.built,
		})
	}

	return plan
}

// render is the blueprint with each component file it names replaced by the
// component revision published from it.
func (p *projectPlan) render(revision int, published map[string]*ensured, profile string) any {
	blueprint := cloneObject(atRevision(p.blueprint, revision))
	nodes := object(blueprint, fieldSpec, fieldNodes)

	for _, component := range p.components {
		for _, name := range component.nodes {
			node := object(nodes, name)
			node[fieldComponent] = published[component.slug].id
			node[fieldRevision] = published[component.slug].revision
		}
	}

	for _, name := range p.unsized() {
		object(nodes, name)[fieldCompute] = map[string]any{"profile": profile}
	}

	return blueprint
}
