package project_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/musher-dev/musher-cli/internal/project"
)

func TestFind(t *testing.T) {
	t.Parallel()

	const config = ".musher/config.yaml"

	tests := []struct {
		name  string
		files []string
		// start and home are directories under the test's root.
		start, home string
		want        string
		incomplete  bool
	}{
		{name: "here", files: []string{config}, want: ".musher"},
		{name: "above", files: []string{config, "a/b/x"}, start: "a/b", want: ".musher"},
		{name: "nearest wins", files: []string{config, "a/" + config, "a/b/x"}, start: "a/b", want: "a/.musher"},
		{name: "from inside the directory", files: []string{config, ".musher/components/web.yaml"}, start: ".musher/components", want: ".musher"},
		{name: "at the git root", files: []string{config, ".git/HEAD", "a/x"}, start: "a", want: ".musher"},
		{name: "not above the git root", files: []string{config, "repo/.git/HEAD", "repo/a/x"}, start: "repo/a"},
		{name: "not above a worktree's root", files: []string{config, "repo/.git", "repo/a/x"}, start: "repo/a"},
		{name: "not in the home directory", files: []string{"home/" + config, "home/a/x"}, start: "home/a", home: "home"},
		{name: "not above the home directory", files: []string{config, "home/a/x"}, start: "home/a", home: "home"},
		{name: "under the home directory", files: []string{"home/app/" + config}, start: "home/app", home: "home", want: "home/app/.musher"},
		{name: "a file named .musher", files: []string{config, "a/.musher"}, start: "a", want: ".musher"},
		{name: "no config", files: []string{".musher/blueprint.yaml"}, want: ".musher", incomplete: true},
		{name: "no config hides none above", files: []string{config, "a/.musher/x"}, start: "a", want: "a/.musher", incomplete: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			root := t.TempDir()
			// A repository around the test's directory must not be searched.
			write(t, filepath.Join(root, "test", "keep"), "")

			root = filepath.Join(root, "test")
			for _, file := range tt.files {
				write(t, filepath.Join(root, file), "")
			}

			home := filepath.Join(root, "nobody")
			if tt.home != "" {
				home = filepath.Join(root, tt.home)
			}

			got, err := project.FindFrom(filepath.Join(root, tt.start), home)

			var incomplete *project.IncompleteError
			if errors.As(err, &incomplete) != tt.incomplete || (err != nil && !tt.incomplete) {
				t.Fatalf("the error is %v", err)
			}

			want := ""
			if tt.want != "" {
				want = filepath.Join(root, tt.want)
			}

			if got != want {
				t.Errorf("found %q, want %q", got, want)
			}
		})
	}
}

func TestFindLeavesOutTheHomeDirectoryOfTheUser(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	write(t, filepath.Join(home, ".musher", "config.yaml"), "")

	start := filepath.Join(home, "app")
	if err := os.Mkdir(start, 0o755); err != nil {
		t.Fatal(err)
	}

	if got, err := project.Find(start); got != "" || err != nil {
		t.Errorf("found %q, %v", got, err)
	}
}
