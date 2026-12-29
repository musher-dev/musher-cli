// Package rundir gives a run a folder that only this user can read, and removes the
// folders of runs that died.
//
// A run is alive while its process holds a lock beside its folder. The system lets go
// of the lock when the process ends, however it ends, which a process id could not say:
// another process may have it by then.
package rundir

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/safeio"
)

const lockSuffix = ".lock"

// lockName is what this package calls a lock. The folder has the name without the end.
// Nothing else in the parent is touched.
var lockName = regexp.MustCompile(`^run-[0-9a-f]{16}\.lock$`)

// Dir is the folder of one run.
type Dir struct {
	// Path is absolute.
	Path string

	lock *os.File
}

// Open makes the folder of a run in parent, which it makes too. It first removes what
// dead runs left there. root is the folder of ours that parent is in, or parent itself.
//
// It refuses a place where another user could change what is in the folder, or put one
// of their own in its stead.
func Open(root, parent string) (*Dir, error) {
	if err := safeio.MkdirAll(parent, 0o700); err != nil {
		return nil, err //nolint:wrapcheck // it says what failed
	}

	if err := checkPlace(root, parent); err != nil {
		return nil, err
	}

	// What cannot be removed now is in nobody's way.
	removeDead(parent)

	// A second try is for the moment in which another start looked at the new lock before
	// it was held, took it for a dead run's, and removed it.
	const tries = 5

	for range tries {
		if dir, err := create(parent); dir != nil || err != nil {
			return dir, err
		}
	}

	return nil, errors.Errorf("no lock could be held in %s", parent)
}

// create answers nothing when another process took the lock first.
func create(parent string) (*Dir, error) {
	var name [8]byte

	_, _ = rand.Read(name[:]) // it never fails

	path := filepath.Join(parent, "run-"+hex.EncodeToString(name[:]))

	lock, err := openLock(path+lockSuffix, os.O_CREATE|os.O_EXCL)
	if err != nil {
		return nil, errors.Errorf("make the lock of a run: %w", err)
	}

	if !holds(lock, path+lockSuffix) {
		_ = lock.Close() //nolint:errcheck // nothing was written

		return nil, nil //nolint:nilnil // it is tried again
	}

	dir := &Dir{Path: path, lock: lock}

	if err := os.Mkdir(path, 0o700); err != nil {
		dir.Close()

		return nil, errors.Errorf("make the folder of a run: %w", err)
	}

	return dir, nil
}

// holds takes a lock, and makes sure that it is still the file of that name: whoever
// held it before may have removed it.
func holds(lock *os.File, path string) bool {
	if !tryLock(lock) {
		return false
	}

	held, err := lock.Stat()
	if err != nil || !held.Mode().IsRegular() {
		return false
	}

	named, err := os.Lstat(path)

	return err == nil && os.SameFile(held, named)
}

// Write makes a file in the folder, and reads it back: what reads it next must find all
// of it.
func (d *Dir) Write(path, content string, mode os.FileMode) error {
	if filepath.Dir(path) != d.Path {
		return errors.Errorf("%s is not in the folder of the run", path)
	}

	file, err := safeio.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err //nolint:wrapcheck // it says what failed
	}

	_, err = file.WriteString(content)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}

	if err != nil {
		return errors.Errorf("write %s: %w", path, err)
	}

	written, err := safeio.ReadFile(path)
	if err != nil {
		return err //nolint:wrapcheck // it says what failed
	}

	if !bytes.Equal(written, []byte(content)) {
		return errors.Errorf("%s does not hold what was written", path)
	}

	return nil
}

// Close removes the folder and lets go of its lock. What it cannot remove, a later run
// does.
func (d *Dir) Close() {
	remove(d.Path, d.lock)
}

// removeDead removes the folders whose locks nobody holds. A link is never followed:
// where one has the place of a folder, only the link goes.
func removeDead(parent string) {
	entries, err := os.ReadDir(parent)
	if err != nil {
		return
	}

	for _, entry := range entries {
		if !lockName.MatchString(entry.Name()) || !entry.Type().IsRegular() {
			continue
		}

		path := filepath.Join(parent, entry.Name())

		lock, err := openLock(path, 0)
		if err != nil {
			continue
		}

		if holds(lock, path) {
			remove(strings.TrimSuffix(path, lockSuffix), lock)
		} else {
			_ = lock.Close() //nolint:errcheck // nothing was written
		}
	}
}

// remove takes the folder first, so that one is never there without its lock.
func remove(path string, lock *os.File) {
	if err := os.RemoveAll(path); err != nil {
		_ = lock.Close() //nolint:errcheck // nothing was written

		return
	}

	removeLock(path+lockSuffix, lock)
}
