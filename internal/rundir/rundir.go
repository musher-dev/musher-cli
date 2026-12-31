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
	"slices"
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
	// occupied is the file that Occupy made, and held the lock beside it.
	occupied string
	held     *os.File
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

	return write(path, content, mode)
}

func write(path, content string, mode os.FileMode) error {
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

// elsewhere is the file in the folder that names what Lend made outside of it.
const elsewhere = "elsewhere"

// Lend makes a file in another folder, for a harness that reads its text only there. It is
// removed with the run, or by a later one when this one dies. Its name has the name of the
// run's folder in it, so that nothing of anybody else's is ever taken for one. Nobody else
// may be able to change the folder that path is in.
//
// A run lends one file at most.
func (d *Dir) Lend(path, content string, mode os.FileMode) error {
	if !d.lent(path) {
		return errors.Errorf("%s does not have the name of the run", path)
	}

	folder := filepath.Dir(path)
	if err := checkPlace(folder, folder); err != nil {
		return err
	}

	// It is noted first, so that a run that dies in between leaves nothing unknown.
	if err := d.Write(filepath.Join(d.Path, elsewhere), path, ownerOnly); err != nil {
		return err
	}

	return write(path, content, mode)
}

const ownerOnly os.FileMode = 0o600

// occupiedLock is the lock in a folder that a run occupies.
const occupiedLock = ".lock"

// Occupy makes a file in a folder of its own, inside a folder of somebody else's, for a
// harness that has to find it under the same name in every run. One run at a time can have
// it. The folder is removed with the run. Where this one dies, the next run that occupies
// it takes it over, also on a machine that has lost all else of this one.
//
// A run occupies one folder at most.
func (d *Dir) Occupy(path, content string, mode os.FileMode) error {
	folder := filepath.Dir(path)
	within := filepath.Dir(folder)

	if err := safeio.MkdirAll(within, 0o700); err != nil {
		return err //nolint:wrapcheck // it says what failed
	}

	if err := checkPlace(within, within); err != nil {
		return err
	}

	if err := os.Mkdir(folder, 0o700); err != nil && !os.IsExist(err) {
		return errors.Errorf("make the folder of the briefing: %w", err)
	}

	if err := checkPlace(folder, folder); err != nil {
		return err
	}

	lock, err := takeOver(path)
	if err != nil {
		return err
	}

	d.occupied, d.held = path, lock

	return write(path, content, mode)
}

// takeOver answers the lock of a folder that a run occupies, once this process holds it and
// the file of a dead run is gone.
func takeOver(path string) (*os.File, error) {
	folder := filepath.Dir(path)

	if err := holdsNothingElse(folder, filepath.Base(path)); err != nil {
		return nil, err
	}

	lock, err := openLock(filepath.Join(folder, occupiedLock), os.O_CREATE)
	if err != nil {
		return nil, errors.Errorf("make the lock of the briefing: %w", err)
	}

	if !holds(lock, lock.Name()) {
		_ = lock.Close() //nolint:errcheck // nothing was written

		return nil, errors.Errorf("another agent that musher started has %s", folder)
	}

	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		// The lock stays, as the sign that the file is a run's.
		_ = lock.Close() //nolint:errcheck // nothing was written

		return nil, errors.Errorf("remove the briefing of an earlier run: %w", err)
	}

	return lock, nil
}

// Vacate removes the file that a dead run occupied, under the rules of Occupy, and reports
// whether there was one. A file that a living run has, or that no run made, is an error.
func Vacate(path string) (bool, error) {
	if _, err := os.Lstat(path); err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}

		return false, errors.Errorf("look for the briefing of an earlier run: %w", err)
	}

	folder := filepath.Dir(path)

	for _, place := range []string{filepath.Dir(folder), folder} {
		if err := checkPlace(place, place); err != nil {
			return false, err
		}
	}

	lock, err := takeOver(path)
	if err != nil {
		return false, err
	}

	removeLock(lock.Name(), lock)

	_ = os.Remove(folder) //nolint:errcheck // it stays when somebody put a file in it

	return true, nil
}

// holdsNothingElse refuses a folder that has something in it that no run put there.
func holdsNothingElse(folder, name string) error {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return errors.Errorf("look into the folder of the briefing: %w", err)
	}

	// A run makes its lock first and removes it last, so a file without one is no run's.
	ours := slices.ContainsFunc(entries, func(entry os.DirEntry) bool { return entry.Name() == occupiedLock })

	for _, entry := range entries {
		if entry.Name() != occupiedLock && (entry.Name() != name || !ours) {
			return errors.Errorf("%s holds files that are not musher's", folder)
		}
	}

	return nil
}

// leave removes what the run occupies. What it cannot remove, a later run does. The lock is
// then the sign that it is a run's.
func (d *Dir) leave() {
	if d.held == nil {
		return
	}

	held := d.held
	d.held = nil

	if err := os.Remove(d.occupied); err != nil && !os.IsNotExist(err) {
		_ = held.Close() //nolint:errcheck // nothing was written

		return
	}

	removeLock(held.Name(), held)

	_ = os.Remove(filepath.Dir(d.occupied)) //nolint:errcheck // it stays when somebody put a file in it
}

// lent reports whether a path can be one that this run lent.
func (d *Dir) lent(path string) bool {
	return filepath.IsAbs(path) && strings.Contains(filepath.Base(path), filepath.Base(d.Path))
}

// Close removes the folder and lets go of its lock. What it cannot remove, a later run
// does.
func (d *Dir) Close() {
	d.leave()
	remove(d)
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
			remove(&Dir{Path: strings.TrimSuffix(path, lockSuffix), lock: lock})
		} else {
			_ = lock.Close() //nolint:errcheck // nothing was written
		}
	}
}

// remove takes what was lent first and the lock last, so that whatever is left is found
// again.
func remove(dir *Dir) {
	if removeLent(dir) != nil || os.RemoveAll(dir.Path) != nil {
		_ = dir.lock.Close() //nolint:errcheck // nothing was written

		return
	}

	removeLock(dir.Path+lockSuffix, dir.lock)
}

// removeLent removes the file that a run lent, or a link in its place. The harness may have
// replaced it by one of its own.
func removeLent(dir *Dir) error {
	path, err := safeio.ReadFile(filepath.Join(dir.Path, elsewhere))
	if err != nil || !dir.lent(string(path)) {
		return nil //nolint:nilerr // nothing was lent
	}

	if err := os.Remove(string(path)); err != nil && !os.IsNotExist(err) {
		return err //nolint:wrapcheck // a later run tries again
	}

	return nil
}
