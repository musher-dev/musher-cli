package project

import (
	"path/filepath"
	"slices"

	"github.com/musher-dev/musher-cli/internal/document"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// Project is a project's documents as they were written, for a command that
// builds or deploys them.
type Project struct {
	// Slug is the project's name, from its config.
	Slug string
	// Directory is the .musher/ directory, named as it was given to [Load].
	Directory string
	// Source is the directory that holds it: what a component is built from
	// (project v2 §5).
	Source string
	// Images are the repositories the config names, by component stem.
	Images     map[string]string
	Components []*Component
	// Blueprint is nil when the project has none.
	Blueprint *document.Document
	// Unfinished are the problems that say what the documents still lack: a
	// node's compute, which a deploy fills in, and what the platform wants of a
	// component before it publishes it.
	Unfinished []Diagnostic

	item *item
}

// Component is a component document of a project.
type Component struct {
	// Stem is the file's name without its ending: how the config names it.
	Stem     string
	Document *document.Document

	resolved string
}

// Load validates a project and returns its documents, both from one reading of
// the files. The project is nil when a document is wrong, and not when one is
// only unfinished: see [Project.Unfinished]. The error is an [IncompleteError]
// when the directory has no config.
func Load(directory string) (*Project, *Report, error) {
	if err := requireConfig(directory); err != nil {
		return nil, nil, err
	}

	opened, err := openItem(directory)
	if err != nil {
		return nil, nil, err
	}

	report := newReport()
	if err := report.addItem(opened); err != nil {
		return nil, nil, err
	}

	report.conclude()

	unfinished, wrong := report.unfinished()
	if wrong {
		return nil, report, nil
	}

	loaded := newProject(opened)
	loaded.Unfinished = unfinished

	return loaded, report, nil
}

// unfinished lists what the documents lack, and says whether anything else is
// wrong with them.
func (r *Report) unfinished() (lacking []Diagnostic, wrong bool) {
	for i := range r.Documents {
		for j := range r.Documents[i].Diagnostics {
			found := &r.Documents[i].Diagnostics[j]

			switch {
			case !isError(found):
			case found.rule == RuleComputeRequired, found.rule == RuleFinishedComponent:
				lacking = append(lacking, *found)
			default:
				wrong = true
			}
		}
	}

	return lacking, wrong
}

// Slug reads a project's name, and nothing else of it, so that it works while a
// document is being edited. It is empty when the config does not give one. The
// error is an [IncompleteError] when the directory has no config.
func Slug(directory string) (string, error) {
	if err := requireConfig(directory); err != nil {
		return "", err
	}

	opened, err := newItem(directory)
	if err != nil {
		return "", err
	}

	config := opened.read(ConfigFile).source
	if config == nil {
		return "", nil
	}

	refused, err := config.ValidateStructure(document.Project)
	if err != nil {
		return "", clierrors.Errorf("check %s: %w", ConfigFile, err)
	}

	if len(refused) > 0 {
		return "", nil
	}

	slug, _ := lookup(config.Value(), "metadata", "slug").(string) //nolint:errcheck // the schema requires a string

	return slug, nil
}

// ConfigOnly says that the project has its config and nothing it could run or
// present: it marks a directory, and has no app yet.
func (p *Project) ConfigOnly() bool {
	for _, file := range p.item.files {
		if slices.Contains([]string{BlueprintFile, ListingFile, AgentFile}, file.path) {
			return false
		}
	}

	return len(p.Components) == 0
}

func newProject(opened *item) *Project {
	loaded := &Project{Directory: opened.root, Source: filepath.Dir(opened.root), Images: map[string]string{}, item: opened}

	for _, file := range opened.files {
		switch file.path {
		case ConfigFile:
			loaded.Slug, _ = lookup(file.source.Value(), "metadata", "slug").(string)   //nolint:errcheck // the schema requires a string
			images, _ := lookup(file.source.Value(), "spec", "images").(map[string]any) //nolint:errcheck // absent when there are none

			for stem, repository := range images {
				loaded.Images[stem], _ = repository.(string) //nolint:errcheck // the schema requires a string
			}
		case itemDocuments[document.Blueprint]:
			loaded.Blueprint = file.source
		}
	}

	for _, file := range opened.components() {
		loaded.Components = append(loaded.Components, &Component{
			Stem: file.stem(), Document: file.source, resolved: file.resolved,
		})
	}

	return loaded
}

// Component finds the component document a componentRef of the blueprint names,
// or nil when the reference is to a catalog, or to a file that is no component.
func (p *Project) Component(reference string) *Component {
	if !isLocal(reference) {
		return nil
	}

	target := p.item.resolve(reference)

	for _, component := range p.Components {
		if component.resolved == target {
			return component
		}
	}

	return nil
}
