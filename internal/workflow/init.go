package workflow

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/musher-dev/musher-cli/internal/deployspec"
	"github.com/musher-dev/musher-cli/internal/document"
	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/project"
	"github.com/musher-dev/musher-cli/internal/safeio"
)

// InitOptions says what `musher init` was asked for.
type InitOptions struct {
	// Directory is the one that gets a .musher/.
	Directory string
	// Name is the project's slug. Empty takes the one its documents state,
	// or else makes one from the directory's name.
	Name string
	// Repository is where the config is to say the image goes. Empty leaves it
	// out.
	Repository string
	// Bare writes the config and nothing else.
	Bare bool
	// Force replaces the documents init writes when they exist.
	Force bool
}

// ProjectInit works out which documents a directory lacks to be a project. It
// writes nothing.
type ProjectInit struct {
	// Slug is the project's. It is empty when nothing says what it is: set it
	// before asking for the files.
	Slug string
	// DirectoryName is the name that Slug was made from, or that none could be
	// made from. It is empty when the slug was stated somewhere.
	DirectoryName string
	// Converts is the musher.yaml whose app the documents are to describe, or
	// "".
	Converts string
	// Unread is a musher.yaml that is left as it is and not converted, or "".
	Unread string
	// Size is the compute profile of the node in a new blueprint. Empty leaves
	// it out, for the project's author to add. Set it before asking for the
	// files, when [ProjectInit.NeedsSize] says so.
	Size string

	options  InitOptions
	contents *project.Contents
	app      *deployspec.App
	comments bool
	waits    bool
}

// InitFiles are the documents a directory needs to be a project.
type InitFiles struct {
	// Files are in the order to write them in. One that stays as it is has no
	// content.
	Files []project.File
	// Lost says what a musher.yaml set that no document can hold.
	Lost []string
	// Notes say what the user has to do for the project to be of use, and what
	// a conversion added.
	Notes []string
}

// OpenInit reads a directory and decides what `musher init` does with it. An
// error the user can mend is a [UsageError] or a [project.PathError].
func OpenInit(options InitOptions) (*ProjectInit, error) {
	options.Name, options.Repository = strings.TrimSpace(options.Name), strings.TrimSpace(options.Repository)

	if options.Name != "" && !slugPattern.MatchString(options.Name) {
		return nil, usagef("%q is not a project name: it takes 2 to 63 lowercase letters, digits and hyphens, starting with a letter",
			options.Name)
	}

	if options.Repository != "" {
		if err := deployspec.ValidateRepository(options.Repository); err != nil {
			return nil, usagef("the image repository: %w", err)
		}
	}

	if info, err := os.Stat(options.Directory); err != nil || !info.IsDir() {
		return nil, &project.PathError{Path: options.Directory, Reason: "is not a directory"}
	}

	if project.IsHome(options.Directory) {
		return nil, usagef("the home directory is never a project; run this in the directory of an app")
	}

	contents, err := project.Survey(options.Directory)
	if err != nil {
		return nil, err //nolint:wrapcheck // callers read its type
	}

	opened := &ProjectInit{options: options, contents: contents}

	if err := opened.readApp(); err != nil {
		return nil, err
	}

	if err := opened.settleSlug(); err != nil {
		return nil, err
	}

	return opened, nil
}

func usagef(format string, args ...any) error {
	return &UsageError{Err: repoerrors.Errorf(format, args...)}
}

// readApp reads the directory's musher.yaml. A project that has its blueprint
// and its config already is not made from one again.
func (p *ProjectInit) readApp() error {
	path := deployspec.Discover(p.options.Directory)
	if path == "" {
		return nil
	}

	p.Unread = path

	finished := p.contents.Has(project.BlueprintFile) && p.contents.Has(project.ConfigFile)
	if finished && !p.options.Force {
		return nil
	}

	raw, err := safeio.ReadFile(path)
	if err != nil {
		return repoerrors.Errorf("read %s: %w", path, err)
	}

	app, err := deployspec.Parse(raw)
	if err != nil && p.options.Bare {
		// Only its name would be read.
		return nil
	}

	if err != nil {
		return &InvalidAppError{Path: path, Err: err}
	}

	p.app = app

	if !p.options.Bare {
		p.Converts, p.Unread, p.comments = path, "", deployspec.HasComments(raw)
	}

	return nil
}

// InvalidAppError is a musher.yaml that cannot be converted, because it is not
// valid itself.
type InvalidAppError struct {
	Path string
	Err  error
}

func (e *InvalidAppError) Error() string { return e.Err.Error() }
func (e *InvalidAppError) Unwrap() error { return e.Err }

// settleSlug finds the one slug that everything there states.
func (p *ProjectInit) settleSlug() error {
	var stated []project.StatedSlug

	for _, found := range p.contents.Slugs() {
		// A document that is about to be replaced has no say against --name.
		if p.options.Name != "" && p.replaces(found.Path) {
			continue
		}

		found.Path = shownPath(p.options.Directory, project.Directory, found.Path)
		stated = append(stated, found)
	}

	if p.app != nil {
		path := deployspec.Discover(p.options.Directory)
		stated = append(stated, project.StatedSlug{Path: shownPath(path), Slug: p.app.Metadata.Name})
	}

	if p.options.Name != "" {
		stated = append(stated, project.StatedSlug{Path: "--name", Slug: p.options.Name})
	}

	if len(stated) == 0 {
		absolute, err := filepath.Abs(p.options.Directory)
		if err != nil {
			return repoerrors.Errorf("find the absolute path of %s: %w", p.options.Directory, err)
		}

		p.DirectoryName = filepath.Base(absolute)
		p.Slug = SlugFromName(p.DirectoryName)

		return nil
	}

	p.Slug = stated[0].Slug

	says := make([]string, len(stated))
	agree := true

	for i := range stated {
		says[i] = stated[i].Path + " says " + stated[i].Slug
		agree = agree && stated[i].Slug == p.Slug
	}

	if !agree {
		return usagef("the project has more than one name: %s", strings.Join(says, ", "))
	}

	return nil
}

func shownPath(elements ...string) string { return filepath.ToSlash(filepath.Join(elements...)) }

// replaces says whether a document that exists is written over.
func (p *ProjectInit) replaces(name string) bool {
	if !p.options.Force {
		return false
	}

	return name == project.ConfigFile || (name == project.BlueprintFile && !p.options.Bare)
}

// keepsBlueprint says whether the project's own blueprint stays.
func (p *ProjectInit) keepsBlueprint() bool {
	return p.contents.Has(project.BlueprintFile) && !p.replaces(project.BlueprintFile)
}

// Finished says that the directory is a project, and that nothing is replaced.
func (p *ProjectInit) Finished() bool {
	return !p.options.Force && p.contents.Has(project.ConfigFile) && !p.NeedsRecipe() && p.Converts == "" &&
		(p.options.Bare || p.keepsBlueprint() || !p.wantsBlueprint())
}

// IsNew says that no document describes an app yet, and that one is to be
// described from what the directory holds.
func (p *ProjectInit) IsNew() bool {
	return p.NeedsRecipe() && !p.contents.Has(project.BlueprintFile) && len(p.contents.Components()) == 0
}

// WaitForApp makes a project of a directory that has nothing to build yet: only
// its config. Running init again once there is an app adds the rest. It is for
// a directory that [ProjectInit.IsNew].
func (p *ProjectInit) WaitForApp() { p.waits = true }

// Waits says that [ProjectInit.WaitForApp] was called.
func (p *ProjectInit) Waits() bool { return p.waits }

// wantsBlueprint says whether init adds a blueprint. It does not to an item
// that is published as something else, nor to several components: which of them
// run, and who can reach them, is for their author to say.
func (p *ProjectInit) wantsBlueprint() bool {
	if p.options.Bare || p.waits || p.keepsBlueprint() {
		return false
	}

	return p.Converts != "" || p.contents.Has(project.BlueprintFile) ||
		(!p.contents.Listed() && len(p.contents.Components()) < 2)
}

// NeedsRecipe says whether a component is written from a [ScaffoldInput].
func (p *ProjectInit) NeedsRecipe() bool {
	switch {
	case p.options.Bare || p.waits || p.Converts != "":
		return false
	case p.keepsBlueprint():
		return len(p.contents.MissingComponents()) > 0
	case p.options.Force:
		return p.wantsBlueprint()
	default:
		return p.wantsBlueprint() && len(p.contents.Components()) == 0
	}
}

// NeedsSize says whether a blueprint is written whose node has no compute
// profile yet: one that runs a workload, and that no musher.yaml gave a size.
func (p *ProjectInit) NeedsSize() bool {
	if !p.wantsBlueprint() || (p.Converts != "" && strings.TrimSpace(p.app.Spec.Size) != "") {
		return false
	}

	return p.Converts != "" || p.NeedsRecipe() || runs(p.contents.Value(p.contents.Components()[0]))
}

// Files lists the project's documents and writes those it lacks. input is read
// when [ProjectInit.NeedsRecipe] says so, and can be nil otherwise.
func (p *ProjectInit) Files(input *ScaffoldInput) (*InitFiles, error) {
	if !slugPattern.MatchString(p.Slug) {
		return nil, usagef("%q is not a project name", p.Slug)
	}

	documents, err := p.documents(input)
	if err != nil {
		return nil, err
	}

	result := &InitFiles{}
	if p.Converts != "" {
		result.Lost = lostFrom(p.app)
		if p.comments {
			result.Lost = append(result.Lost, "the comments")
		}

		if probe := object(documents.component, fieldSpec, fieldWorkload, "health", "readiness", "tcp"); probe != nil {
			result.Notes = append(result.Notes, "Added a readiness probe to "+shownPath(p.options.Directory, project.Directory, componentPath(p.Slug))+
				", because the platform refuses a public endpoint without one. It waits for the port of "+text(probe, "endpoint")+
				" to accept connections. Change it if the app has a better check")
		}
	}

	if !p.options.Bare {
		if err := p.addBlueprint(result, documents); err != nil {
			return nil, err
		}

		for _, name := range []string{project.ListingFile, project.AgentFile} {
			if p.contents.Has(name) {
				result.keep(name)
			}
		}

		if err := p.addComponents(result, documents); err != nil {
			return nil, err
		}
	}

	return result, p.addConfig(result, documents)
}

// documents are what a new app or a converted one consists of, or nil when the
// component is there already.
func (p *ProjectInit) documents(input *ScaffoldInput) (*projectDocuments, error) {
	if p.Converts != "" {
		documents, err := convertApp(p.app)
		if err != nil {
			return nil, err
		}

		if p.options.Repository != "" {
			if documents.repository == "" {
				return nil, usagef("--repository says where to push an image that is built, and %s runs one that exists", shownPath(p.Converts))
			}

			documents.repository = p.options.Repository
		}

		return documents, nil
	}

	if !p.NeedsRecipe() {
		return nil, nil //nolint:nilnil // nothing is written from a recipe
	}

	if input == nil {
		return nil, repoerrors.Errorf("a component needs a recipe")
	}

	kind := strings.ToUpper(strings.TrimSpace(input.Kind))
	if kind != "" && !isKind(kind) {
		return nil, usagef("the kind %q is not SERVICE, WORKER or JOB", input.Kind)
	}

	return scaffold(p.Slug, p.options.Repository, input)
}

// addBlueprint adds the blueprint, when there is one or there is to be one.
func (p *ProjectInit) addBlueprint(result *InitFiles, documents *projectDocuments) error {
	if p.keepsBlueprint() {
		result.keep(project.BlueprintFile)

		return nil
	}

	if p.waits {
		result.Notes = append(result.Notes, "Nothing here to build yet. Run 'musher init' again once there is an app, or pass --dockerfile or --buildpacks")

		return nil
	}

	if !p.wantsBlueprint() {
		result.Notes = append(result.Notes, "There is no "+project.BlueprintFile+
			", so 'musher deploy' has nothing to deploy. Add one that says which components run")

		return nil
	}

	blueprint, err := p.newBlueprint(result, documents)
	if err != nil {
		return err
	}

	if size := strings.TrimSpace(p.Size); size != "" && p.NeedsSize() {
		for _, node := range object(blueprint, fieldSpec, fieldNodes) {
			ensureObject(object(node), fieldCompute)["profile"] = size
		}
	}

	file, err := projectFile(project.BlueprintFile, document.Blueprint, blueprint)
	if err != nil {
		return err
	}

	result.Files = append(result.Files, file)

	return nil
}

// newBlueprint is the blueprint of a new app, or one that runs the component
// that is there. A blueprint has to use every component of its item
// (blueprint v2, BP-ID-003).
func (p *ProjectInit) newBlueprint(result *InitFiles, documents *projectDocuments) (map[string]any, error) {
	existing := p.contents.Components()

	if documents == nil {
		name := existing[0]
		stem := strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))
		result.Notes = append(result.Notes, "The new "+project.BlueprintFile+" runs "+name+
			" and makes nothing public. To let anyone reach an endpoint, add its name to the node's exposure as PUBLIC")

		return generic(map[string]any{
			"specVersion": "v2",
			"kind":        "BLUEPRINT",
			fieldMetadata: map[string]any{"slug": p.Slug, fieldRevision: 1, "description": "Runs " + p.Slug + "."},
			fieldSpec:     map[string]any{fieldNodes: map[string]any{stem: map[string]any{fieldComponent: "./" + name}}},
		})
	}

	mine := componentPath(p.Slug)
	unused := slices.DeleteFunc(slices.Clone(existing), func(name string) bool { return name == mine })

	if len(unused) > 0 {
		return nil, usagef("the new %s would not run %s, and a project runs every component it has; move that away, or write %s yourself",
			project.BlueprintFile, strings.Join(unused, ", "), project.BlueprintFile)
	}

	if len(existing) > 0 && !p.options.Force && !p.sameComponent(mine, documents) {
		return nil, usagef("%s is there already and is not what %s converts to; move it away, or pass --force to replace it",
			shownPath(p.options.Directory, project.Directory, mine), shownPath(p.Converts))
	}

	return documents.blueprint, nil
}

// sameComponent says whether a component document is the one that would be
// written.
func (p *ProjectInit) sameComponent(name string, documents *projectDocuments) bool {
	written, err := generic(documents.component)
	if err != nil {
		return false
	}

	there, err := generic(p.contents.Value(name))

	return err == nil && reflect.DeepEqual(there, written)
}

// addComponents adds the components that are there, and the one that a
// blueprint needs.
func (p *ProjectInit) addComponents(result *InitFiles, documents *projectDocuments) error {
	mine := componentPath(p.Slug)
	existing := p.contents.Components()

	for _, name := range existing {
		if name != mine || !p.options.Force || documents == nil {
			result.keep(name)
		}
	}

	if p.keepsBlueprint() {
		needed, err := p.neededBy(documents, mine)
		if err != nil || !needed {
			return err
		}
	}

	if documents == nil || (slices.Contains(existing, mine) && !p.options.Force) {
		return nil
	}

	file, err := projectFile(mine, document.Component, documents.component)
	if err != nil {
		return err
	}

	result.Files = append(result.Files, file)

	return nil
}

// neededBy says whether the blueprint that is there lacks the component init
// writes, and refuses one that would still lack something afterwards.
func (p *ProjectInit) neededBy(documents *projectDocuments, mine string) (bool, error) {
	blueprint := shownPath(p.options.Directory, project.Directory, project.BlueprintFile)
	missing := p.contents.MissingComponents()

	for _, name := range sortedKeys(missing) {
		if name != mine {
			return false, usagef("%s runs %s, which is not there; write it, or take it out of the blueprint", blueprint, name)
		}
	}

	exposed, needed := missing[mine]
	if !needed {
		if documents != nil && !slices.Contains(p.contents.Components(), mine) {
			return false, usagef("%s is there already and does not run %s, which %s converts to; move it away, or pass --force to replace it",
				blueprint, mine, shownPath(p.Converts))
		}

		return false, nil
	}

	endpoints := object(documents.component, fieldSpec, fieldWorkload, "endpoints")
	for _, name := range exposed {
		if endpoints[name] == nil {
			return false, usagef("%s exposes the endpoint %q of %s, which is not there and would not have it; write the component yourself",
				blueprint, name, mine)
		}
	}

	return true, nil
}

// addConfig adds the config, which is always the last.
func (p *ProjectInit) addConfig(result *InitFiles, documents *projectDocuments) error {
	stem, repository, err := p.image(documents)
	if err != nil {
		return err
	}

	if p.contents.Has(project.ConfigFile) && !p.options.Force {
		result.keep(project.ConfigFile)

		if repository != "" && p.contents.Repository(stem) != repository {
			result.Notes = append(result.Notes, "To push the image to "+repository+", set spec.images."+stem+" to it in "+
				shownPath(p.options.Directory, project.Directory, project.ConfigFile)+", which was there already")
		}

		return nil
	}

	file, err := projectFile(project.ConfigFile, document.Project, configDocument(p.Slug, stem, repository))
	if err != nil {
		return err
	}

	result.Files = append(result.Files, file)

	return nil
}

// image is the component whose image goes to a repository, and the repository.
func (p *ProjectInit) image(documents *projectDocuments) (stem, repository string, err error) {
	if documents != nil {
		return documents.slug, documents.repository, nil
	}

	if p.options.Repository == "" {
		return "", "", nil
	}

	if p.waits {
		return "", "", usagef("--repository says where to push an image, and there is nothing here to build yet; " +
			"pass --dockerfile or --buildpacks as well, or leave it out")
	}

	builds := p.contents.Builds()
	if len(builds) != 1 {
		return "", "", usagef("--repository names one repository, and the project builds %d images; set spec.images in its %s",
			len(builds), project.ConfigFile)
	}

	return builds[0], p.options.Repository, nil
}

func (f *InitFiles) keep(name string) {
	f.Files = append(f.Files, project.File{Path: project.Directory + "/" + name})
}
