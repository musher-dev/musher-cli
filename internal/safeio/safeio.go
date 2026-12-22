// Package safeio provides trusted filesystem helpers for musher-managed paths.
package safeio

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"time"

	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
)

// ReadFile centralizes trusted-path reads.
func ReadFile(path string) ([]byte, error) {
	data, err := os.ReadFile(path) //nolint:gosec // trusted path wrapper, callers validate input
	if err != nil {
		return nil, repoerrors.Errorf("read file: %w", err)
	}

	return data, nil
}

// ReadFileIfExists reads a file when present and reports whether it existed.
func ReadFileIfExists(path string) (data []byte, exists bool, err error) {
	data, err = ReadFile(path)
	if err == nil {
		return data, true, nil
	}

	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}

	return nil, false, err
}

// MkdirAll centralizes directory creation for known cache/config/project paths.
func MkdirAll(path string, perm os.FileMode) error {
	if err := os.MkdirAll(path, perm); err != nil {
		return repoerrors.Errorf("make directory: %w", err)
	}

	return nil
}

// WriteFile centralizes writes to trusted destinations.
func WriteFile(path string, data []byte, perm os.FileMode) error {
	if err := os.WriteFile(path, data, perm); err != nil {
		return repoerrors.Errorf("write file: %w", err)
	}

	return nil
}

// Open centralizes trusted-path opens.
func Open(path string) (*os.File, error) {
	file, err := os.Open(path) //nolint:gosec // trusted path wrapper, callers validate input
	if err != nil {
		return nil, repoerrors.Errorf("open file: %w", err)
	}

	return file, nil
}

// OpenFile centralizes trusted-path open flags.
func OpenFile(path string, flag int, perm os.FileMode) (*os.File, error) {
	file, err := os.OpenFile(path, flag, perm) //nolint:gosec // trusted path wrapper, callers validate input
	if err != nil {
		return nil, repoerrors.Errorf("open file: %w", err)
	}

	return file, nil
}

// WriteFileAtomic writes data to a file atomically using temp+rename.
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)

	tmpFile, err := os.CreateTemp(dir, filepath.Base(path)+".*.tmp")
	if err != nil {
		return repoerrors.Errorf("create temp file: %w", err)
	}

	tmp := tmpFile.Name()

	if _, writeErr := tmpFile.Write(data); writeErr != nil {
		_ = tmpFile.Close() //nolint:errcheck // best-effort cleanup
		_ = os.Remove(tmp)  //nolint:errcheck // best-effort cleanup

		return repoerrors.Errorf("write temp file: %w", writeErr)
	}

	if chmodErr := os.Chmod(tmp, perm); chmodErr != nil {
		_ = tmpFile.Close() //nolint:errcheck // best-effort cleanup
		_ = os.Remove(tmp)  //nolint:errcheck // best-effort cleanup

		return repoerrors.Errorf("chmod temp file: %w", chmodErr)
	}

	if closeErr := tmpFile.Close(); closeErr != nil {
		_ = os.Remove(tmp) //nolint:errcheck // best-effort cleanup
		return repoerrors.Errorf("close temp file: %w", closeErr)
	}

	if renameErr := replace(tmp, path, os.Rename); renameErr != nil {
		_ = os.Remove(tmp) //nolint:errcheck // best-effort cleanup
		return repoerrors.Errorf("replace file: %w", renameErr)
	}

	return nil
}

// replaceAttempts and replaceDelay bound how long a refused replacement is
// tried again: about a second in all.
const (
	replaceAttempts = 100
	replaceDelay    = 10 * time.Millisecond
)

// replace renames a file over another. Windows refuses that for a moment while
// another process, such as a second musher or a virus scanner, has the
// destination open. The destination is never removed first: if the rename then
// failed too, what the file held would be lost.
func replace(source, target string, rename func(source, target string) error) error {
	err := rename(source, target)

	for attempt := 1; attempt < replaceAttempts && runtime.GOOS == "windows" && errors.Is(err, fs.ErrPermission); attempt++ {
		time.Sleep(replaceDelay)

		err = rename(source, target)
	}

	return err
}

// CheckFilePermissions returns an error if the file's permission bits exceed maxPerm.
// On Windows this check is always skipped (returns nil).
func CheckFilePermissions(path string, maxPerm os.FileMode) error {
	if runtime.GOOS == "windows" {
		return nil
	}

	info, err := os.Stat(path)
	if err != nil {
		return repoerrors.Errorf("stat file: %w", err)
	}

	mode := info.Mode().Perm()
	if mode & ^maxPerm != 0 {
		return repoerrors.Errorf("file %s has permissions %04o, expected at most %04o", path, mode, maxPerm)
	}

	return nil
}
