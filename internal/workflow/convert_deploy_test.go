package workflow_test

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/build"
	"github.com/musher-dev/musher-cli/internal/deployspec"
	"github.com/musher-dev/musher-cli/internal/testutil"
	"github.com/musher-dev/musher-cli/internal/workflow"
)

// TestProjectUpdatesAnAppDeployedFromMusherYAML is the promise that moving to
// a project never creates a second app. A public endpoint's readiness probe is
// the one thing that the file's deploy did not publish, so the first deploy of
// the project makes one new revision to add it, and the next deploy makes none.
func TestProjectUpdatesAnAppDeployedFromMusherYAML(t *testing.T) {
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

			// The key is a file of this machine in the fixture.
			if recipe := app.Spec.Workload.Build; recipe != nil && recipe.Secrets != nil {
				recipe.Secrets = map[string]deployspec.AppBuildSecret{"NPM_TOKEN": {Env: "NPM_TOKEN"}}
			}

			app.Spec.Environment = ""

			api, builder := baseAPI(), &contentBuilder{}

			fromFile := deployedFromFile(t, app, builder)

			deployOnce(t, api, fromFile, builder.options())
			probed := api.components.forgetProbe(t, app.Metadata.Name)

			api.reset()

			converted, err := workflow.ConvertApp(app)
			if err != nil {
				t.Fatal(err)
			}

			files := map[string]string{}
			for _, file := range converted.Files {
				files[strings.TrimPrefix(file.Path, ".musher/")] = string(file.Content)
			}

			revision := 1

			if probed {
				revision = 2

				result := deployOnce(t, api, projectInput(loadProject(t, files), nil), builder.options())
				if result.Unchanged || result.Revision != revision || result.DeploymentID != "dep-1" {
					t.Errorf("result = %+v, want revision 2 of the same app", result)
				}

				workload := object(api.components.document(t, app.Metadata.Name, revision), "spec", "workload")
				if workload["health"] == nil {
					t.Errorf("no probe was published: %v", workload)
				}

				api.reset()
			}

			result := deployOnce(t, api, projectInput(loadProject(t, files), nil), builder.options())

			if writes := api.writes(); len(writes) != 0 || !result.Unchanged {
				t.Errorf("deploying the converted project wrote %v", writes)
			}

			builder.content = "changed"

			if app.Spec.Workload.Build == nil {
				return
			}

			result = deployOnce(t, api, projectInput(loadProject(t, files), nil), builder.options())
			if len(api.components.lineages) != 1 || len(api.blueprints.lineages) != 1 || result.Revision != revision+1 || result.DeploymentID != "dep-1" {
				t.Errorf("result = %+v, want revision %d of the same app", result, revision+1)
			}
		})
	}
}

// forgetProbe takes the readiness probe out of a stored component, and says
// whether there was one. What is left is what an app deployed from a musher.yaml
// has: the documents of testdata/published, from before the platform asked for
// a probe.
func (l *fakeLibrary) forgetProbe(t *testing.T, slug string) bool {
	t.Helper()

	stored := l.document(t, slug, 1)
	workload := object(stored, "spec", "workload")

	if workload["health"] == nil {
		return false
	}

	delete(workload, "health")

	l.lineages[slug].versions[0].document, _ = encode(stored)

	return true
}

// object is the object at a path of a decoded document.
func object(doc map[string]any, keys ...string) map[string]any {
	found, _ := nested(doc, keys...).(map[string]any)

	return found
}

// TestPlatformRefusesAPublicEndpointWithoutAProbe keeps the fake honest: it
// refuses what the platform refuses, so a deploy that forgets the probe fails
// in these tests too.
func TestPlatformRefusesAPublicEndpointWithoutAProbe(t *testing.T) {
	t.Parallel()

	files := shopFiles()
	probe := "    health:\n      readiness: {http: {endpoint: http, path: /healthz}}\n"

	component := strings.Replace(files["components/shop.yaml"], probe, "", 1)
	if component == files["components/shop.yaml"] {
		t.Fatal("the shop has no probe to take away")
	}

	files["components/shop.yaml"] = component
	builder := &contentBuilder{}

	_, err := workflow.Deploy(t.Context(), baseAPI(), nil, projectInput(loadProject(t, files), map[string]string{"API_KEY": "k-1"}), builder.options())

	var refused *workflow.SpecError
	if !errors.As(err, &refused) || len(refused.Diagnostics) != 1 || refused.Diagnostics[0].Code != testutil.ReadinessRequired {
		t.Errorf("Deploy() error = %v, want %s", err, testutil.ReadinessRequired)
	}
}

// deployedFromFile is the deploy of a musher.yaml, as it was when the file was
// read: with the image it built.
func deployedFromFile(t *testing.T, app *deployspec.App, builder *contentBuilder) workflow.DeployInput {
	t.Helper()

	workload := &app.Spec.Workload
	input := workflow.DeployInput{
		Name: app.Metadata.Name, Image: workload.Image, Kind: workload.Kind, Size: app.Spec.Size, Replicas: app.Spec.Replicas,
		Command: workload.Command, Env: workload.Env, Endpoints: map[string]workflow.DeployEndpoint{},
	}

	if workload.Schedule != nil {
		input.Schedule = workload.Schedule.Cron
	}

	for name, endpoint := range workload.Endpoints {
		input.Endpoints[name] = workflow.DeployEndpoint{
			TargetPort: endpoint.Port(), Protocol: endpoint.Protocol, Visibility: endpoint.Visibility,
		}
	}

	if workload.Build != nil {
		built, err := builder.Build(t.Context(), build.Request{Recipe: build.Recipe{Repository: workload.Build.Repository}}, nil)
		if err != nil {
			t.Fatal(err)
		}

		input.Image = built.Ref
	}

	return input
}
