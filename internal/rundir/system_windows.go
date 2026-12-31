package rundir

import (
	"io/fs"
	"os"
	"path/filepath"
	"syscall"

	"github.com/musher-dev/musher-cli/internal/errors"
)

// openLock opens a file that nobody else can open meanwhile, which is the lock.
func openLock(path string, flags int) (*os.File, error) {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err //nolint:wrapcheck // the caller says what failed
	}

	mode := uint32(syscall.OPEN_EXISTING)

	switch {
	case flags&os.O_EXCL != 0:
		mode = syscall.CREATE_NEW
	case flags&os.O_CREATE != 0:
		mode = syscall.OPEN_ALWAYS
	}

	handle, err := syscall.CreateFile(name, syscall.GENERIC_READ|syscall.GENERIC_WRITE, 0, nil, mode,
		syscall.FILE_ATTRIBUTE_NORMAL|syscall.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, err //nolint:wrapcheck // the caller says what failed
	}

	return os.NewFile(uintptr(handle), path), nil
}

func tryLock(*os.File) bool { return true }

// removeLock closes the file first: Windows removes none that is open.
func removeLock(path string, lock *os.File) {
	_ = lock.Close()    //nolint:errcheck // nothing was written
	_ = os.Remove(path) //nolint:errcheck // a later run removes it
}

// checkPlace refuses a link. Who may write in a folder is not read: the temporary folder
// of Windows is each user's own.
func checkPlace(ours, parent string) error {
	for at, top := filepath.Clean(parent), filepath.Clean(ours); ; at = filepath.Dir(at) {
		info, err := os.Lstat(at)
		if err != nil {
			return errors.Errorf("look at the folder of runs: %w", err)
		}

		if info.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0 || !info.IsDir() {
			return errors.Errorf("%s is a link, or not a folder", at)
		}

		if at == top || at == filepath.Dir(at) {
			return nil
		}
	}
}
