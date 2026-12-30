package update

import (
	"errors"
	"os"
	"os/user"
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
	path, err := paths.InstallReceiptFile()

	return err == nil && names(path, execPath)
}

// names reports whether the receipt in a file names the binary at execPath.
func names(path, execPath string) bool {
	if strings.TrimSpace(execPath) == "" {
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

// RemoveReceipt keeps the copy at execPath at the version it has.
//
// Under sudo the home folder can be root's, and the receipt that of the person who ran sudo.
// So theirs goes too. Removing a file leaves nothing of root's behind, which writing one there
// would.
func RemoveReceipt(execPath string) error {
	path, err := paths.InstallReceiptFile()
	if err != nil {
		return repoerrors.Errorf("resolve install receipt path: %w", err)
	}

	files := []string{path}
	if home := homeBehindSudo(); home != "" {
		files = append(files, paths.InstallReceiptFileOf(home))
	}

	for _, file := range files {
		if !names(file, execPath) {
			continue
		}

		if err := os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
			return repoerrors.Errorf("remove install receipt: %w", err)
		}
	}

	return nil
}

// homeOf finds the home folder of a user of this machine.
var homeOf = func(name string) (string, error) {
	person, err := user.Lookup(name)
	if err != nil {
		return "", repoerrors.Errorf("look up a user: %w", err)
	}

	return person.HomeDir, nil
}

// homeBehindSudo is the home folder of whoever ran sudo, or empty without sudo or when the
// system does not say.
func homeBehindSudo() string {
	name := env.Get(env.SudoUser)
	if name == "" {
		return ""
	}

	home, err := homeOf(name)
	if err != nil {
		return ""
	}

	return home
}

func resolved(path string) string {
	if target, err := filepath.EvalSymlinks(path); err == nil {
		return target
	}

	return filepath.Clean(path)
}
