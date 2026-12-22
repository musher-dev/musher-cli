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

// probedFixtures are the fixtures with a public HTTP endpoint, by file name, and
// the endpoint that their readiness probe checks.
var probedFixtures = map[string]string{
	"build-with-secrets": "http", "buildpacks": "http", "endpoints": "http", "env-and-size": "http",
}

// TestConvertedAppPublishesTheSameDocuments is the check that moving from
// musher.yaml to a project keeps the app as it is: for every fixture, the
// project publishes the component and the blueprint that deploying the file did.
// testdata/published holds those. They were recorded from that deploy, before it
// was removed, so they are not to be written again.
//
// There is one difference, and it is exact. The deploy of a file sent no
// readiness probe, and the platform refuses a public HTTP-family endpoint
// without one. So such a component has the probe now, and no other has.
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

			name := app.Metadata.Name

			converted, err := ConvertApp(app)
			if err != nil {
				t.Fatal(err)
			}

			got, err := planProject(&DeployInput{Name: name, Project: &ProjectInput{Project: writeProject(t, converted)}})
			if err != nil {
				t.Fatal(err)
			}

			if len(got.components) != 1 || got.components[0].slug != name || got.project.Slug != name {
				t.Fatalf("the project publishes %+v, want one component and a blueprint named %q", got.components, name)
			}

			if app.Spec.Workload.Build != nil {
				recipe := recipeOfApp(app.Spec.Workload.Build)
				if built := got.components[0].recipe; built == nil || built.Repository != recipe.Repository ||
					built.Context != recipe.Context || built.Dockerfile != recipe.Dockerfile ||
					!reflect.DeepEqual(built.Buildpacks, recipe.Buildpacks) || !reflect.DeepEqual(built.Arguments, recipe.Arguments) ||
					len(built.Secrets) != len(recipe.Secrets) {
					t.Errorf("recipe = %+v, want %+v", built, recipe)
				}

				got.components[0].setImage(convertedImage)
			}

			size := app.Spec.Size
			if size == "" {
				size = "general.standard.small"
			}

			published := map[string]*ensured{name: {versionRef: versionRef{id: "cmp-1", revision: 1}}}

			fromProject := map[string]any{
				"component": asJSON(t, got.plan().components[0].render(1)), "blueprint": asJSON(t, got.render(1, published, size)),
			}

			recorded := publishedGolden(t, fixture)
			golden := readGolden(t, recorded)

			if endpoint, probed := probedFixtures[strings.TrimSuffix(filepath.Base(fixture), ".yaml")]; probed {
				workload := object(golden, "component", fieldSpec, fieldWorkload)
				if _, stated := workload["health"]; stated {
					t.Fatalf("%s was recorded without a probe, and has one", recorded)
				}

				workload["health"] = map[string]any{"readiness": map[string]any{"tcp": map[string]any{"endpoint": endpoint}}}
			}

			if !reflect.DeepEqual(fromProject, golden) {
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
