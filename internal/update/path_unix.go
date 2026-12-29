//go:build !windows

package update

import (
	"path/filepath"

	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
)

func finalPath(name string) (string, error) {
	final, err := filepath.EvalSymlinks(name)
	if err != nil {
		return "", repoerrors.Errorf("resolve the links to the running program: %w", err)
	}

	return final, nil
}
