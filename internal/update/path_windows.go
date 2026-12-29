package update

import (
	"os"
	"strings"

	"golang.org/x/sys/windows"

	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
)

// finalPath asks Windows itself, because filepath.EvalSymlinks fails on some of the
// junctions and mounted folders that programs are installed in.
func finalPath(name string) (string, error) {
	file, err := os.Open(name)
	if err != nil {
		return "", repoerrors.Errorf("open the running program: %w", err)
	}
	defer file.Close()

	handle := windows.Handle(file.Fd())

	size, err := windows.GetFinalPathNameByHandle(handle, nil, 0, 0)
	if err != nil {
		return "", repoerrors.Errorf("measure the running program's path: %w", err)
	}

	buffer := make([]uint16, size)

	length, err := windows.GetFinalPathNameByHandle(handle, &buffer[0], size, 0)
	if err != nil {
		return "", repoerrors.Errorf("read the running program's path: %w", err)
	}

	return strings.TrimPrefix(windows.UTF16ToString(buffer[:length]), `\\?\`), nil
}
