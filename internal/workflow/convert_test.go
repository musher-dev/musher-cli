package workflow

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/deployspec"
	"github.com/musher-dev/musher-cli/internal/project"
)

const convertedImage = "ghcr.io/acme/built:v1@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// updateGolden records what deploying each musher.yaml publishes.
var updateGolden = flag.Bool("update-golden", false, "write testdata/published from what a musher.yaml publishes")

// publishedGolden is where the documents that a musher.yaml publishes are kept.
func publishedGolden(t *testing.T, fixture string) string {
	t.Helper()

	return filepath.Join("testdata", "published", strings.TrimSuffix(filepath.Base(fixture), ".yaml")+".json")
}

func readGolden(t *testing.T, path string) map[string]any {
	t.Helper()

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	var golden map[string]any
	if err := json.Unmarshal(raw, &golden); err != nil {
		t.Fatal(err)
	}

	return golden
}

func writeGolden(t *testing.T, path string, value map[string]any) {
	t.Helper()

	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, append(raw, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
}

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

			published := map[string]*ensured{want.slug: {versionRef: versionRef{id: "cmp-1", revision: 1}}}

			fromFile := map[string]any{
				"component": asJSON(t, want.component(1)), "blueprint": asJSON(t, want.blueprint(1, "cmp-1", 1, size)),
			}
			fromProject := map[string]any{
				"component": asJSON(t, got.plan().components[0].render(1)), "blueprint": asJSON(t, got.render(1, published, size)),
			}

			if !reflect.DeepEqual(fromProject, fromFile) {
				t.Errorf("the project publishes\n%v\nand musher.yaml\n%v", fromProject, fromFile)
			}

			recorded := publishedGolden(t, fixture)
			if *updateGolden {
				writeGolden(t, recorded, fromFile)
			}

			if golden := readGolden(t, recorded); !reflect.DeepEqual(fromProject, golden) {
				t.Errorf("the project publishes\n%v\nand %s holds\n%v", fromProject, recorded, golden)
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
		".musher/config.yaml": `# yaml-language-server: $schema=https://specifications.musher.dev/project/v2/project.schema.json
specVersion: v2
kind: PROJECT
metadata:
  slug: web
spec:
  images:
    web: ghcr.io/acme/web
`,
		".musher/blueprint.yaml": `# yaml-language-server: $schema=https://specifications.musher.dev/blueprint/v2/blueprint.schema.json
specVersion: v2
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

	// The config is last: it is what makes the others a project.
	if last := converted.Files[len(converted.Files)-1].Path; last != ".musher/config.yaml" {
		t.Errorf("the last file is %s", last)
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
