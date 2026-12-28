package update

import (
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

// WriteReceipt lets the running copy keep itself up to date from now on.
func WriteReceipt() error {
	install := CurrentInstallContext()
	if !install.ExecPathKnown {
		return nil
	}

	return saveReceipt(install.ExecPath)
}

// RemoveReceipt keeps the running copy at the version it has.
func RemoveReceipt() error {
	install := CurrentInstallContext()
	if !HasReceipt(install.ExecPath) {
		return nil
	}

	return saveReceipt("")
}

func saveReceipt(execPath string) error {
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

func resolved(path string) string {
	if target, err := filepath.EvalSymlinks(path); err == nil {
		return target
	}

	return filepath.Clean(path)
}
