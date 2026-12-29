//go:build !windows

package rundir

import (
	"io/fs"
	"os"
	"path/filepath"
	"syscall"

	"github.com/musher-dev/musher-cli/internal/errors"
)

func openLock(path string, flags int) (*os.File, error) {
	return os.OpenFile(path, os.O_RDWR|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|flags, 0o600) //nolint:gosec,wrapcheck // a name of ours in a checked folder; the caller says what failed
}

func tryLock(lock *os.File) bool {
	return syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) == nil
}

func removeLock(path string, lock *os.File) {
	_ = os.Remove(path) //nolint:errcheck // a later run removes it
	_ = lock.Close()    //nolint:errcheck // nothing was written
}

const (
	writableByOthers = 0o022
	superuser        = 0
)

// checkPlace refuses a place that another user could change. From ours down to parent
// each folder is this user's, no link, and writable by nobody else. Above that a link is
// followed first, as /tmp is one on a Mac. Then each folder is this user's or root's, and
// whoever else can write there can only change what is their own.
func checkPlace(ours, parent string) error {
	place := filepath.Clean(parent)

	for top := filepath.Clean(ours); ; place = filepath.Dir(place) {
		info, err := os.Lstat(place)

		switch {
		case err != nil:
			return errors.Errorf("look at the folder of runs: %w", err)
		case info.Mode()&fs.ModeSymlink != 0:
			return errors.Errorf("%s is a link", place)
		case !info.IsDir():
			return errors.Errorf("%s is not a folder", place)
		case ownerOf(info) != os.Geteuid():
			return errors.Errorf("%s belongs to another user", place)
		case info.Mode().Perm()&writableByOthers != 0:
			return errors.Errorf("other users can write in %s", place)
		}

		if place == top || place == filepath.Dir(place) {
			break
		}
	}

	above, err := filepath.EvalSymlinks(filepath.Dir(place))
	if err != nil {
		return errors.Errorf("look at the folder of runs: %w", err)
	}

	for ; ; above = filepath.Dir(above) {
		info, err := os.Lstat(above)
		if err != nil {
			return errors.Errorf("look at the folder of runs: %w", err)
		}

		if owner := ownerOf(info); owner != superuser && owner != os.Geteuid() {
			return errors.Errorf("%s belongs to another user", above)
		}

		if info.Mode().Perm()&writableByOthers != 0 && info.Mode()&fs.ModeSticky == 0 {
			return errors.Errorf("other users can write in %s", above)
		}

		if above == filepath.Dir(above) {
			return nil
		}
	}
}

func ownerOf(info fs.FileInfo) int {
	if stat, ok := info.Sys().(*syscall.Stat_t); ok {
		return int(stat.Uid)
	}

	return -1
}
