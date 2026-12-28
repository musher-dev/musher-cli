package main

import (
	"context"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/build"
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/config"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/tui"
	"github.com/musher-dev/musher-cli/internal/workflow"
)

const (
	projectConfig = `specVersion: v2
kind: PROJECT
metadata: {slug: shop}
spec: {images: {shop: ghcr.io/acme/shop}}
`
	twoNodesBlueprint = `specVersion: v2
kind: BLUEPRINT
metadata: {slug: shop, revision: 1, description: A shop.}
spec:
  nodes:
    jobs: {componentRef: ./components/worker.yaml, compute: {profile: general.standard.small}}
    web:
      componentRef: ./components/shop.yaml
      compute: {profile: general.standard.small}
      bindings: {apiKey: {parameter: apiKey}}
  parameters: {apiKey: {ui: {label: API key}}}
`
	twoImagesConfig = `specVersion: v2
kind: PROJECT
metadata: {slug: shop}
spec: {images: {shop: ghcr.io/acme/shop, worker: ghcr.io/acme/worker}}
`
	projectBlueprint = `specVersion: v2
kind: BLUEPRINT
metadata: {slug: shop, revision: 1, description: A shop.}
spec:
  nodes:
    web:
      componentRef: ./components/shop.yaml
      compute: {profile: general.standard.small}
      exposure: {http: PUBLIC}
      bindings: {apiKey: {parameter: apiKey}}
  parameters:
    apiKey: {ui: {label: API key}}
`
	projectComponentFile = `specVersion: v2
kind: COMPONENT
metadata: {revision: 1, description: Serves the shop.}
spec:
  type: SERVICE
  workload:
    build: {dockerfile: Dockerfile, arguments: {MODE: release}}
    endpoints: {http: {protocol: HTTP, targetPort: 8080}}
    health: {readiness: {tcp: {endpoint: http}}}
  contract:
    inputs:
      apiKey: {description: The key., schema: {type: string}, sensitive: true, target: {envVar: API_KEY}}
`
	projectWorkerFile = `specVersion: v2
kind: COMPONENT
metadata: {revision: 1, description: Works.}
spec:
  type: WORKER
  workload:
    build: {dockerfile: worker.Dockerfile}
`
)

// inProject writes a project, adds or replaces the given files, and makes its
// root the working directory. An empty file is removed.
func inProject(t *testing.T, changes map[string]string) string {
	t.Helper()

	files := map[string]string{
		".git/HEAD": "ref", ".musher/config.yaml": projectConfig, ".musher/blueprint.yaml": projectBlueprint,
		".musher/components/shop.yaml": projectComponentFile, "Dockerfile": "FROM scratch\n", "worker.Dockerfile": "FROM scratch\n",
	}

	maps.Copy(files, changes)

	root := t.TempDir()

	for name, content := range files {
		if content == "" {
			continue
		}

		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}

		writeTestFile(t, path, content)
	}

	t.Chdir(root)

	return root
}

// appFiles is a project that builds one image.
func appFiles(slug string) map[string]string {
	return map[string]string{
		".musher/config.yaml": "specVersion: v2\nkind: PROJECT\nmetadata: {slug: " + slug + "}\n" +
			"spec: {images: {" + slug + ": ghcr.io/acme/" + slug + "}}\n",
		".musher/blueprint.yaml": "specVersion: v2\nkind: BLUEPRINT\nmetadata: {slug: " + slug + ", revision: 1, description: An app.}\n" +
			"spec: {nodes: {" + slug + ": {componentRef: ./components/" + slug + ".yaml}}}\n",
		".musher/components/" + slug + ".yaml": "specVersion: v2\nkind: COMPONENT\nmetadata: {revision: 1, description: Serves the app.}\n" +
			"spec:\n  type: SERVICE\n  workload:\n    build: {dockerfile: Dockerfile, arguments: {NODE_ENV: production}}\n" +
			"    endpoints: {http: {protocol: HTTP, targetPort: 3000}}\n",
	}
}

// keepingAPI remembers what a first deploy published, so that a second one
// finds it.
type keepingAPI struct {
	*stubAPI

	component, blueprint json.RawMessage
	slugs                []string
	deployed             client.DeployBlueprintInput
	writes               int
}

func (k *keepingAPI) keep(kept *json.RawMessage, slug string, doc any) error {
	k.writes++
	k.slugs = append(k.slugs, slug)

	raw, err := json.Marshal(doc)
	*kept = raw

	return err //nolint:wrapcheck // a test's own fake
}

func (k *keepingAPI) CreateComponent(ctx context.Context, orgID, slug string, doc any) (*client.ComponentVersion, error) {
	if err := k.keep(&k.component, slug, doc); err != nil {
		return nil, err
	}

	return k.stubAPI.CreateComponent(ctx, orgID, slug, doc)
}

func (k *keepingAPI) ListComponentsBySlug(context.Context, string, string) ([]client.Component, error) {
	if k.component == nil {
		return nil, nil
	}

	return []client.Component{{ID: "cmp-1"}}, nil
}

func (k *keepingAPI) LatestComponentRevision(context.Context, string) (*client.VersionSummary, error) {
	return &client.VersionSummary{Revision: 1, Status: client.VersionStatusPublished}, nil
}

func (k *keepingAPI) GetComponentVersion(context.Context, string, int) (*client.ComponentVersion, error) {
	version := stubComponentVersion(client.VersionStatusPublished)
	version.Document = k.component

	return version, nil
}

func (k *keepingAPI) CreateBlueprint(ctx context.Context, orgID, slug string, doc any) (*client.BlueprintVersion, error) {
	if err := k.keep(&k.blueprint, slug, doc); err != nil {
		return nil, err
	}

	return k.stubAPI.CreateBlueprint(ctx, orgID, slug, doc)
}

func (k *keepingAPI) ListBlueprintsBySlug(context.Context, string, string) ([]client.Blueprint, error) {
	if k.blueprint == nil {
		return nil, nil
	}

	return []client.Blueprint{{ID: "bp-1"}}, nil
}

func (k *keepingAPI) LatestBlueprintRevision(context.Context, string) (*client.VersionSummary, error) {
	return &client.VersionSummary{Revision: 1, Status: client.VersionStatusPublished}, nil
}

func (k *keepingAPI) GetBlueprintVersion(context.Context, string, int) (*client.BlueprintVersion, error) {
	version := stubBlueprintVersion(client.VersionStatusPublished)
	version.Document = k.blueprint

	return version, nil
}

func (k *keepingAPI) DeployBlueprint(
	ctx context.Context, orgID string, input client.DeployBlueprintInput,
) (*client.Deployment, error) {
	k.writes++
	k.deployed = input
	k.existing = &client.Deployment{
		Metadata: client.DeploymentMetadata{ID: "dep-1", Name: input.Name},
		Spec:     client.DeploymentSpec{BlueprintID: "bp-1", BlueprintVersion: 1},
	}

	return k.stubAPI.DeployBlueprint(ctx, orgID, input)
}

func deployProjectHere(t *testing.T, api workflow.DeployAPI, flags *deployFlags, asJSON bool) (stdout, stderr string, err error) {
	t.Helper()

	out, stdoutBuf, stderrBuf := testWriter(false, asJSON)

	input, err := resolveDeployInput(out, nil, flags, config.Load())
	if err != nil {
		return stdoutBuf.String(), stderrBuf.String(), err
	}

	opts := watchOptions()
	opts.Build = &workflow.DeployBuild{Engine: (&stubBuilder{}).engine(), Tag: "v7"}

	err = executeDeploy(t.Context(), out, api, input, opts)

	return stdoutBuf.String(), stderrBuf.String(), err
}

func TestDeployProjectTwice(t *testing.T) {
	inProject(t, nil)

	const secret = "k-s3cr3t"

	api := &keepingAPI{stubAPI: settledAPI()}

	stdout, stderr, err := deployProjectHere(t, api, &deployFlags{envPairs: []string{"API_KEY=" + secret}}, false)
	if err != nil {
		t.Fatalf("deploy: %v\n%s", err, stderr)
	}

	t.Logf("first run, stdout:\n%s\nstderr:\n%s", stdout, stderr)

	if stdout != "https://api.acme.dev\n" {
		t.Errorf("stdout = %q, want the URL alone", stdout)
	}

	if strings.Index(stderr, "to push to ghcr.io/acme/shop") > strings.Index(stderr, "Pushing the image") {
		t.Errorf("stderr = %s\nwant the repository before the push", stderr)
	}

	if api.deployed.Name != "shop" || api.deployed.Parameters["apiKey"] != secret || strings.Join(api.slugs, " ") != "shop shop" {
		t.Errorf("deployed = %+v under %v", api.deployed, api.slugs)
	}

	if strings.Contains(string(api.component)+string(api.blueprint)+stdout+stderr, secret) {
		t.Error("the secret left the deployment's parameters")
	}

	api.writes = 0

	stdout, stderr, err = deployProjectHere(t, api, &deployFlags{}, false)
	if err != nil || api.writes != 0 {
		t.Fatalf("the second run wrote %d times (%v)\n%s", api.writes, err, stderr)
	}

	t.Logf("second run, stdout:\n%s\nstderr:\n%s", stdout, stderr)

	stdout, stderr, err = deployProjectHere(t, api, &deployFlags{}, true)
	if err != nil || stderr != "" {
		t.Fatalf("--json: %v, stderr %q", err, stderr)
	}

	t.Logf("second run with --json:\n%s", stdout)

	var payload deployPayload
	if err := json.Unmarshal([]byte(stdout), &payload); err != nil || !payload.Unchanged || payload.Image == "" ||
		len(payload.Components) != 1 || payload.Components[0].Slug != "shop" || payload.Components[0].Revision != 1 {
		t.Errorf("payload = %+v (%v)", payload, err)
	}
}

func TestDeployProjectRefusals(t *testing.T) {
	broken := map[string]string{".musher/components/shop.yaml": strings.Replace(projectComponentFile, "SERVICE", "SERVER", 1)}

	t.Run("an invalid document", func(t *testing.T) {
		inProject(t, broken)

		api := &keepingAPI{stubAPI: settledAPI()}

		stdout, stderr, err := deployProjectHere(t, api, &deployFlags{}, false)
		wantCLIError(t, err, clierrors.ExitInvalidSpec, "2 of 3 documents are invalid", "musher validate")

		// The line is the one validate writes.
		if stdout != "" || !strings.Contains(stderr, ".musher/components/shop.yaml:5:3: error: ") || api.writes != 0 {
			t.Errorf("stdout = %q, stderr = %q, %d writes", stdout, stderr, api.writes)
		}

		_, err = resolveBuilds(discardWriter(), nil, &buildFlags{}, config.Load())
		wantCLIError(t, err, clierrors.ExitInvalidSpec)
	})

	t.Run("a parameter without a value", func(t *testing.T) {
		inProject(t, nil)

		api := &keepingAPI{stubAPI: settledAPI()}

		_, stderr, err := deployProjectHere(t, api, &deployFlags{}, false)
		wantCLIError(t, err, clierrors.ExitUsage, "apiKey", "--env")

		if strings.Contains(stderr, "Building") || api.writes != 0 {
			t.Errorf("stderr = %q, %d writes, want neither a build nor a write", stderr, api.writes)
		}
	})

	t.Run("no blueprint", func(t *testing.T) {
		inProject(t, map[string]string{".musher/blueprint.yaml": ""})

		_, _, err := deployProjectHere(t, settledAPI(), &deployFlags{}, false)
		wantCLIError(t, err, clierrors.ExitUsage, "no blueprint.yaml")
	})

	t.Run("a deploy that does not build", func(t *testing.T) {
		inProject(t, nil)

		out := discardWriter()

		input, err := resolveDeployInput(out, nil, &deployFlags{noBuild: true, envPairs: []string{"API_KEY=k"}}, config.Load())
		if err != nil {
			t.Fatal(err)
		}

		wantCLIError(t, executeDeploy(t.Context(), out, settledAPI(), input, watchOptions()), clierrors.ExitUsage, "does not build")
	})

	for name, flags := range map[string]*deployFlags{"--port": {port: 80}, "--kind": {kind: "JOB"}} {
		t.Run(name, func(t *testing.T) {
			inProject(t, nil)

			_, err := resolveDeployInput(discardWriter(), nil, flags, config.Load())
			wantCLIError(t, err, clierrors.ExitUsage, name)
		})
	}
}

func TestSourcePrecedence(t *testing.T) {
	t.Run("a musher.yaml beside a project is passed over, with a warning", func(t *testing.T) {
		// Nothing reads it, so it need not be valid.
		inProject(t, map[string]string{"musher.yaml": "a: ["})

		const want = "Using the project in .musher. Nothing reads musher.yaml any more: delete it"

		out, _, deployed := testWriter(false, false)

		input, err := resolveDeployInput(out, nil, &deployFlags{}, config.Load())
		if err != nil || input.Project == nil || input.Name != "shop" {
			t.Fatalf("input = %+v, %v", input, err)
		}

		out, _, built := testWriter(false, false)
		if builds, err := resolveBuilds(out, nil, &buildFlags{}, config.Load()); err != nil || len(builds) != 1 || builds[0].component != "shop" {
			t.Errorf("builds = %+v, %v", builds, err)
		}

		out, _, named := testWriter(false, false)
		if name, err := projectDeployment(out); err != nil || name != "shop" {
			t.Errorf("status names %q, %v", name, err)
		}

		contains(t, deployed.String(), want)
		contains(t, built.String(), want)
		contains(t, named.String(), want)
	})

	t.Run("a directory below the project", func(t *testing.T) {
		root := inProject(t, map[string]string{"src/main.go": "package main\n"})
		t.Chdir(filepath.Join(root, "src"))

		builds, err := resolveBuilds(discardWriter(), nil, &buildFlags{}, config.Load())
		if err != nil || len(builds) != 1 || builds[0].input.Root != ".." {
			t.Errorf("builds = %+v, %v, want one from the project's directory", builds, err)
		}
	})

	t.Run("a .musher/ without a config is not a project yet", func(t *testing.T) {
		inProject(t, map[string]string{".musher/config.yaml": ""})

		_, err := resolveDeployInput(discardWriter(), nil, &deployFlags{}, config.Load())
		wantCLIError(t, err, clierrors.ExitInvalidSpec, "incomplete", "musher init")

		_, err = projectDeployment(discardWriter())
		wantCLIError(t, err, clierrors.ExitInvalidSpec, "incomplete")
	})

	t.Run("an image needs no project", func(t *testing.T) {
		inProject(t, nil)

		out, _, stderr := testWriter(false, false)

		input, err := resolveDeployInput(out, []string{"api"}, &deployFlags{image: "ghcr.io/acme/api:v1", port: 80}, config.Load())
		if err != nil || input.Project != nil || input.Name != "api" || !strings.Contains(stderr.String(), "Not using the project") {
			t.Errorf("input = %+v, %v, stderr = %q", input, err, stderr)
		}
	})
}

// TestAMusherYAMLIsRefused checks that no command runs from a musher.yaml, and
// that none takes a project further up in its place: that is another app.
func TestAMusherYAMLIsRefused(t *testing.T) {
	noProject := map[string]string{
		".musher/config.yaml": "", ".musher/blueprint.yaml": "", ".musher/components/shop.yaml": "",
	}

	for name, changes := range map[string]map[string]string{
		"no project":                             noProject,
		"a project further up":                   nil,
		"a project further up that is not valid": {".musher/config.yaml": "a: ["},
		"an unfinished project further up":       {".musher/config.yaml": ""},
		"an unfinished project beside it":        {"services/web/.musher/blueprint.yaml": projectBlueprint},
	} {
		t.Run(name, func(t *testing.T) {
			files := map[string]string{"services/web/musher.yaml": buildSpecFile, "services/web/Dockerfile": "FROM scratch\n"}
			maps.Copy(files, changes)

			nested := filepath.Join(inProject(t, files), "services", "web")

			_, err := resolveBuilds(discardWriter(), []string{"services/web"}, &buildFlags{}, config.Load())
			wantCLIError(t, err, clierrors.ExitUsage, "services/web/musher.yaml is not read any more", "'musher init services/web'")

			t.Chdir(nested)

			want := []string{"musher.yaml is not read any more", "'musher init'"}

			_, err = resolveDeployInput(discardWriter(), nil, &deployFlags{}, config.Load())
			wantCLIError(t, err, clierrors.ExitUsage, want...)

			_, err = resolveBuilds(discardWriter(), nil, &buildFlags{dockerfile: "Dockerfile", repository: "ghcr.io/acme/web"}, config.Load())
			wantCLIError(t, err, clierrors.ExitUsage, want...)

			// status and logs take their name from the same place.
			_, err = projectDeployment(discardWriter())
			wantCLIError(t, err, clierrors.ExitUsage, want...)

			// An image is a complete request.
			input, err := resolveDeployInput(discardWriter(), []string{"web"}, &deployFlags{image: "ghcr.io/acme/web:v1"}, config.Load())
			if err != nil || input.Image != "ghcr.io/acme/web:v1" {
				t.Errorf("--image: input = %+v, %v", input, err)
			}

			engine := (&stubBuilder{}).engine()
			wantCLIError(t, (&tuiBuild{dir: nested, cfg: config.Load(), engine: engine}).BuildDefaults(t.Context()).Err,
				clierrors.ExitUsage, "is not read any more")
			wantCLIError(t, newTestTUIDeploy(t, nested, settledAPI(), engine).DeployDefaults(t.Context()).Err,
				clierrors.ExitUsage, "is not read any more")
		})
	}
}

func TestStatusNameFromAProjectBeingEdited(t *testing.T) {
	inProject(t, map[string]string{".musher/blueprint.yaml": "a: ["})

	if name, err := projectDeployment(discardWriter()); err != nil || name != "shop" {
		t.Errorf("name = %q, %v, want the project's slug", name, err)
	}

	writeTestFile(t, filepath.Join(".musher", "config.yaml"), "a: [")

	_, err := projectDeployment(discardWriter())
	wantCLIError(t, err, clierrors.ExitUsage, "Name the deployment")
}

func TestBuildProject(t *testing.T) {
	inProject(t, nil)

	out, stdout, stderr := testWriter(false, false)
	builder := &stubBuilder{}

	builds, err := resolveBuilds(out, nil, &buildFlags{tag: "v7", dockerfile: "worker.Dockerfile", buildArgs: []string{"MODE=debug"}}, config.Load())
	if err != nil {
		t.Fatal(err)
	}

	if err := executeBuilds(t.Context(), out, builds, builder.engine()); err != nil {
		t.Fatal(err)
	}

	t.Logf("stdout:\n%s\nstderr:\n%s", stdout, stderr)

	if stdout.String() != "ghcr.io/acme/shop:v7@"+testDigest+"\n" || !strings.Contains(stderr.String(), "Building shop, to push to ghcr.io/acme/shop") {
		t.Errorf("stdout = %q, stderr = %q", stdout, stderr)
	}

	if recipe := builder.req.Recipe; recipe.Dockerfile != "worker.Dockerfile" || recipe.Arguments["MODE"] != "debug" {
		t.Errorf("recipe = %+v, want the flags to win", recipe)
	}
}

func TestBuildProjectWithSeveralImages(t *testing.T) {
	inProject(t, map[string]string{
		".musher/config.yaml": twoImagesConfig, ".musher/components/worker.yaml": projectWorkerFile,
		".musher/blueprint.yaml": twoNodesBlueprint,
	})

	out, stdout, _ := testWriter(false, true)
	builder := &stubBuilder{}

	builds, err := resolveBuilds(out, nil, &buildFlags{tag: "v7"}, config.Load())
	if err != nil {
		t.Fatal(err)
	}

	if err = executeBuilds(t.Context(), out, builds, builder.engine()); err != nil {
		t.Fatal(err)
	}

	var names []string

	for line := range strings.Lines(stdout.String()) {
		var payload buildPayload
		if err = json.Unmarshal([]byte(line), &payload); err != nil {
			t.Fatal(err)
		}

		names = append(names, payload.Component+"="+payload.Repository)
	}

	if got := strings.Join(names, " "); got != "shop=ghcr.io/acme/shop worker=ghcr.io/acme/worker" {
		t.Errorf("built %q", got)
	}

	for _, flags := range []*buildFlags{{repository: "ghcr.io/acme/one"}, {dockerfile: "Dockerfile"}, {secrets: []string{"id=A,env=B"}}} {
		_, err = resolveBuilds(discardWriter(), nil, flags, config.Load())
		wantCLIError(t, err, clierrors.ExitUsage)
	}

	// The second build cannot work, so the first is not pushed.
	builds[1].input.Recipe.Secrets = map[string]build.SecretSource{"NOPE": {Env: "MUSHER_TEST_UNSET_SECRET"}}
	builder.req = build.Request{}

	err = executeBuilds(t.Context(), discardWriter(), builds, builder.engine())
	wantCLIError(t, err, clierrors.ExitUsage, "worker: ", "MUSHER_TEST_UNSET_SECRET")

	if builder.req.Recipe.Repository != "" {
		t.Errorf("%s was built first", builder.req.Recipe.Repository)
	}
}

func TestAskRepositories(t *testing.T) {
	unnamed := strings.Replace(twoImagesConfig, "shop: ghcr.io/acme/shop", "", 1)
	if unnamed == twoImagesConfig {
		t.Fatal("the config still names every repository")
	}

	root := inProject(t, map[string]string{
		".musher/config.yaml": strings.Replace(unnamed, "{, ", "{", 1), ".musher/components/worker.yaml": projectWorkerFile,
		".musher/blueprint.yaml": twoNodesBlueprint,
	})

	before := tree(t, root)
	ask := func(prompter initPrompter, fallback string) (map[string]string, string, error) {
		source, err := loadProject(".musher")
		if err != nil {
			t.Fatal(err)
		}

		out, stdout, stderr := testWriter(false, false)
		err = askRepositories(out, prompter, source, fallback)

		if stdout.String() != "" {
			t.Errorf("stdout = %q", stdout)
		}

		return source.Images, stderr.String(), err
	}

	prompter := &fakePrompter{inputs: []string{" ghcr.io/acme/asked "}}

	images, stderr, err := ask(prompter, "")
	if err != nil || images["shop"] != "ghcr.io/acme/asked" || images["worker"] != "ghcr.io/acme/worker" || len(prompter.asked) != 1 {
		t.Errorf("images = %v, %v, asked %v", images, err, prompter.asked)
	}

	contains(t, stderr, "add to spec.images in .musher/config.yaml: shop: ghcr.io/acme/asked")

	// The setting answers it, and so nobody is asked.
	prompter = &fakePrompter{}
	if _, _, err = ask(prompter, "ghcr.io/acme/setting"); err != nil || len(prompter.asked) != 0 {
		t.Errorf("asked %v, %v", prompter.asked, err)
	}

	_, _, err = ask(&fakePrompter{inputs: []string{"ghcr.io/acme/web:v1"}}, "")
	wantCLIError(t, err, clierrors.ExitUsage, "Invalid image repository")

	// Nobody can answer: build and deploy say what is missing.
	if images, _, err = ask(nil, ""); err != nil || images["shop"] != "" {
		t.Errorf("images = %v, %v", images, err)
	}

	_, err = resolveBuilds(discardWriter(), nil, &buildFlags{}, config.Load())
	wantCLIError(t, err, clierrors.ExitUsage, "no image repository to push shop to", "--repository")

	if !maps.Equal(tree(t, root), before) {
		t.Error("an answer was written to the project")
	}
}

func TestBuildProjectWithNothingToBuild(t *testing.T) {
	inProject(t, map[string]string{
		".musher/components/shop.yaml": strings.Replace(projectComponentFile,
			"build: {dockerfile: Dockerfile, arguments: {MODE: release}}", "source: {image: 'ghcr.io/acme/shop:v1'}", 1),
	})

	_, err := resolveBuilds(discardWriter(), nil, &buildFlags{}, config.Load())
	wantCLIError(t, err, clierrors.ExitUsage, "nothing to build")

	builds, err := resolveBuilds(discardWriter(), nil, &buildFlags{dockerfile: "Dockerfile", repository: "ghcr.io/acme/x"}, config.Load())
	if err != nil || len(builds) != 1 || builds[0].component != "" {
		t.Errorf("one-off build = %+v, %v", builds, err)
	}
}

func TestAConfigOnlyProjectPointsToInit(t *testing.T) {
	inProject(t, map[string]string{
		".musher/config.yaml": handConfig, ".musher/blueprint.yaml": "", ".musher/components/shop.yaml": "",
	})

	_, err := resolveBuilds(discardWriter(), nil, &buildFlags{}, config.Load())
	wantCLIError(t, err, clierrors.ExitUsage, "nothing to build", "'musher init'")

	_, err = resolveDeployInput(discardWriter(), nil, &deployFlags{}, config.Load())
	wantCLIError(t, err, clierrors.ExitUsage, "nothing to deploy", "'musher init'")

	if notice := (&tuiBuild{dir: ".", cfg: config.Load()}).BuildDefaults(t.Context()).Notice; !strings.Contains(notice, "only its config.yaml") {
		t.Errorf("the Build screen says %q", notice)
	}

	// A one-off build needs no document.
	builds, err := resolveBuilds(discardWriter(), nil, &buildFlags{dockerfile: "Dockerfile", repository: "ghcr.io/acme/x"}, config.Load())
	if err != nil || len(builds) != 1 {
		t.Errorf("one-off build = %+v, %v", builds, err)
	}
}

// TestMalformedValuesAreNotRepeated keeps a value out of an error: what looks
// malformed is often a secret passed without its name.
func TestMalformedValuesAreNotRepeated(t *testing.T) {
	t.Parallel()

	const secret = "s3cr3t"

	_, envErr := collectEnv(&deployFlags{envPairs: []string{secret}})
	_, argErr := parseBuildArgs([]string{secret})
	_, secretErr := parseBuildSecrets([]string{secret})

	for _, err := range []error{envErr, argErr, secretErr} {
		if err == nil || strings.Contains(err.Error(), secret) {
			t.Errorf("error = %v", err)
		}
	}
}

func TestTUIProject(t *testing.T) {
	root := inProject(t, map[string]string{"musher.yaml": buildSpecFile})

	api := &keepingAPI{stubAPI: settledAPI()}
	builder := &stubBuilder{}

	builds := &tuiBuild{dir: root, cfg: config.Load(), engine: builder.engine()}

	defaults := builds.BuildDefaults(t.Context())
	if defaults.Path != ".musher/components/shop.yaml" || defaults.Recipe != "Dockerfile Dockerfile" ||
		defaults.Repository != "ghcr.io/acme/shop" || defaults.Warning == "" || defaults.Err != nil {
		t.Errorf("build defaults = %+v", defaults)
	}

	result, err := builds.Build(t.Context(), tui.BuildRequest{Repository: "ghcr.io/acme/typed"}, nil)
	if err != nil || result.Repository != "ghcr.io/acme/typed" || builder.req.Root != root {
		t.Errorf("Build() = %+v, %v from %q", result, err, builder.req.Root)
	}

	svc := newTestTUIDeploy(t, root, api, builder.engine())

	form := svc.DeployDefaults(t.Context())
	if !form.Project || form.Path != ".musher" || form.Name != "shop" || form.Recipe != "Dockerfile Dockerfile" || form.Err != nil {
		t.Errorf("deploy defaults = %+v", form)
	}

	_, err = svc.Deploy(t.Context(), &tui.DeployRequest{Name: "shop"}, &recordingReporter{})
	wantCLIError(t, err, clierrors.ExitUsage, "apiKey")

	writeTestFile(t, filepath.Join(".musher", "blueprint.yaml"),
		strings.Replace(projectBlueprint, "apiKey: {ui: {label: API key}}", "apiKey: {generator: {}}", 1))

	if form = svc.DeployDefaults(t.Context()); form.Err != nil {
		t.Fatal(form.Err)
	}

	outcome, err := svc.Deploy(t.Context(), &tui.DeployRequest{Name: "shop"}, &recordingReporter{})
	if err != nil || outcome == nil || !strings.HasPrefix(outcome.BuiltRef, "ghcr.io/acme/shop:") {
		t.Errorf("Deploy() = %+v, %v", outcome, err)
	}

	writeTestFile(t, filepath.Join(".musher", "components", "worker.yaml"), projectWorkerFile)
	writeTestFile(t, filepath.Join(".musher", "config.yaml"), twoImagesConfig)
	writeTestFile(t, filepath.Join(".musher", "blueprint.yaml"), twoNodesBlueprint)

	if defaults = builds.BuildDefaults(t.Context()); defaults.Recipe != "" || !strings.Contains(defaults.Notice, "builds 2 images") {
		t.Errorf("build defaults = %+v", defaults)
	}

	writeTestFile(t, filepath.Join(".musher", "components", "worker.yaml"), "a: [")

	wantCLIError(t, builds.BuildDefaults(t.Context()).Err, clierrors.ExitInvalidSpec, "worker.yaml", "musher validate")
	wantCLIError(t, svc.DeployDefaults(t.Context()).Err, clierrors.ExitInvalidSpec, "worker.yaml")
}

// TestDeploymentFlagDefaultsToTheProject checks --deployment, which a command for
// something inside a deployment takes.
func TestDeploymentFlagDefaultsToTheProject(t *testing.T) {
	type widget struct{ Name string }

	owner := ""
	command := func() *cobra.Command {
		return newGetCmd(&getSpec[widget]{
			Use: "get <name>", Local: true, OfDeployment: true,
			Fetch: func(_ context.Context, c *call) (widget, error) {
				owner = c.Deployment

				return widget{Name: c.Name}, nil
			},
			Text: func(*output.Writer, widget) {},
		})
	}

	inProject(t, map[string]string{})

	if _, _, err := execute(t, command(), false, "data"); err != nil || owner != "shop" {
		t.Errorf("deployment = %q, %v, want the project's", owner, err)
	}

	if _, _, err := execute(t, command(), false, "data", "--deployment", "api"); err != nil || owner != "api" {
		t.Errorf("deployment = %q, %v, want the flag's", owner, err)
	}

	t.Chdir(t.TempDir())

	_, _, err := execute(t, command(), false, "data")
	exitError(t, err, clierrors.ExitUsage)
}
