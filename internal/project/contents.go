package project

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"

	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// BlueprintFile is the document that says what a project runs, inside
// [Directory].
const BlueprintFile = "blueprint.yaml"

// ListingFile and AgentFile are the documents that present a project, inside
// [Directory].
const (
	ListingFile = "listing.yaml"
	AgentFile   = "agent.yaml"
)

// Contents is what the .musher/ directory of a directory holds, finished or
// not. Paths in it are inside .musher/, with forward slashes.
type Contents struct {
	item *item
}

// StatedSlug is a document that states a slug.
type StatedSlug struct {
	Path string
	Slug string
}

// Survey reads the .musher/ directory of a directory. There may be none, and
// it may lack any of its documents. The error is a [PathError] when it holds
// something that cannot be read as a document, or is not a directory itself.
func Survey(directory string) (*Contents, error) {
	root := filepath.Join(directory, Directory)

	info, err := os.Lstat(root)
	if errors.Is(err, fs.ErrNotExist) {
		return &Contents{item: &item{root: root}}, nil
	}

	if err != nil {
		return nil, clierrors.Errorf("read %s: %w", root, err)
	}

	if reason := notADirectory(info); reason != "" {
		return nil, &PathError{Path: root, Reason: reason}
	}

	opened, err := openItem(root)
	if err != nil {
		return nil, err
	}

	for _, file := range opened.files {
		if file.source == nil {
			return nil, &PathError{
				Path:   filepath.Join(root, filepath.FromSlash(file.path)),
				Reason: "cannot be used: " + file.refused[0].Message,
			}
		}
	}

	return &Contents{item: opened}, nil
}

// Has says whether a document is there.
func (c *Contents) Has(name string) bool {
	return c.file(name) != nil
}

// Slugs are the slugs that the project's own documents state, in the order of
// their files.
func (c *Contents) Slugs() []StatedSlug {
	names := []string{ConfigFile}
	for _, name := range itemDocuments {
		names = append(names, name)
	}

	var stated []StatedSlug

	for _, file := range c.item.files {
		if slug, isText := lookup(file.source.Value(), "metadata", "slug").(string); isText && slices.Contains(names, file.path) {
			stated = append(stated, StatedSlug{Path: file.path, Slug: slug})
		}
	}

	return stated
}

// Listed says whether the directory holds a listing or an agent.
func (c *Contents) Listed() bool {
	return c.Has(ListingFile) || c.Has(AgentFile)
}

// Components are the paths of the component documents.
func (c *Contents) Components() []string {
	var names []string
	for _, file := range c.item.components() {
		names = append(names, file.path)
	}

	return names
}

// Builds are the names the config knows components by that have a build and no
// image.
func (c *Contents) Builds() []string {
	var stems []string

	for _, file := range c.item.components() {
		if awaitsBuild(rootOf(file.source)) {
			stems = append(stems, file.stem())
		}
	}

	return stems
}

// Repository is where the config says a component's image goes, or "".
func (c *Contents) Repository(stem string) string {
	config := c.file(ConfigFile)
	if config == nil {
		return ""
	}

	repository, _ := lookup(config.source.Value(), "spec", "images", stem).(string) //nolint:errcheck // "" when it says nothing

	return repository
}

// Value is a document as JSON values, or nil when it is not there.
func (c *Contents) Value(name string) any {
	file := c.file(name)
	if file == nil {
		return nil
	}

	return file.source.Value()
}

// MissingComponents are the files that the blueprint names and that are not
// there, with the endpoints it exposes of each.
func (c *Contents) MissingComponents() map[string][]string {
	missing := map[string][]string{}
	nodes, _ := lookup(c.Value(BlueprintFile), "spec", "nodes").(map[string]any) //nolint:errcheck // a nil map has no nodes

	for _, node := range nodes {
		reference, _ := lookup(node, "componentRef").(string) //nolint:errcheck // "" is not local
		if !isLocal(reference) || exists(c.item.resolve(reference)) {
			continue
		}

		name := path.Clean(reference)
		exposure, _ := lookup(node, "exposure").(map[string]any) //nolint:errcheck // a nil map exposes nothing
		missing[name] = append(missing[name], slices.Sorted(maps.Keys(exposure))...)
	}

	return missing
}

func (c *Contents) file(name string) *itemFile {
	for _, file := range c.item.files {
		if file.path == name {
			return file
		}
	}

	return nil
}

// IsHome says whether a directory is the user's home directory, where [Find]
// never finds a project.
func IsHome(directory string) bool {
	home, err := os.UserHomeDir()

	return err == nil && sameFile(directory, home)
}
