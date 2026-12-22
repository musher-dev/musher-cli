package workflow

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/deployspec"
	"github.com/musher-dev/musher-cli/internal/project"
)

const convertedImage = "ghcr.io/acme/built:v1@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func writeProject(t *testing.T, converted *ConvertedProject) *project.Project {
	t.Helper()

	root := t.TempDir()

	for _, file := range converted.Files {
		path := filepath.Join(root, filepath.FromSlash(file.Path))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, file.Content, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	loaded, report, err := project.Load(filepath.Join(root, project.Directory))
	if err != nil {
		t.Fatal(err)
	}

	if loaded == nil {
		t.Fatalf("the converted project is INVALID: %+v", report.Documents)
	}

	return loaded
}

func asJSON(t *testing.T, value any) map[string]any {
	t.Helper()

	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}

	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}

	return decoded
}

// TestConvertedAppPublishesTheSameDocuments is the check that moving from
// musher.yaml to a project changes nothing on the platform: for every fixture,
// both publish the same component and blueprint under the same slugs.
func TestConvertedAppPublishesTheSameDocuments(t *testing.T) {
	t.Parallel()

	fixtures, err := filepath.Glob("testdata/apps/*.yaml")
	if err != nil || len(fixtures) == 0 {
		t.Fatalf("fixtures = %v (%v)", fixtures, err)
	}

	for _, fixture := range fixtures {
		t.Run(filepath.Base(fixture), func(t *testing.T) {
			t.Parallel()

			app, err := deployspec.Load(fixture)
			if err != nil {
				t.Fatal(err)
			}

			input := &DeployInput{}
			input.ApplyApp(app)

			if input.Build != nil {
				input.Image = convertedImage
			}

			want, err := compile(input)
			if err != nil {
				t.Fatal(err)
			}

			converted, err := ConvertApp(app)
			if err != nil {
				t.Fatal(err)
			}

			got, err := planProject(&DeployInput{Name: app.Metadata.Name, Project: &ProjectInput{Project: writeProject(t, converted)}})
			if err != nil {
				t.Fatal(err)
			}

			if len(got.components) != 1 || got.components[0].slug != want.slug || got.project.Slug != want.slug {
				t.Fatalf("the project publishes %+v, want one component and a blueprint named %q", got.components, want.slug)
			}

			if app.Spec.Workload.Build != nil {
				recipe := RecipeFromApp(app.Spec.Workload.Build)
				if built := got.components[0].recipe; built == nil || built.Repository != recipe.Repository ||
					built.Context != recipe.Context || built.Dockerfile != recipe.Dockerfile ||
					!reflect.DeepEqual(built.Buildpacks, recipe.Buildpacks) || !reflect.DeepEqual(built.Arguments, recipe.Arguments) ||
					len(built.Secrets) != len(recipe.Secrets) {
					t.Errorf("recipe = %+v, want %+v", built, recipe)
				}

				got.components[0].setImage(convertedImage)
			}

			size := input.Size
			if size == "" {
				size = "general.standard.small"
			}

			published := map[string]*ensured{want.slug: {versionRef: versionRef{id: "cmp", revision: 7}}}

			if got, want := asJSON(t, got.plan().components[0].render(7)), asJSON(t, want.component(7)); !reflect.DeepEqual(got, want) {
				t.Errorf("component\n got %v\nwant %v", got, want)
			}

			if got, want := asJSON(t, got.render(4, published, size)), asJSON(t, want.blueprint(4, "cmp", 7, size)); !reflect.DeepEqual(got, want) {
				t.Errorf("blueprint\n got %v\nwant %v", got, want)
			}
		})
	}
}

func TestConvertAppWritesReadableDocuments(t *testing.T) {
	t.Parallel()

	app, err := deployspec.Load("testdata/apps/build-with-secrets.yaml")
	if err != nil {
		t.Fatal(err)
	}

	converted, err := ConvertApp(app)
	if err != nil {
		t.Fatal(err)
	}

	want := map[string]string{
		".musher/config.yaml": `specVersion: v2
kind: PROJECT
metadata:
  slug: web
spec:
  images:
    web: ghcr.io/acme/web
`,
		".musher/blueprint.yaml": `specVersion: v2
kind: BLUEPRINT
metadata:
  slug: web
  revision: 1
  description: web, deployed with musher deploy.
spec:
  nodes:
    web:
      componentRef: ./components/web.yaml
      exposure:
        http: PUBLIC
      bindings:
        buildNpmToken:
          parameter: buildNpmToken
        buildSshKey:
          parameter: buildSshKey
        envLogLevel:
          value: debug
  parameters:
    buildNpmToken:
      ui:
        label: NPM_TOKEN
    buildSshKey:
      ui:
        label: SSH_KEY
`,
	}

	for _, file := range converted.Files {
		text := want[file.Path]
		if text == "" {
			continue
		}

		// The description holds a comma, which is why it is quoted.
		if got := strings.ReplaceAll(string(file.Content), `"`, ""); got != text {
			t.Errorf("%s\n%s\nwant\n%s", file.Path, got, text)
		}
	}

	lost := strings.Join(converted.Lost, "\n")
	for _, name := range []string{"spec.environment", "spec.replicas", "secrets.SSH_KEY"} {
		if !strings.Contains(lost, name) {
			t.Errorf("lost = %q, want it to name %s", lost, name)
		}
	}

	if strings.Contains(lost, "NPM_TOKEN") {
		t.Errorf("lost = %q, and NPM_TOKEN is still read from its variable", lost)
	}
}

func TestConvertAppRefusesASizeTheFormatHasNot(t *testing.T) {
	t.Parallel()

	app, err := deployspec.Load("testdata/apps/minimal.yaml")
	if err != nil {
		t.Fatal(err)
	}

	app.Spec.Size = "small"

	if _, err := ConvertApp(app); err == nil || !strings.Contains(err.Error(), "/spec/nodes/api/compute/profile") {
		t.Errorf("error = %v, want one about the compute profile", err)
	}
}
