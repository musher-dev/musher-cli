package project_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/musher-dev/musher-cli/internal/project"
)

func TestWrite(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	read := func(name string) string {
		raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		if err != nil {
			return ""
		}

		return string(raw)
	}
	write := func(options project.WriteOptions, content string) []project.WriteStatus {
		statuses, err := project.Write(root, []project.File{
			{Path: ".musher/components/web.yaml", Content: []byte(content)},
			{Path: ".musher/kept.yaml"},
			{Path: ".musher/config.yaml", Content: []byte(content)},
		}, options)
		if err != nil {
			t.Fatal(err)
		}

		return statuses
	}

	const found, created, replaced = project.StatusFound, project.StatusCreated, project.StatusReplaced

	if got := write(project.WriteOptions{DryRun: true}, "one"); !slices.Equal(got, []project.WriteStatus{created, found, created}) {
		t.Errorf("dry run = %v", got)
	}

	if _, err := os.Stat(filepath.Join(root, ".musher")); err == nil {
		t.Fatal("a dry run made a directory")
	}

	if got := write(project.WriteOptions{}, "one"); !slices.Equal(got, []project.WriteStatus{created, found, created}) {
		t.Errorf("first run = %v", got)
	}

	if got := write(project.WriteOptions{}, "two"); !slices.Equal(got, []project.WriteStatus{found, found, found}) ||
		read(".musher/config.yaml") != "one" {
		t.Errorf("second run = %v, and the file holds %q", got, read(".musher/config.yaml"))
	}

	if got := write(project.WriteOptions{Replace: true}, "three"); !slices.Equal(got, []project.WriteStatus{replaced, found, replaced}) ||
		read(".musher/components/web.yaml") != "three" {
		t.Errorf("replacing = %v, and the file holds %q", got, read(".musher/components/web.yaml"))
	}

	entries, err := os.ReadDir(filepath.Join(root, ".musher"))
	if err != nil || len(entries) != 2 {
		t.Errorf("the directory holds %v (%v), want only what was asked for", entries, err)
	}
}

// TestWriteChecksEverythingFirst keeps a refusal from leaving half a project.
func TestWriteChecksEverythingFirst(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".musher", "config.yaml"), 0o755); err != nil {
		t.Fatal(err)
	}

	_, err := project.Write(root, []project.File{
		{Path: ".musher/blueprint.yaml", Content: []byte("a")},
		{Path: ".musher/config.yaml", Content: []byte("b")},
	}, project.WriteOptions{Replace: true})

	var refused *project.PathError
	if !errors.As(err, &refused) || refused.Reason != "is not a file" {
		t.Errorf("error = %v", err)
	}

	if _, err := os.Stat(filepath.Join(root, ".musher", "blueprint.yaml")); err == nil {
		t.Error("the first file was written before the second was looked at")
	}
}
