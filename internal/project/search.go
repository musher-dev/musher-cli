package project

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// dependencies is where JavaScript packages are installed. A package can hold
// documents of its own, and they are not the repository's.
const dependencies = "node_modules"

// search checks every project and item below a directory that is neither, in
// the order of their paths. It follows no symbolic link, and looks neither in
// node_modules nor in a hidden directory other than [Directory].
//
// Nobody named what it finds, so what cannot be checked does not stop the rest:
// a .musher/ with no config is listed as incomplete, and a directory that
// cannot be read as skipped. found says whether there was anything to check.
func (r *Report) search(directory string) (found bool, err error) {
	entries, unreadable := os.ReadDir(directory)
	if unreadable != nil {
		r.skip(directory, "it cannot be read")

		return false, nil //nolint:nilerr // reported as skipped, and the search goes on
	}

	for _, entry := range entries {
		if entry.Name() == Directory && entry.Type()&fs.ModeSymlink != 0 {
			r.skip(filepath.Join(directory, Directory), "it is a symbolic link, which a search does not follow")
		}

		if !entry.IsDir() || !searched(entry.Name()) {
			continue
		}

		child := filepath.Join(directory, entry.Name())

		held, err := r.addFound(child)
		if err != nil {
			return false, err
		}

		found = found || held
	}

	return found, nil
}

// addFound checks what a directory of a search holds, and below it. A project
// can have others below it. An item cannot: every YAML file below it is its own.
func (r *Report) addFound(directory string) (found bool, err error) {
	switch root := filepath.Join(directory, Directory); {
	case isPlainDirectory(root):
		if err := r.addProject(root); err != nil {
			return false, err
		}

		_, err := r.search(directory)

		return true, err
	case holdsItem(directory):
		opened, err := openItem(directory)
		if err != nil {
			return false, err
		}

		return true, r.addItem(opened)
	default:
		return r.search(directory)
	}
}

// addProject checks a project that a search found, or lists it as incomplete.
func (r *Report) addProject(root string) error {
	if !hasConfig(root) {
		r.Incomplete = append(r.Incomplete, filepath.ToSlash(root))

		return nil
	}

	opened, err := openItem(root)
	if err != nil {
		return err
	}

	return r.addItem(opened)
}

func (r *Report) skip(name, reason string) {
	r.Skipped = append(r.Skipped, Skipped{File: filepath.ToSlash(name), Reason: reason})
}

func searched(name string) bool {
	return name != dependencies && !strings.HasPrefix(name, ".")
}

// isPlainDirectory says whether a path is a directory and not a link to one.
func isPlainDirectory(path string) bool {
	info, err := os.Lstat(path)

	return err == nil && info.IsDir()
}
