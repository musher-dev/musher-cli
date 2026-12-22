// Package project finds a Musher project and checks the documents of an item:
// a project's .musher/ directory, or any directory holding a blueprint.yaml, a
// listing.yaml or an agent.yaml.
//
// It works on local files and never uses a network. [Validate] runs the parser
// and structural phases of internal/document, then the rules [Rules] lists,
// which compare a document with the files around it. The other semantic rules of
// the specifications are not here, so a document that passes is not known to be
// valid at the specifications' document scope.
package project

import (
	"fmt"
	"os"
	"path/filepath"

	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

const (
	// Directory is the name of a project's item root (project v2 §3).
	Directory = ".musher"
	// ConfigFile is the document that marks a project, inside Directory.
	ConfigFile = "config.yaml"
)

// IncompleteError reports a .musher/ directory with no config, which is not a
// project yet.
type IncompleteError struct {
	Directory string
}

// Error implements the error interface.
func (e *IncompleteError) Error() string {
	return fmt.Sprintf("%s has no %s", e.Directory, ConfigFile)
}

// Find returns the .musher/ directory of the project that holds a directory:
// the nearest one, from start up to the root of its git repository. The home
// directory is never a project, and nothing above it is looked at. It returns
// "" when there is none, and an [IncompleteError] when the nearest .musher/ has
// no config.
func Find(start string) (string, error) {
	// With no home directory there is none to leave out.
	home, _ := os.UserHomeDir() //nolint:errcheck // see above

	return find(start, home)
}

func find(start, home string) (string, error) {
	directory, err := filepath.Abs(start)
	if err != nil {
		return "", clierrors.Errorf("find the absolute path of %s: %w", start, err)
	}

	for !sameFile(directory, home) {
		candidate := filepath.Join(directory, Directory)
		if isDirectory(candidate) {
			return candidate, requireConfig(candidate)
		}

		parent := filepath.Dir(directory)
		if parent == directory || exists(filepath.Join(directory, ".git")) {
			break
		}

		directory = parent
	}

	return "", nil
}

func requireConfig(root string) error {
	if !hasConfig(root) {
		return &IncompleteError{Directory: root}
	}

	return nil
}

func hasConfig(root string) bool {
	return isRegular(filepath.Join(root, ConfigFile))
}

func sameFile(one, other string) bool {
	if other == "" {
		return false
	}

	first, err := os.Stat(one)
	if err != nil {
		return false
	}

	second, err := os.Stat(other)

	return err == nil && os.SameFile(first, second)
}

func exists(path string) bool {
	_, err := os.Stat(path)

	return err == nil
}

func isDirectory(path string) bool {
	info, err := os.Stat(path)

	return err == nil && info.IsDir()
}

func isRegular(path string) bool {
	info, err := os.Stat(path)

	return err == nil && info.Mode().IsRegular()
}
