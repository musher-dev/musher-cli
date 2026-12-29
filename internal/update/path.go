package update

import (
	"os"

	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
)

// executablePath is the running program's file, with every link resolved, so that an update
// replaces the program and not a link to it.
var executablePath = func() (string, error) {
	started, err := os.Executable()
	if err != nil {
		return "", repoerrors.Errorf("find the running program: %w", err)
	}

	return finalPath(started)
}
