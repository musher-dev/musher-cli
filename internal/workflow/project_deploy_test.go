package workflow_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/build"
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/project"
	"github.com/musher-dev/musher-cli/internal/workflow"
)

const buildToken = "npm-s3cr3t"

const (
	shopConfig = `specVersion: v2
kind: PROJECT
metadata: {slug: shop}
spec: {images: {shop: ghcr.io/acme/shop}}
`
	// shopComponent holds fields the typed client structs do not have: health,
	// volumes, outputs and a description of each input.
	shopComponent = `specVersion: v2
kind: COMPONENT
metadata: {revision: 41, description: Serves the shop.}
spec:
  type: SERVICE
  workload:
    build:
      dockerfile: Dockerfile
      secrets: {NPM_TOKEN: {input: npmToken}}
    endpoints: {http: {protocol: HTTP, targetPort: 8080}}
    health:
      readiness: {http: {endpoint: http, path: /healthz}}
    volumes:
      data: {mountPath: /data, minSizeGiB: 1}
  contract:
    inputs:
      npmToken: {description: Reads private packages., schema: {type: string}, sensitive: true}
      apiKey: {description: The key., schema: {type: string}, sensitive: true, target: {envVar: API_KEY}}
    outputs:
      address: {description: Where it serves., schema: {type: string}, from: {endpoint: http, property: privateAddress}}
`
	shopBlueprint = `specVersion: v2
kind: BLUEPRINT
metadata: {slug: shop, revision: 17, description: A shop.}
spec:
  nodes:
    web:
      componentRef: ./components/shop.yaml
      compute: {profile: general.standard.small, placement: {acceleratorInterconnect: pcie}}
      exposure: {http: PUBLIC}
      volumes: {data: {sizeGiB: 10}}
      bindings:
        npmToken: {parameter: npmToken}
        apiKey: {parameter: apiKey}
  parameters:
    npmToken: {ui: {label: NPM token}}
    apiKey: {ui: {label: API key}}
`
)

func shopFiles() map[string]string {
	return map[string]string{
		"config.yaml": shopConfig, "blueprint.yaml": shopBlueprint, "components/shop.yaml": shopComponent,
	}
}

// loadProject writes a .musher/ directory and loads it.
func loadProject(t *testing.T, files map[string]string) *project.Project {
	t.Helper()

	root := t.TempDir()

	for name, content := range files {
		path := filepath.Join(root, project.Directory, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	loaded, report, err := project.Load(filepath.Join(root, project.Directory))
	if err != nil {
		t.Fatal(err)
	}

	if loaded == nil {
		raw, _ := json.Marshal(report) //nolint:errchkjson // shown to explain a failure
		t.Fatalf("the project is INVALID: %s", raw)
	}

	return loaded
}

func projectInput(loaded *project.Project, env map[string]string) workflow.DeployInput {
	return workflow.DeployInput{Name: loaded.Slug, Env: env, Project: &workflow.ProjectInput{Project: loaded}}
}

// contentBuilder pushes an image whose digest depends on its repository and on
// content, and gives each build a tag of its own, as a build outside a clean
// checkout gets.
type contentBuilder struct {
	content  string
	requests []build.Request
	log      func(string)
}

//nolint:gocritic // hugeParam: implements build.Builder.
func (b *contentBuilder) Build(_ context.Context, req build.Request, _ chan<- build.Event) (build.Result, error) {
	b.requests = append(b.requests, req)

	if b.log != nil {
		b.log("build " + req.Recipe.Repository)
	}

	sum := sha256.Sum256([]byte(req.Recipe.Repository + b.content))
	digest := "sha256:" + hex.EncodeToString(sum[:])
	tag := fmt.Sprintf("build.%d", len(b.requests))

	return build.Result{
		Ref: req.Recipe.Repository + ":" + tag + "@" + digest, Repository: req.Recipe.Repository, Tag: tag, Digest: digest,
	}, nil
}

func (b *contentBuilder) options() workflow.DeployOptions {
	return workflow.DeployOptions{Detach: true, Build: &workflow.DeployBuild{
		Engine:    func(build.Recipe) (build.Builder, error) { return b, nil },
		LookupEnv: func(name string) (string, bool) { return buildToken, name == "NPM_TOKEN" },
	}}
}

func TestProjectDeployPublishesTheAuthoredDocuments(t *testing.T) {
	t.Parallel()

	api, builder, rep := baseAPI(), &contentBuilder{}, &captureReporter{}
	loaded := loadProject(t, shopFiles())

	result, err := workflow.Deploy(t.Context(), api, rep, projectInput(loaded, map[string]string{"API_KEY": "k-1"}), builder.options())
	if err != nil {
		t.Fatal(err)
	}

	if len(builder.requests) != 1 || builder.requests[0].Root != loaded.Source {
		t.Fatalf("builds = %+v, want one from the project's directory %s", builder.requests, loaded.Source)
	}

	component := api.components.document(t, "shop", 1)

	raw, err := json.Marshal(component)
	if err != nil {
		t.Fatal(err)
	}

	// Fields the client's structs do not know reach the request.
	for _, want := range []string{
		`"readiness":{"http":{"endpoint":"http","path":"/healthz"}}`, `"volumes":{"data":{"minSizeGiB":1,"mountPath":"/data"}}`,
		`"outputs":{"address":`, `"description":"Serves the shop."`, `"source":{"image":"` + result.Built.Ref + `"}`, `"revision":1`,
	} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("component = %s\nwant it to hold %s", raw, want)
		}
	}

	for _, unwanted := range []string{`"build"`, "npmToken", "41"} {
		if strings.Contains(string(raw), unwanted) {
			t.Errorf("component = %s\nwant no %s", raw, unwanted)
		}
	}

	raw, err = json.Marshal(api.blueprints.document(t, "shop", 1))
	if err != nil {
		t.Fatal(err)
	}

	want := `{"kind":"BLUEPRINT","metadata":{"description":"A shop.","revision":1,"slug":"shop"},"spec":{"nodes":{"web":{` +
		`"bindings":{"apiKey":{"parameter":"apiKey"}},"componentRef":"cmp-1",` +
		`"compute":{"placement":{"acceleratorInterconnect":"pcie"},"profile":"general.standard.small"},"exposure":{"http":"PUBLIC"},` +
		`"revision":1,"volumes":{"data":{"sizeGiB":10}}}},"parameters":{"apiKey":{"ui":{"label":"API key"}}}},"specVersion":"v2"}`
	if string(raw) != want {
		t.Errorf("blueprint = %s\nwant        %s", raw, want)
	}

	if got := api.deployedInputs[0]; got.Name != "shop" || got.Parameters["apiKey"] != "k-1" || got.Replicas != 0 {
		t.Errorf("deployment = %+v", got)
	}

	if result.Image != result.Built.Ref || len(result.Components) != 1 || result.Components[0].Slug != "shop" || result.Replicas != 1 {
		t.Errorf("result = %+v", result)
	}

	// The repository is shown before the push.
	notes := rep.stepNotesSnapshot()
	shown := slices.IndexFunc(notes, func(note string) bool {
		return strings.HasPrefix(note, workflow.StepBuild) && strings.Contains(note, "ghcr.io/acme/shop")
	})
	pushed := slices.IndexFunc(notes, func(note string) bool { return strings.HasPrefix(note, workflow.StepPush) })

	if shown < 0 || shown > pushed {
		t.Errorf("steps = %q, want the repository named before the push", notes)
	}

	if narrative := strings.Join(notes, "\n"); strings.Contains(narrative, "k-1") || strings.Contains(narrative, buildToken) {
		t.Errorf("steps = %q, which hold a secret", notes)
	}
}

// TestProjectDeployTwicePublishesOnce is the rule that an unchanged digest is
// an unchanged component, though the second build has another tag.
func TestProjectDeployTwicePublishesOnce(t *testing.T) {
	t.Parallel()

	api, builder := baseAPI(), &contentBuilder{}
	input := projectInput(loadProject(t, shopFiles()), map[string]string{"API_KEY": "k-1"})

	deployOnce(t, api, input, builder.options())
	api.reset()

	input.Env = nil // the deployment keeps the value it was given

	result := deployOnce(t, api, input, builder.options())

	if writes := api.writes(); len(writes) != 0 {
		t.Errorf("the second run wrote %v", writes)
	}

	if !result.Unchanged || result.Revision != 1 || len(builder.requests) != 2 {
		t.Errorf("result = %+v after %d builds", result, len(builder.requests))
	}

	builder.content = "changed"

	if result = deployOnce(t, api, input, builder.options()); result.Unchanged || result.Revision != 2 {
		t.Errorf("result = %+v, want revision 2 for a new digest", result)
	}

	if got := api.components.statuses("shop"); len(got) != 2 {
		t.Errorf("components = %v, want a second revision", got)
	}
}

func TestProjectDeploySubmitsAParameterGivenAgain(t *testing.T) {
	t.Parallel()

	api, builder := baseAPI(), &contentBuilder{}
	input := projectInput(loadProject(t, shopFiles()), map[string]string{"API_KEY": "k-1"})

	deployOnce(t, api, input, builder.options())
	api.reset()

	input.Env = map[string]string{"API_KEY": "k-2"}
	result := deployOnce(t, api, input, builder.options())

	if len(api.updates) != 1 || api.updates[0].Parameters["apiKey"] != "k-2" || api.updates[0].Revision != 0 || result.Unchanged {
		t.Errorf("updates = %+v, unchanged = %v", api.updates, result.Unchanged)
	}
}

const (
	workerComponent = `specVersion: v2
kind: COMPONENT
metadata: {revision: 1, description: Works.}
spec:
  type: WORKER
  workload:
    build: {dockerfile: worker.Dockerfile}
`
	twoNodes = `specVersion: v2
kind: BLUEPRINT
metadata: {slug: shop, revision: 1, description: A shop.}
spec:
  nodes:
    db: {componentRef: 018f6b3a-4c21-7b8e-9d5f-2a1c6e0b4d73, revision: 3, compute: {profile: general.standard.small}}
    fast: {componentRef: ./components/worker.yaml, compute: {profile: general.performance.small}}
    slow: {componentRef: ./components/worker.yaml}
    web: {componentRef: ./components/shop.yaml}
`
	plainComponent = `specVersion: v2
kind: COMPONENT
metadata: {revision: 1, description: Serves.}
spec:
  type: SERVICE
  workload:
    build: {dockerfile: Dockerfile}
    endpoints: {http: {protocol: HTTP, targetPort: 8080}}
`
)

func twoComponentFiles() map[string]string {
	return map[string]string{
		"config.yaml": strings.Replace(shopConfig, "{shop: ghcr.io/acme/shop}",
			"{shop: ghcr.io/acme/shop, worker: ghcr.io/acme/worker}", 1),
		"blueprint.yaml": twoNodes, "components/shop.yaml": plainComponent, "components/worker.yaml": workerComponent,
	}
}

func TestProjectDeployWithSeveralComponents(t *testing.T) {
	t.Parallel()

	api, builder := baseAPI(), &contentBuilder{}

	result := deployOnce(t, api, projectInput(loadProject(t, twoComponentFiles()), nil), builder.options())

	if got := slices.Sorted(maps.Keys(api.components.lineages)); !slices.Equal(got, []string{"shop", "shop-worker"}) {
		t.Errorf("components = %v, want the project's own slug and shop-worker", got)
	}

	if len(builder.requests) != 2 || result.Built != nil || result.Image != "" || len(result.Components) != 2 {
		t.Errorf("result = %+v after %d builds", result, len(builder.requests))
	}

	raw, err := json.Marshal(api.blueprints.document(t, "shop", 1)["spec"])
	if err != nil {
		t.Fatal(err)
	}

	worker, web := api.components.lineages["shop-worker"].id, api.components.lineages["shop"].id

	want := `{"nodes":{` +
		`"db":{"componentRef":"018f6b3a-4c21-7b8e-9d5f-2a1c6e0b4d73","compute":{"profile":"general.standard.small"},"revision":3},` +
		`"fast":{"componentRef":"` + worker + `","compute":{"profile":"general.performance.small"},"revision":1},` +
		`"slow":{"componentRef":"` + worker + `","compute":{"profile":"general.standard.small"},"revision":1},` +
		`"web":{"componentRef":"` + web + `","compute":{"profile":"general.standard.small"},"revision":1}}}`
	if string(raw) != want {
		t.Errorf("blueprint = %s\nwant        %s", raw, want)
	}
}

// TestProjectDeployRefusesBeforeBuilding lists what stops a deploy while
// nothing has been built, pushed or written.
func TestProjectDeployRefusesBeforeBuilding(t *testing.T) {
	t.Parallel()

	with := func(files, changes map[string]string) map[string]string {
		maps.Copy(files, changes)

		for name, content := range files {
			if content == "" {
				delete(files, name)
			}
		}

		return files
	}

	tests := []struct {
		name  string
		files map[string]string
		edit  func(*workflow.DeployInput)
		api   func(*fakeAPI)
		want  []string
	}{
		{name: "a required parameter", files: shopFiles(), want: []string{"parameter apiKey"}},
		{
			name: "no blueprint", want: []string{"no blueprint.yaml"},
			files: with(shopFiles(), map[string]string{"blueprint.yaml": ""}),
		},
		{
			name: "env with several components", files: twoComponentFiles(), want: []string{"--env", "one component"},
			edit: func(input *workflow.DeployInput) { input.Env = map[string]string{"A": "secret-value"} },
		},
		{
			name: "size with several components", files: twoComponentFiles(), want: []string{"--size", "one component"},
			edit: func(input *workflow.DeployInput) { input.Size = "general.standard.small" },
		},
		{
			name: "repository with several builds", files: twoComponentFiles(), want: []string{"--repository", "shop, worker"},
			edit: func(input *workflow.DeployInput) { input.Project.Repository = "ghcr.io/acme/one" },
		},
		{
			name: "one default repository for two builds", want: []string{"shop and worker", "ghcr.io/acme/one"},
			files: with(twoComponentFiles(), map[string]string{"config.yaml": strings.Replace(shopConfig, "{images: {shop: ghcr.io/acme/shop}}", "{}", 1)}),
			edit:  func(input *workflow.DeployInput) { input.Project.DefaultRepository = "ghcr.io/acme/one" },
		},
		{
			name: "no repository", want: []string{"spec.images.shop"},
			files: with(shopFiles(), map[string]string{"config.yaml": strings.Replace(shopConfig, "{images: {shop: ghcr.io/acme/shop}}", "{}", 1)}),
		},
		{
			name: "a file name that makes no slug", want: []string{".musher/components/Shop_Web.yaml", "shop-Shop_Web"},
			files: with(shopFiles(), map[string]string{
				"config.yaml":          strings.Replace(shopConfig, "{images: {shop: ghcr.io/acme/shop}}", "{}", 1),
				"components/shop.yaml": "", "components/Shop_Web.yaml": shopComponent,
				"blueprint.yaml": strings.Replace(shopBlueprint, "shop.yaml", "Shop_Web.yaml", 1),
			}),
		},
		{
			name: "someone else's deployment", files: shopFiles(), want: []string{"does not manage"},
			edit: func(input *workflow.DeployInput) { input.Env = map[string]string{"API_KEY": "k"} },
			api: func(api *fakeAPI) {
				api.existing = &client.Deployment{
					Metadata: client.DeploymentMetadata{ID: "dep-9", Name: "shop"},
					Spec:     client.DeploymentSpec{BlueprintID: "bp-other", BlueprintVersion: 1},
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			api, builder := baseAPI(), &contentBuilder{}
			if tt.api != nil {
				tt.api(api)
			}

			input := projectInput(loadProject(t, tt.files), nil)
			if tt.edit != nil {
				tt.edit(&input)
			}

			_, err := workflow.Deploy(t.Context(), api, nil, input, builder.options())
			if err == nil {
				t.Fatal("the deploy was accepted")
			}

			for _, want := range tt.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error = %v, want it to say %q", err, want)
				}
			}

			if strings.Contains(err.Error(), "secret-value") {
				t.Errorf("error = %v, which repeats a value", err)
			}

			if len(builder.requests) != 0 || len(api.writes()) != 0 {
				t.Errorf("%d builds and the writes %v came first", len(builder.requests), api.writes())
			}
		})
	}
}

func TestProjectDeployChecksEveryBuildFirst(t *testing.T) {
	t.Parallel()

	builder := &contentBuilder{}
	opts := builder.options()
	opts.Build.LookupEnv = func(string) (string, bool) { return "", false }

	_, err := workflow.Deploy(t.Context(), baseAPI(), nil,
		projectInput(loadProject(t, shopFiles()), map[string]string{"API_KEY": "k"}), opts)

	var usage *workflow.UsageError
	if !errors.As(err, &usage) || !strings.Contains(err.Error(), "NPM_TOKEN is not set") || len(builder.requests) != 0 {
		t.Errorf("error = %v after %d builds", err, len(builder.requests))
	}
}

// TestProjectRepositoryOrder is the order of project v2 §4 with the flag over
// it: the flag, the project's config, the user's setting.
func TestProjectRepositoryOrder(t *testing.T) {
	t.Parallel()

	named := loadProject(t, shopFiles())
	files := shopFiles()
	files["config.yaml"] = strings.Replace(shopConfig, "{images: {shop: ghcr.io/acme/shop}}", "{}", 1)
	unnamed := loadProject(t, files)

	for _, tt := range []struct {
		project       *project.Project
		flag, setting string
		want          string
	}{
		{named, "ghcr.io/flag/shop", "ghcr.io/setting/shop", "ghcr.io/flag/shop"},
		{named, "", "ghcr.io/setting/shop", "ghcr.io/acme/shop"},
		{unnamed, "", "ghcr.io/setting/shop", "ghcr.io/setting/shop"},
	} {
		builds, err := workflow.ProjectBuilds(tt.project, tt.flag, tt.setting, nil)
		if err != nil || len(builds) != 1 || builds[0].Recipe.Repository != tt.want {
			t.Errorf("builds = %+v, %v, want one to %s", builds, err, tt.want)
		}
	}
}

func TestProjectDeployRunsAnImageInPlaceOfTheBuild(t *testing.T) {
	t.Parallel()

	api, builder := baseAPI(), &contentBuilder{}
	input := projectInput(loadProject(t, shopFiles()), map[string]string{"API_KEY": "k"})
	input.Image = builtRef

	if result := deployOnce(t, api, input, builder.options()); result.Image != builtRef || len(builder.requests) != 0 {
		t.Errorf("image = %q after %d builds", result.Image, len(builder.requests))
	}
}

func TestProjectSpecErrorNamesTheFileAndLine(t *testing.T) {
	t.Parallel()

	api, builder := baseAPI(), &contentBuilder{}
	api.validation = &client.SpecValidationResult{
		Status: client.ValidationInvalid,
		Diagnostics: []client.SpecDiagnostic{{
			Severity: "ERROR", Code: "ERR_X", Pointer: "/spec/workload/health/readiness", Message: "is wrong",
		}},
	}

	_, err := workflow.Deploy(t.Context(), api, nil,
		projectInput(loadProject(t, shopFiles()), map[string]string{"API_KEY": "k"}), builder.options())

	var invalid *workflow.SpecError
	if !errors.As(err, &invalid) || !invalid.Project || len(invalid.Lines()) != 1 {
		t.Fatalf("error = %v", err)
	}

	if line := invalid.Lines()[0]; !strings.Contains(line, "/.musher/components/shop.yaml:12:7 /spec/workload/health/readiness: is wrong") {
		t.Errorf("line = %q", line)
	}

	if strings.Contains(err.Error(), "musher.yaml") {
		t.Errorf("error = %v, which names a file the project has not", err)
	}
}
