package project

import (
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/musher-dev/musher-cli/internal/document"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/safeio"
)

// mediaDirectory holds an item's images. Its YAML files, if any, are not read.
const mediaDirectory = "media"

// dnsLabel is core v2 §5.1's grammar for a slug.
var dnsLabel = regexp.MustCompile(`^[a-z][a-z0-9-]{0,61}[a-z0-9]$`)

// item is a directory of documents published as one unit (core v2 §4.1).
type item struct {
	// root is the directory as the caller wrote it, and resolved is where it is once
	// symbolic links are followed.
	root, resolved string
	// directory is the directory's own name.
	directory string
	files     []*itemFile
}

// itemFile is a YAML file of an item, outside its media directory.
type itemFile struct {
	// path is the file's path in the item, with forward slashes.
	path string
	// resolved is where the file is once symbolic links are followed.
	resolved string
	// source is nil when the file does not parse, and refused then says why.
	source  *document.Document
	refused []document.Diagnostic
}

func newItem(root string) (*item, error) {
	absolute, err := filepath.Abs(root)
	if err != nil {
		return nil, clierrors.Errorf("find the absolute path of %s: %w", root, err)
	}

	resolved, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return nil, clierrors.Errorf("open %s: %w", root, err)
	}

	return &item{root: root, resolved: resolved, directory: filepath.Base(absolute)}, nil
}

func openItem(root string) (*item, error) {
	opened, err := newItem(root)
	if err != nil {
		return nil, err
	}

	resolved := opened.resolved

	err = filepath.WalkDir(resolved, func(location string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		inside, err := filepath.Rel(resolved, location)
		if err != nil {
			return clierrors.Errorf("place %s in its item: %w", location, err)
		}

		if entry.IsDir() {
			if inside == mediaDirectory {
				return fs.SkipDir
			}

			return nil
		}

		if isYAML(entry.Name()) {
			opened.files = append(opened.files, opened.read(filepath.ToSlash(inside)))
		}

		return nil
	})
	if err != nil {
		return nil, clierrors.Errorf("read the files of %s: %w", root, err)
	}

	return opened, nil
}

func isYAML(name string) bool {
	return strings.HasSuffix(name, ".yaml") || strings.HasSuffix(name, ".yml")
}

// read parses a file of the item. A link that leads out of the item is not
// followed (core v2 §11): a reader of the item could not see what it brings in.
func (i *item) read(inside string) *itemFile {
	file := &itemFile{path: inside, resolved: i.resolve(inside)}
	name := filepath.Join(i.root, filepath.FromSlash(inside))

	if !contains(i.resolved, file.resolved) {
		file.refused = unreadable(name, "is a link to a file outside the item, which is not read")

		return file
	}

	file.source, file.refused = parseFile(name, file.resolved)

	return file
}

// resolve finds where a path of the item leads.
func (i *item) resolve(inside string) string {
	return follow(filepath.Join(i.resolved, filepath.FromSlash(inside)))
}

// parseFile parses the file at a location under the name a reader knows it by.
func parseFile(name, location string) (*document.Document, []document.Diagnostic) {
	if !isRegular(location) {
		return nil, unreadable(name, "is missing or is not a regular file")
	}

	file, err := safeio.Open(location)
	if err != nil {
		return nil, unreadable(name, "cannot be opened")
	}

	defer func() { _ = file.Close() }() //nolint:errcheck // nothing was written

	// One byte over the limit is enough for the parser to refuse the file.
	raw, err := io.ReadAll(io.LimitReader(file, document.MaxBytes+1))
	if err != nil {
		return nil, unreadable(name, "cannot be read")
	}

	return document.Parse(name, raw)
}

func unreadable(name, reason string) []document.Diagnostic {
	return []document.Diagnostic{{
		Code:     document.CodeInvalidYAML,
		Severity: document.SeverityError,
		Phase:    document.PhaseParser,
		Message:  "the file " + reason,
		File:     name,
	}}
}

// name is the item name (core v2 §4.1): the directory's name, except that a
// project's is the slug its config states. stated says it came from the config.
func (i *item) name() (name string, stated bool) {
	if i.directory != Directory {
		return i.directory, false
	}

	for _, file := range i.files {
		if file.path != ConfigFile || file.source == nil {
			continue
		}

		slug, isText := lookup(file.source.Value(), "metadata", "slug").(string)
		if isText && dnsLabel.MatchString(slug) {
			return slug, true
		}
	}

	return i.directory, false
}

// components are the item's component documents (core v2 §4.1).
func (i *item) components() []*itemFile {
	var found []*itemFile

	for _, file := range i.files {
		if file.source != nil && lookup(file.source.Value(), "kind") == "COMPONENT" {
			found = append(found, file)
		}
	}

	return found
}

// stem is a file's name without its .yaml or .yml ending.
func (f *itemFile) stem() string {
	base := path.Base(f.path)

	return strings.TrimSuffix(base, path.Ext(base))
}

// contains says whether a location is strictly inside a directory. Both must
// have their links followed already.
func contains(directory, location string) bool {
	inside, err := filepath.Rel(directory, location)

	return err == nil && inside != "." && filepath.IsLocal(inside)
}

// follow finds where a path leads through every symbolic link, whether or not
// anything is there: a broken link that points out of an item still leaves it.
func follow(location string) string {
	// As many links as Linux follows before it gives up on a loop.
	const maxLinks = 40

	for range maxLinks {
		if resolved, err := filepath.EvalSymlinks(location); err == nil {
			return resolved
		}

		parent := filepath.Dir(location)
		if parent == location {
			return location
		}

		target, err := os.Readlink(location)
		if err != nil {
			return filepath.Join(follow(parent), filepath.Base(location))
		}

		if !filepath.IsAbs(target) {
			// Joining cleans "..", which is only right from where the parent is.
			target = filepath.Join(follow(parent), target)
		}

		location = target
	}

	return location
}

// lookup finds a member of nested objects, or nil.
func lookup(value any, names ...string) any {
	for _, name := range names {
		object, _ := value.(map[string]any) //nolint:errcheck // a nil map holds nothing
		value = object[name]
	}

	return value
}
