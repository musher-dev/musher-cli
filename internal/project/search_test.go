package project_test

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/project"
)

func TestValidateTree(t *testing.T) {
	t.Parallel()

	item := func(root string) map[string]string {
		return map[string]string{
			root + "/blueprint.yaml":      blueprintYAML,
			root + "/components/web.yaml": componentYAML,
		}
	}

	tests := []struct {
		name   string
		trees  []map[string]string
		files  map[string]string
		status project.Status
		// want lists the documents, incomplete projects and problems, in order.
		want     []string
		unusable bool
	}{
		{
			name:   "projects and items at any depth, in the order of their paths",
			trees:  []map[string]string{item("z/shop"), item("a/deep/er/one/.musher"), item("a/deep/er/one/more/shop")},
			files:  map[string]string{"a/deep/er/one/.musher/config.yaml": configYAML, "README.md": "", "a/notes.yaml": "a: [\n"},
			status: project.StatusValid,
			want: []string{
				"a/deep/er/one/.musher/blueprint.yaml", "a/deep/er/one/.musher/components/web.yaml", "a/deep/er/one/.musher/config.yaml",
				"a/deep/er/one/more/shop/blueprint.yaml", "a/deep/er/one/more/shop/components/web.yaml",
				"z/shop/blueprint.yaml", "z/shop/components/web.yaml",
			},
		},
		{
			name:   "a project with no config does not hide the others",
			trees:  []map[string]string{item("a/.musher"), item("b/shop")},
			status: project.StatusInvalid,
			want:   []string{"incomplete a/.musher", "b/shop/blueprint.yaml", "b/shop/components/web.yaml"},
		},
		{
			name:   "an empty .musher is incomplete, and what is below its project is found",
			files:  map[string]string{"a/.musher/README.md": "", "a/b/.musher/config.yaml": configYAML},
			status: project.StatusInvalid,
			want:   []string{"incomplete a/.musher", "a/b/.musher/config.yaml"},
		},
		{
			name:   "an invalid item",
			files:  map[string]string{"other/blueprint.yaml": blueprintYAML},
			status: project.StatusInvalid,
			want:   []string{"other/blueprint.yaml", "ERR_SLUG_MISMATCH", "ERR_COMPONENT_NOT_FOUND"},
		},
		{
			name: "directories that are not looked in",
			trees: []map[string]string{
				item(".git/shop"), item("node_modules/shop"), item("a/node_modules/b/.musher"), item(".venv/shop"),
			},
			unusable: true,
		},
		{name: "nothing to check", files: map[string]string{"a/b/notes.yaml": "a: 1\n", "a/.musher": ""}, unusable: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			root := t.TempDir()

			for _, files := range append(tt.trees, tt.files) {
				for name, content := range files {
					write(t, filepath.Join(root, filepath.FromSlash(name)), content)
				}
			}

			report, err := project.Validate(root)

			var unusable *project.PathError
			if errors.As(err, &unusable) != tt.unusable || (err != nil && !tt.unusable) {
				t.Fatalf("the error is %v", err)
			}

			if err != nil {
				return
			}

			if got := outline(t, root, report); !slices.Equal(got, tt.want) || report.Status != tt.status {
				t.Errorf("got %q, %s\nwant %q, %s", got, report.Status, tt.want, tt.status)
			}
		})
	}
}

// outline lists what a report found, relative to a directory.
func outline(t *testing.T, root string, report *project.Report) []string {
	t.Helper()

	prefix := filepath.ToSlash(root) + "/"

	var lines []string
	for _, directory := range report.Incomplete {
		lines = append(lines, "incomplete "+strings.TrimPrefix(directory, prefix))
	}

	for i := range report.Documents {
		lines = append(lines, strings.TrimPrefix(report.Documents[i].File, prefix))
		for j := range report.Documents[i].Diagnostics {
			lines = append(lines, string(report.Documents[i].Diagnostics[j].Code))
		}
	}

	return lines
}

// TestValidateTreeFollowsNoLink gives a search links to a project outside the
// directory, and one that leads back to the directory itself.
func TestValidateTreeFollowsNoLink(t *testing.T) {
	t.Parallel()

	outside := shop(t, nil)
	root := t.TempDir()
	write(t, filepath.Join(root, "one", "agent.yaml"), "a: 1\n")
	write(t, filepath.Join(root, "two", "README.md"), "")

	for link, target := range map[string]string{
		"linked": outside, "loop": root, "two/.musher": filepath.Join(outside, ".musher"),
	} {
		if err := os.Symlink(target, filepath.Join(root, filepath.FromSlash(link))); err != nil {
			t.Fatal(err)
		}
	}

	report, err := project.Validate(root)
	if err != nil {
		t.Fatal(err)
	}

	if len(report.Documents) != 1 {
		t.Errorf("%d documents were checked:\n%s", len(report.Documents), render(t, report))
	}

	// The project somebody will look for is not passed over in silence.
	if len(report.Skipped) != 1 || !strings.HasSuffix(report.Skipped[0].File, "two/.musher") {
		t.Errorf("skipped %+v", report.Skipped)
	}
}

func TestValidateTreeSaysWhatItCannotRead(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("no permission is refused here")
	}

	root := t.TempDir()
	write(t, filepath.Join(root, "one", ".musher", "config.yaml"), configYAML)

	locked := filepath.Join(root, "locked")
	if err := os.Mkdir(locked, 0o000); err != nil {
		t.Fatal(err)
	}

	report, err := project.Validate(root)
	if err != nil {
		t.Fatal(err)
	}

	if len(report.Documents) != 1 || len(report.Skipped) != 1 || !strings.HasSuffix(report.Skipped[0].File, "/locked") {
		t.Errorf("got %s", render(t, report))
	}
}
