package project_test

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/project"
)

const (
	configYAML = `specVersion: v2
kind: PROJECT
metadata: {slug: shop}
spec: {}
`
	componentYAML = `specVersion: v2
kind: COMPONENT
metadata: {revision: 1, description: Serves the shop.}
spec:
  type: SERVICE
  workload:
    source: {image: ghcr.io/acme/shop:1.0.0}
    endpoints: {http: {protocol: HTTP, targetPort: 8080}}
`
	blueprintYAML = `specVersion: v2
kind: BLUEPRINT
metadata: {slug: shop, revision: 1, description: A shop.}
spec:
  nodes:
    web: {componentRef: ./components/web.yaml, compute: {profile: general.standard.small}}
`
)

func shop(t *testing.T, changes map[string]string) string {
	t.Helper()

	root := t.TempDir()
	files := map[string]string{
		"config.yaml":         configYAML,
		"blueprint.yaml":      blueprintYAML,
		"components/web.yaml": componentYAML,
	}

	maps.Copy(files, changes)

	for name, content := range files {
		if content != "" {
			write(t, filepath.Join(root, ".musher", name), content)
		}
	}

	return root
}

// summary is one line for each condition: file, code, pointer.
func summary(t *testing.T, root string, report *project.Report) []string {
	t.Helper()

	lines := []string{}

	for i := range report.Documents {
		result := &report.Documents[i]

		name, err := filepath.Rel(root, result.File)
		if err != nil {
			t.Fatal(err)
		}

		name = strings.TrimPrefix(filepath.ToSlash(name), ".musher/")

		for j := range result.Diagnostics {
			lines = append(lines, strings.TrimSpace(name+" "+string(result.Diagnostics[j].Code)+" "+result.Diagnostics[j].Pointer))
		}

		for _, deferred := range result.Deferred {
			lines = append(lines, name+" "+string(deferred.Rule)+" needs "+deferred.Missing)
		}
	}

	return lines
}

func TestValidateProject(t *testing.T) {
	t.Parallel()

	replace := func(source, old, with string) string {
		if !strings.Contains(source, old) {
			t.Fatalf("no %q to replace", old)
		}

		return strings.ReplaceAll(source, old, with)
	}

	tests := []struct {
		name    string
		changes map[string]string
		status  project.Status
		want    []string
	}{
		{name: "valid", status: project.StatusValid},
		{
			name:    "a component that waits for its build",
			changes: map[string]string{"components/web.yaml": replace(componentYAML, "source: {image: ghcr.io/acme/shop:1.0.0}", "build: {dockerfile: Dockerfile}")},
			status:  project.StatusIncomplete,
			want:    []string{"blueprint.yaml BP-REF-003 needs source:./components/web.yaml"},
		},
		{
			name:    "a component from a catalog",
			changes: map[string]string{"blueprint.yaml": blueprintYAML + "    db: {componentRef: 018f6b3a-4c21-7b8e-9d5f-2a1c6e0b4d73, revision: 3, compute: {profile: general.standard.small}}\n"},
			status:  project.StatusIncomplete,
			want:    []string{"blueprint.yaml BP-REF-002 needs contract:018f6b3a-4c21-7b8e-9d5f-2a1c6e0b4d73@3"},
		},
		{
			name:    "a file that is not a musher document",
			changes: map[string]string{"compose.yml": "services: {}\n"},
			status:  project.StatusValid,
		},
		{
			name:    "a structural error stops the rules after it",
			changes: map[string]string{"blueprint.yaml": replace(blueprintYAML, "slug: shop", "slug: other, extra: 1")},
			status:  project.StatusInvalid,
			want:    []string{"blueprint.yaml ERR_UNKNOWN_FIELD /metadata"},
		},
		{
			name:    "an item document that misspells its kind",
			changes: map[string]string{"blueprint.yaml": replace(blueprintYAML, "BLUEPRINT", "BLUPRINT")},
			status:  project.StatusInvalid,
			want:    []string{"blueprint.yaml ERR_WRONG_KIND /kind"},
		},
		{
			name:    "another document that misspells its kind",
			changes: map[string]string{"components/db.yaml": replace(componentYAML, "COMPONENT", "COMPONENTS")},
			status:  project.StatusInvalid,
			want:    []string{"components/db.yaml ERR_WRONG_KIND /kind"},
		},
		{
			name:    "a document with no kind",
			changes: map[string]string{"components/db.yaml": "specVersion: v2\n"},
			status:  project.StatusInvalid,
			want:    []string{"components/db.yaml ERR_MISSING_FIELD"},
		},
		{
			name:    "a file that does not parse is reported where it is and by each item document",
			changes: map[string]string{"components/db.yaml": "a: [\n"},
			status:  project.StatusInvalid,
			want:    []string{"blueprint.yaml ERR_INVALID_YAML", "components/db.yaml ERR_INVALID_YAML", "config.yaml ERR_INVALID_YAML"},
		},
		{
			name:    "a nested item document answers to its own directory",
			changes: map[string]string{"extra/config.yaml": configYAML},
			status:  project.StatusInvalid,
			want:    []string{"extra/config.yaml ERR_SLUG_MISMATCH /metadata/slug", "extra/config.yaml ERR_PROJECT_LOCATION"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			root := shop(t, tt.changes)

			report, err := project.Validate(root)
			if err != nil {
				t.Fatal(err)
			}

			if got := summary(t, root, report); !slices.Equal(got, tt.want) {
				t.Errorf("got %q, want %q\n%s", got, tt.want, render(t, report))
			}

			if report.Status != tt.status {
				t.Errorf("the status is %s, want %s", report.Status, tt.status)
			}
		})
	}
}

// TestLinksOutOfTheItemAreNotFollowed plants a secret outside the item and
// links to it in every way an item can: nothing may read it.
func TestLinksOutOfTheItemAreNotFollowed(t *testing.T) {
	t.Parallel()

	root := shop(t, map[string]string{"components/web.yaml": ""})
	outside := filepath.Join(root, "outside.yaml")
	write(t, outside, componentYAML)

	if err := os.MkdirAll(filepath.Join(root, ".musher", "components"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Through a second link, so that one step alone stays inside.
	for link, target := range map[string]string{"components/web.yaml": "../step.yaml", "step.yaml": outside} {
		if err := os.Symlink(target, filepath.Join(root, ".musher", link)); err != nil {
			t.Fatal(err)
		}
	}

	report, err := project.Validate(root)
	if err != nil {
		t.Fatal(err)
	}

	got := summary(t, root, report)
	for _, want := range []string{
		"blueprint.yaml ERR_REFERENCE_ESCAPE /spec/nodes/web/componentRef",
		"blueprint.yaml ERR_INVALID_YAML",
		"components/web.yaml ERR_INVALID_YAML",
		"step.yaml ERR_INVALID_YAML",
	} {
		if !slices.Contains(got, want) {
			t.Errorf("no %q in %q", want, got)
		}
	}

	if slices.ContainsFunc(got, func(line string) bool { return strings.Contains(line, "UNREFERENCED") }) {
		t.Errorf("the file outside was read: %q", got)
	}
}

func TestLinkLoopEnds(t *testing.T) {
	t.Parallel()

	root := shop(t, nil)
	if err := os.Symlink("loop.yaml", filepath.Join(root, ".musher", "loop.yaml")); err != nil {
		t.Fatal(err)
	}

	report, err := project.Validate(root)
	if err != nil {
		t.Fatal(err)
	}

	if report.Status != project.StatusInvalid {
		t.Errorf("the status is %s", report.Status)
	}
}

func TestValidatePaths(t *testing.T) {
	t.Parallel()

	root := shop(t, map[string]string{"notes.yaml": "a: 1\n", "desk.yaml": "specVersion: v2\nkind: DESK\n"})
	write(t, filepath.Join(root, "empty", "config.yaml"), "a: 1\n")
	write(t, filepath.Join(root, "bare", ".musher", "blueprint.yaml"), blueprintYAML)
	write(t, filepath.Join(root, "shop", "blueprint.yaml"), strings.Replace(blueprintYAML, "./components/", "./", 1))
	write(t, filepath.Join(root, "shop", "web.yaml"), componentYAML)
	write(t, filepath.Join(root, "shop", "copy.yml"), blueprintYAML)

	tests := []struct {
		path      string
		documents int
		status    project.Status
		unusable  bool
		bare      bool
	}{
		{path: ".", documents: 3, status: project.StatusValid},
		{path: ".musher", documents: 3, status: project.StatusValid},
		{path: ".musher/blueprint.yaml", documents: 1, status: project.StatusValid},
		{path: ".musher/components/web.yaml", documents: 1, status: project.StatusValid},
		// An item outside a project. Its copy.yml is no item document.
		{path: "shop", documents: 3, status: project.StatusIncomplete},
		{path: "shop/copy.yml", documents: 1, status: project.StatusIncomplete},
		{path: ".musher/notes.yaml", unusable: true},
		{path: ".musher/desk.yaml", unusable: true},
		{path: "empty", unusable: true},
		{path: "empty/config.yaml", unusable: true},
		{path: "missing", unusable: true},
		{path: "bare", bare: true},
		{path: "bare/.musher", bare: true},
	}

	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			t.Parallel()

			report, err := project.Validate(filepath.Join(root, tt.path))

			var (
				unusable   *project.PathError
				incomplete *project.IncompleteError
			)

			if errors.As(err, &unusable) != tt.unusable || errors.As(err, &incomplete) != tt.bare {
				t.Fatalf("the error is %v", err)
			}

			if err != nil {
				return
			}

			if len(report.Documents) != tt.documents || report.Status != tt.status {
				t.Errorf("%d documents, %s; want %d, %s\n%s",
					len(report.Documents), report.Status, tt.documents, tt.status, render(t, report))
			}
		})
	}
}

// TestAFolderWithADeskSaysWhatTheFileDoes, for a folder that holds nothing else to check.
func TestAFolderWithADeskSaysWhatTheFileDoes(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	write(t, filepath.Join(root, "desk.yaml"), "specVersion: v2\nkind: DESK\n")

	_, ofFile := project.Validate(filepath.Join(root, "desk.yaml"))
	_, ofFolder := project.Validate(root)

	if ofFile == nil || ofFolder == nil || ofFolder.Error() != ofFile.Error() || !strings.Contains(ofFile.Error(), "a desk is not supported yet") {
		t.Errorf("the folder: %v, the file: %v", ofFolder, ofFile)
	}
}

// TestMessagesHoldNoValues puts a marker in values of a document that rules
// refuse, and looks for it in what is reported.
func TestMessagesHoldNoValues(t *testing.T) {
	t.Parallel()

	const marker = "marker-value"

	root := shop(t, map[string]string{
		"config.yaml": strings.Replace(configYAML, "shop", marker, 1),
		"blueprint.yaml": strings.NewReplacer("./components/web.yaml", "../"+marker+".yaml").Replace(blueprintYAML) +
			"    db: {componentRef: ./" + marker + ".yaml, compute: {profile: general.standard.small}}\n",
	})

	report, err := project.Validate(root)
	if err != nil {
		t.Fatal(err)
	}

	count := 0

	for i := range report.Documents {
		for _, diagnostic := range report.Documents[i].Diagnostics {
			count++

			if strings.Contains(diagnostic.Message, marker) {
				t.Errorf("a message holds a value: %s", diagnostic.Message)
			}
		}
	}

	if count == 0 {
		t.Error("nothing was refused")
	}
}

// TestImagesInMarkdown covers what the corpora do not: how CommonMark spells an
// image, and what only looks like one.
func TestImagesInMarkdown(t *testing.T) {
	t.Parallel()

	for source, want := range map[string][]string{
		"![a](media/a.png)":                        {"media/a.png"},
		"![a][b]\n\n[b]: media/a.png":              {"media/a.png"},
		"[![a](media/a.png)](https://example.com)": {"media/a.png"},
		"![a](media/a&#46;png)":                    {"media/a.png"},
		"![a](<media/a.PNG> \"title\")":            {"media/a.PNG"},
		"![a](media/a.png) ![b](media/a.png)":      {"media/a.png"},
		"`![a](media/a.png)`":                      nil,
		"    ![a](media/a.png)":                    nil,
		"[a](media/a.png)":                         nil,
		"![a](https://example.com/a.png)":          nil,
		"![a](media/../a.png)":                     nil,
	} {
		if got := project.ImagesIn(source); !slices.Equal(got, want) {
			t.Errorf("%q holds %q, want %q", source, got, want)
		}
	}
}
