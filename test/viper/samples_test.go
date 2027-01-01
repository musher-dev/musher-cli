// Package viper compares how the CLI reads its settings with viper, which it used before.
package viper

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// lastWithViper is the last commit on main whose internal/config used viper (#338).
const lastWithViper = "83c9e4e3e531de799dddbf8d0b9de1b00dda2fdb"

// TestViperGaveTheSamples runs today's samples with the code that used viper.
func TestViperGaveTheSamples(t *testing.T) {
	old := filepath.Join(t.TempDir(), "old")

	run(t, "../..", "git", "worktree", "add", "--quiet", "--detach", old, lastWithViper)
	t.Cleanup(func() { run(t, "../..", "git", "worktree", "remove", "--force", old) })

	for _, name := range []string{"samples_test.go", "testdata/samples.json"} {
		content, err := os.ReadFile(filepath.Join("..", "..", "internal", "config", name))
		if err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(filepath.Join(old, "internal", "config", name), content, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	run(t, old, "grep", "-q", "spf13/viper", "internal/config/config.go")
	run(t, old, "go", "test", "-count=1", "-run", "^TestSamplesAreReadAsBefore$", "./internal/config")
}

func run(t *testing.T, dir string, command ...string) {
	t.Helper()

	cmd := exec.CommandContext(context.Background(), command[0], command[1:]...)
	cmd.Dir = dir

	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("%v: %v\n%s", command, err, out)
	}
}
