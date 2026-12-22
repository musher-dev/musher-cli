package workflow_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/build"
	"github.com/musher-dev/musher-cli/internal/deployspec"
	"github.com/musher-dev/musher-cli/internal/workflow"
)

// TestProjectUpdatesAnAppDeployedFromMusherYAML is the promise that moving to
// a project never creates a second app.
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
			api.reset()

			converted, err := workflow.ConvertApp(app)
			if err != nil {
				t.Fatal(err)
			}

			files := map[string]string{}
			for _, file := range converted.Files {
				files[strings.TrimPrefix(file.Path, ".musher/")] = string(file.Content)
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
			if len(api.components.lineages) != 1 || len(api.blueprints.lineages) != 1 || result.Revision != 2 || result.DeploymentID != "dep-1" {
				t.Errorf("result = %+v, want revision 2 of the same app", result)
			}
		})
	}
}

// deployedFromFile is the deploy of a musher.yaml, as it was when the file was
// read: with the image it built. The documents it publishes are those of
// testdata/published.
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
