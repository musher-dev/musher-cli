package project

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// The permissions of what [Write] creates.
const (
	directoryMode = 0o755
	fileMode      = 0o644
)

// File is a document to write. A nil Content is a file that is there and
// stays as it is.
type File struct {
	// Path is relative to the directory that holds .musher/, with forward
	// slashes.
	Path    string
	Content []byte
}

// WriteStatus says what became of a file.
type WriteStatus string

// What becomes of a file. In a dry run, it is what would.
const (
	StatusFound    WriteStatus = "found"
	StatusCreated  WriteStatus = "created"
	StatusReplaced WriteStatus = "replaced"
)

// WriteOptions says what [Write] may do.
type WriteOptions struct {
	// Replace writes over files that exist. Without it they are left alone.
	Replace bool
	// DryRun checks everything and writes nothing.
	DryRun bool
}

// Write writes documents into a directory, in their order, and says what
// became of each. It looks at them all before it writes the first.
//
// Nothing is written outside the directory: a symbolic link at a path to be
// written, or on the way to it, is refused with a [PathError]. A file is
// complete as soon as it is there, so that what an interrupted run has left
// can be kept.
func Write(directory string, files []File, options WriteOptions) ([]WriteStatus, error) {
	root, err := os.OpenRoot(directory)
	if err != nil {
		return nil, clierrors.Errorf("open %s: %w", directory, err)
	}

	defer func() { _ = root.Close() }() //nolint:errcheck // every file is closed already

	statuses := make([]WriteStatus, len(files))

	for i := range files {
		if statuses[i], err = statusOf(root, &files[i], options.Replace); err != nil {
			return nil, err
		}
	}

	if options.DryRun {
		return statuses, nil
	}

	for i := range files {
		if statuses[i] == StatusFound {
			continue
		}

		if err := put(root, &files[i], statuses[i] == StatusReplaced); err != nil {
			return nil, clierrors.Errorf("write %s: %w", filepath.ToSlash(filepath.Join(directory, files[i].Path)), err)
		}
	}

	return statuses, nil
}

// statusOf decides what to do with a file, and refuses one that cannot be
// written safely.
func statusOf(root *os.Root, file *File, replace bool) (WriteStatus, error) {
	if file.Content == nil {
		return StatusFound, nil
	}

	refuse := func(name, reason string) (WriteStatus, error) {
		return "", &PathError{Path: filepath.Join(root.Name(), filepath.FromSlash(name)), Reason: reason}
	}

	parts := strings.Split(path.Dir(file.Path), "/")
	for i := range parts {
		name := strings.Join(parts[:i+1], "/")

		info, err := root.Lstat(name)
		if errors.Is(err, fs.ErrNotExist) {
			return StatusCreated, nil
		}

		if err != nil {
			return "", clierrors.Errorf("read %s: %w", name, err)
		}

		if reason := notADirectory(info); reason != "" {
			return refuse(name, reason)
		}
	}

	info, err := root.Lstat(file.Path)

	switch {
	case errors.Is(err, fs.ErrNotExist):
		return StatusCreated, nil
	case err != nil:
		return "", clierrors.Errorf("read %s: %w", file.Path, err)
	case info.Mode()&fs.ModeSymlink != 0:
		return refuse(file.Path, "is a symbolic link, and nothing is written through one")
	case !info.Mode().IsRegular():
		return refuse(file.Path, "is not a file")
	case replace:
		return StatusReplaced, nil
	default:
		return StatusFound, nil
	}
}

// notADirectory says why documents are not written into something, or "".
func notADirectory(info fs.FileInfo) string {
	switch {
	case info.Mode()&fs.ModeSymlink != 0:
		return "is a symbolic link, and nothing is written through one"
	case !info.IsDir():
		return "is not a directory"
	default:
		return ""
	}
}

// put writes a file beside its place and then moves it there whole.
func put(root *os.Root, file *File, replace bool) error {
	directory, name := path.Split(file.Path)
	temporary := directory + "." + name + ".new"

	if err := root.MkdirAll(path.Clean(directory), directoryMode); err != nil {
		return clierrors.Errorf("make its directory: %w", err)
	}

	// An interrupted run can have left one.
	if err := root.Remove(temporary); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return clierrors.Errorf("remove what an earlier run left: %w", err)
	}

	defer func() { _ = root.Remove(temporary) }() //nolint:errcheck // it has moved, or the error is known already

	if err := fill(root, temporary, file.Content); err != nil {
		return err
	}

	if !replace {
		// A link fails where a file is, and a rename would replace it.
		err := root.Link(temporary, file.Path)
		if err == nil {
			return nil
		}

		if errors.Is(err, fs.ErrExist) {
			return clierrors.Errorf("something else has just created it")
		}

		// This file system has no links.
		if _, err := root.Lstat(file.Path); !errors.Is(err, fs.ErrNotExist) {
			return clierrors.Errorf("something else has just created it")
		}
	}

	if err := root.Rename(temporary, file.Path); err != nil {
		return clierrors.Errorf("move it into place: %w", err)
	}

	return nil
}

func fill(root *os.Root, name string, content []byte) error {
	opened, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, fileMode)
	if err != nil {
		return clierrors.Errorf("create it: %w", err)
	}

	if _, err := opened.Write(content); err != nil {
		_ = opened.Close() //nolint:errcheck // the write has failed already

		return clierrors.Errorf("fill it: %w", err)
	}

	if err := opened.Close(); err != nil {
		return clierrors.Errorf("fill it: %w", err)
	}

	return nil
}
