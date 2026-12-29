//go:build !windows

package rundir_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/rundir"
)

// chmod sets a mode as it is, which the umask would change if a folder were made with
// it, and takes it back when the test ends.
func chmod(t *testing.T, path string, mode os.FileMode) {
	t.Helper()

	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = os.Chmod(path, 0o700) })
}

// TestOthersCannotGetAtARun: whoever can write in a folder above the files can put their
// own in the place of them.
func TestOthersCannotGetAtARun(t *testing.T) {
	t.Parallel()

	if os.Geteuid() == 0 {
		t.Skip("permissions refuse nothing to root")
	}

	for name, given := range map[string]struct {
		folder string
		mode   os.FileMode
		// says is empty where the run is opened.
		says string
	}{
		"a group writes in the folder of runs":   {"root/agent/runs", 0o770, "other users can write in"},
		"everybody writes in it":                 {"root/agent/runs", 0o777, "other users can write in"},
		"everybody writes in it, sticky":         {"root/agent/runs", 0o777 | os.ModeSticky, "other users can write in"},
		"a group writes in ours":                 {"root", 0o770, "other users can write in"},
		"everybody writes above ours":            {".", 0o777, "other users can write in"},
		"everybody writes above, sticky as /tmp": {".", 0o777 | os.ModeSticky, ""},
		"others read":                            {"root", 0o755, ""},
		"this user cannot write":                 {"root/agent/runs", 0o500, "permission denied"},
		"this user cannot make it":               {"root/agent", 0o500, "permission denied"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			base := newRoot(t)
			root := filepath.Join(base, "root")
			folder := filepath.Join(base, filepath.FromSlash(given.folder))

			if err := os.MkdirAll(folder, 0o700); err != nil {
				t.Fatal(err)
			}

			chmod(t, folder, given.mode)

			dir, err := rundir.Open(root, filepath.Join(root, "agent", "runs"))
			if err == nil {
				dir.Close()
			}

			switch {
			case given.says == "" && err != nil:
				t.Errorf("refused: %v", err)
			case given.says != "" && (err == nil || !strings.Contains(err.Error(), given.says)):
				t.Errorf("the error is %v, want %q", err, given.says)
			}
		})
	}
}

// TestAFolderOfAnotherUserIsRefused uses one of root's, as this user can give none away.
func TestAFolderOfAnotherUserIsRefused(t *testing.T) {
	t.Parallel()

	if os.Geteuid() == 0 {
		t.Skip("this folder is root's own")
	}

	if _, err := rundir.Open("/usr", "/usr"); err == nil || !strings.Contains(err.Error(), "belongs to another user") {
		t.Errorf("the error is %v", err)
	}
}
