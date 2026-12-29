package update

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/musher-dev/musher-cli/internal/env"
	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/paths"
	"github.com/musher-dev/musher-cli/internal/safeio"
)

// The install receipt is one line: the path of the copy of musher that Musher's
// own installer put there and that may keep itself up to date. A copy that mise,
// a package manager, an image or a person put somewhere has none, and neither has
// one installed at a version somebody chose. install.sh and install.ps1 write the
// same file.

// HasReceipt reports whether the receipt names the binary at execPath.
func HasReceipt(execPath string) bool {
	if strings.TrimSpace(execPath) == "" {
		return false
	}

	path, err := paths.InstallReceiptFile()
	if err != nil {
		return false
	}

	data, err := safeio.ReadFile(path)
	if err != nil {
		return false
	}

	recorded := strings.TrimSpace(string(data))

	return recorded != "" && resolved(recorded) == resolved(execPath)
}

// WriteReceipt lets the copy at execPath keep itself up to date from now on. The caller names
// the copy, as it was before the update: on Linux a program that was replaced finds only the
// deleted file it was started from.
func WriteReceipt(execPath string) error {
	if HasReceipt(execPath) {
		return nil
	}

	// Under sudo the file would belong to root in the user's own directory. A
	// copy that needs sudo does not update itself anyway.
	if env.Get(env.SudoUser) != "" {
		return nil
	}

	path, err := paths.InstallReceiptFile()
	if err != nil {
		return repoerrors.Errorf("resolve install receipt path: %w", err)
	}

	if err := safeio.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return repoerrors.Errorf("create install receipt directory: %w", err)
	}

	if err := safeio.WriteFileAtomic(path, []byte(execPath+"\n"), 0o600); err != nil {
		return repoerrors.Errorf("write install receipt: %w", err)
	}

	return nil
}

// RemoveReceipt keeps the copy at execPath at the version it has. It leaves nothing of root's
// behind, so sudo may do it too.
func RemoveReceipt(execPath string) error {
	if !HasReceipt(execPath) {
		return nil
	}

	path, err := paths.InstallReceiptFile()
	if err != nil {
		return repoerrors.Errorf("resolve install receipt path: %w", err)
	}

	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return repoerrors.Errorf("remove install receipt: %w", err)
	}

	return nil
}

func resolved(path string) string {
	if target, err := filepath.EvalSymlinks(path); err == nil {
		return target
	}

	return filepath.Clean(path)
}
