package project

import (
	"context"
	"encoding/json"
	"maps"
	"path/filepath"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/build/core"
	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	"github.com/musher-dev/musher-cli/internal/cli/source"
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/config"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/testutil/projecttest"
	"github.com/musher-dev/musher-cli/internal/workflow"
)

// keepingAPI remembers what a first deploy published, so that a second one
// finds it.
type keepingAPI struct {
	*projecttest.Platform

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

	return k.Platform.CreateComponent(ctx, orgID, slug, doc) //nolint:wrapcheck // a test's own fake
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
	version := projecttest.ComponentVersion(client.VersionStatusPublished)
	version.Document = k.component

	return version, nil
}

func (k *keepingAPI) CreateBlueprint(ctx context.Context, orgID, slug string, doc any) (*client.BlueprintVersion, error) {
	if err := k.keep(&k.blueprint, slug, doc); err != nil {
		return nil, err
	}

	return k.Platform.CreateBlueprint(ctx, orgID, slug, doc) //nolint:wrapcheck // a test's own fake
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
	version := projecttest.BlueprintVersion(client.VersionStatusPublished)
	version.Document = k.blueprint

	return version, nil
}

func (k *keepingAPI) DeployBlueprint(
	ctx context.Context, orgID string, input client.DeployBlueprintInput,
) (*client.Deployment, error) {
	k.writes++
	k.deployed = input
	k.Existing = &client.Deployment{
		Metadata: client.DeploymentMetadata{ID: "dep-1", Name: input.Name},
		Spec:     client.DeploymentSpec{BlueprintID: "bp-1", BlueprintVersion: 1},
	}

	return k.Platform.DeployBlueprint(ctx, orgID, input) //nolint:wrapcheck // a test's own fake
}

func deployProjectHere(t *testing.T, api workflow.DeployAPI, flags *deployFlags, asJSON bool) (stdout, stderr string, err error) {
	t.Helper()

	out, stdoutBuf, stderrBuf := clitest.Writer(false, asJSON)

	input, err := resolveDeployInput(out, nil, flags, config.Load())
	if err != nil {
		return stdoutBuf.String(), stderrBuf.String(), err
	}

	opts := watchOptions()
	opts.Build = &workflow.DeployBuild{Engine: (&projecttest.Builder{}).Engine(), Tag: "v7"}

	err = executeDeploy(t.Context(), out, api, input, opts)

	return stdoutBuf.String(), stderrBuf.String(), err
}

func TestDeployProjectTwice(t *testing.T) {
	projecttest.InShop(t, nil)

	const secret = "k-s3cr3t"

	api := &keepingAPI{Platform: projecttest.Settled()}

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
	broken := map[string]string{".musher/components/shop.yaml": strings.Replace(projecttest.Component, "SERVICE", "SERVER", 1)}

	t.Run("an invalid document", func(t *testing.T) {
		projecttest.InShop(t, broken)

		api := &keepingAPI{Platform: projecttest.Settled()}

		stdout, stderr, err := deployProjectHere(t, api, &deployFlags{}, false)
		clitest.WantCLIError(t, err, clierrors.ExitInvalidSpec, "2 of 3 documents are invalid", "musher validate")

		// The line is the one validate writes.
		if stdout != "" || !strings.Contains(stderr, ".musher/components/shop.yaml:5:3: error: ") || api.writes != 0 {
			t.Errorf("stdout = %q, stderr = %q, %d writes", stdout, stderr, api.writes)
		}

		_, err = resolveBuilds(clitest.DiscardWriter(), nil, &buildFlags{}, config.Load())
		clitest.WantCLIError(t, err, clierrors.ExitInvalidSpec)
	})

	t.Run("a parameter without a value", func(t *testing.T) {
		projecttest.InShop(t, nil)

		api := &keepingAPI{Platform: projecttest.Settled()}

		_, stderr, err := deployProjectHere(t, api, &deployFlags{}, false)
		clitest.WantCLIError(t, err, clierrors.ExitUsage, "apiKey", "--env")

		if strings.Contains(stderr, "Building") || api.writes != 0 {
			t.Errorf("stderr = %q, %d writes, want neither a build nor a write", stderr, api.writes)
		}
	})

	t.Run("no blueprint", func(t *testing.T) {
		projecttest.InShop(t, map[string]string{".musher/blueprint.yaml": ""})

		_, _, err := deployProjectHere(t, projecttest.Settled(), &deployFlags{}, false)
		clitest.WantCLIError(t, err, clierrors.ExitUsage, "no blueprint.yaml")
	})

	t.Run("a deploy that does not build", func(t *testing.T) {
		projecttest.InShop(t, nil)

		out := clitest.DiscardWriter()

		input, err := resolveDeployInput(out, nil, &deployFlags{noBuild: true, envPairs: []string{"API_KEY=k"}}, config.Load())
		if err != nil {
			t.Fatal(err)
		}

		clitest.WantCLIError(t, executeDeploy(t.Context(), out, projecttest.Settled(), input, watchOptions()), clierrors.ExitUsage, "does not build")
	})

	for name, flags := range map[string]*deployFlags{"--port": {port: 80}, "--kind": {kind: "JOB"}} {
		t.Run(name, func(t *testing.T) {
			projecttest.InShop(t, nil)

			_, err := resolveDeployInput(clitest.DiscardWriter(), nil, flags, config.Load())
			clitest.WantCLIError(t, err, clierrors.ExitUsage, name)
		})
	}
}

func TestSourcePrecedence(t *testing.T) {
	t.Run("a musher.yaml beside a project is passed over, with a warning", func(t *testing.T) {
		// Nothing reads it, so it need not be valid.
		projecttest.InShop(t, map[string]string{"musher.yaml": "a: ["})

		const want = "Using the project in .musher. Nothing reads musher.yaml any more: delete it"

		out, _, deployed := clitest.Writer(false, false)

		input, err := resolveDeployInput(out, nil, &deployFlags{}, config.Load())
		if err != nil || input.Project == nil || input.Name != "shop" {
			t.Fatalf("input = %+v, %v", input, err)
		}

		out, _, built := clitest.Writer(false, false)
		if builds, err := resolveBuilds(out, nil, &buildFlags{}, config.Load()); err != nil || len(builds) != 1 || builds[0].component != "shop" {
			t.Errorf("builds = %+v, %v", builds, err)
		}

		out, _, named := clitest.Writer(false, false)
		if name, err := source.ProjectDeployment(out); err != nil || name != "shop" {
			t.Errorf("status names %q, %v", name, err)
		}

		clitest.WantAll(t, deployed.String(), want)
		clitest.WantAll(t, built.String(), want)
		clitest.WantAll(t, named.String(), want)
	})

	t.Run("a directory below the project", func(t *testing.T) {
		root := projecttest.InShop(t, map[string]string{"src/main.go": "package main\n"})
		t.Chdir(filepath.Join(root, "src"))

		builds, err := resolveBuilds(clitest.DiscardWriter(), nil, &buildFlags{}, config.Load())
		if err != nil || len(builds) != 1 || builds[0].input.Root != ".." {
			t.Errorf("builds = %+v, %v, want one from the project's directory", builds, err)
		}
	})

	t.Run("a .musher/ without a config is not a project yet", func(t *testing.T) {
		projecttest.InShop(t, map[string]string{".musher/config.yaml": ""})

		_, err := resolveDeployInput(clitest.DiscardWriter(), nil, &deployFlags{}, config.Load())
		clitest.WantCLIError(t, err, clierrors.ExitInvalidSpec, "incomplete", "musher init")

		_, err = source.ProjectDeployment(clitest.DiscardWriter())
		clitest.WantCLIError(t, err, clierrors.ExitInvalidSpec, "incomplete")
	})

	t.Run("an image needs no project", func(t *testing.T) {
		projecttest.InShop(t, nil)

		out, _, stderr := clitest.Writer(false, false)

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
		"an unfinished project beside it":        {"services/web/.musher/blueprint.yaml": projecttest.Blueprint},
	} {
		t.Run(name, func(t *testing.T) {
			files := map[string]string{"services/web/musher.yaml": projecttest.RetiredFile, "services/web/Dockerfile": "FROM scratch\n"}
			maps.Copy(files, changes)

			nested := filepath.Join(projecttest.InShop(t, files), "services", "web")

			_, err := resolveBuilds(clitest.DiscardWriter(), []string{"services/web"}, &buildFlags{}, config.Load())
			clitest.WantCLIError(t, err, clierrors.ExitUsage, "services/web/musher.yaml is not read any more", "'musher init services/web'")

			t.Chdir(nested)

			want := []string{"musher.yaml is not read any more", "'musher init'"}

			_, err = resolveDeployInput(clitest.DiscardWriter(), nil, &deployFlags{}, config.Load())
			clitest.WantCLIError(t, err, clierrors.ExitUsage, want...)

			_, err = resolveBuilds(clitest.DiscardWriter(), nil, &buildFlags{dockerfile: "Dockerfile", repository: "ghcr.io/acme/web"}, config.Load())
			clitest.WantCLIError(t, err, clierrors.ExitUsage, want...)

			// status and logs take their name from the same place.
			_, err = source.ProjectDeployment(clitest.DiscardWriter())
			clitest.WantCLIError(t, err, clierrors.ExitUsage, want...)

			// An image is a complete request.
			input, err := resolveDeployInput(clitest.DiscardWriter(), []string{"web"}, &deployFlags{image: "ghcr.io/acme/web:v1"}, config.Load())
			if err != nil || input.Image != "ghcr.io/acme/web:v1" {
				t.Errorf("--image: input = %+v, %v", input, err)
			}
		})
	}
}

func TestBuildProject(t *testing.T) {
	projecttest.InShop(t, nil)

	out, stdout, stderr := clitest.Writer(false, false)
	builder := &projecttest.Builder{}

	builds, err := resolveBuilds(out, nil, &buildFlags{tag: "v7", dockerfile: "worker.Dockerfile", buildArgs: []string{"MODE=debug"}}, config.Load())
	if err != nil {
		t.Fatal(err)
	}

	if err := executeBuilds(t.Context(), out, builds, builder.Engine()); err != nil {
		t.Fatal(err)
	}

	t.Logf("stdout:\n%s\nstderr:\n%s", stdout, stderr)

	if stdout.String() != "ghcr.io/acme/shop:v7@"+projecttest.Digest+"\n" || !strings.Contains(stderr.String(), "Building shop, to push to ghcr.io/acme/shop") {
		t.Errorf("stdout = %q, stderr = %q", stdout, stderr)
	}

	if recipe := builder.Request.Recipe; recipe.Dockerfile != "worker.Dockerfile" || recipe.Arguments["MODE"] != "debug" {
		t.Errorf("recipe = %+v, want the flags to win", recipe)
	}
}

func TestBuildProjectWithSeveralImages(t *testing.T) {
	projecttest.InShop(t, map[string]string{
		".musher/config.yaml": projecttest.TwoImagesConfig, ".musher/components/worker.yaml": projecttest.Worker,
		".musher/blueprint.yaml": projecttest.TwoNodesBlueprint,
	})

	out, stdout, _ := clitest.Writer(false, true)
	builder := &projecttest.Builder{}

	builds, err := resolveBuilds(out, nil, &buildFlags{tag: "v7"}, config.Load())
	if err != nil {
		t.Fatal(err)
	}

	if err = executeBuilds(t.Context(), out, builds, builder.Engine()); err != nil {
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
		_, err = resolveBuilds(clitest.DiscardWriter(), nil, flags, config.Load())
		clitest.WantCLIError(t, err, clierrors.ExitUsage)
	}

	// The second build cannot work, so the first is not pushed.
	builds[1].input.Recipe.Secrets = map[string]core.SecretSource{"NOPE": {Env: "MUSHER_TEST_UNSET_SECRET"}}
	builder.Request = core.Request{}

	err = executeBuilds(t.Context(), clitest.DiscardWriter(), builds, builder.Engine())
	clitest.WantCLIError(t, err, clierrors.ExitUsage, "worker: ", "MUSHER_TEST_UNSET_SECRET")

	if builder.Request.Recipe.Repository != "" {
		t.Errorf("%s was built first", builder.Request.Recipe.Repository)
	}
}

func TestAskRepositories(t *testing.T) {
	unnamed := strings.Replace(projecttest.TwoImagesConfig, "shop: ghcr.io/acme/shop", "", 1)
	if unnamed == projecttest.TwoImagesConfig {
		t.Fatal("the config still names every repository")
	}

	root := projecttest.InShop(t, map[string]string{
		".musher/config.yaml": strings.Replace(unnamed, "{, ", "{", 1), ".musher/components/worker.yaml": projecttest.Worker,
		".musher/blueprint.yaml": projecttest.TwoNodesBlueprint,
	})

	before := projecttest.Tree(t, root)
	ask := func(prompter initPrompter, fallback string) (map[string]string, string, error) {
		loaded, err := source.LoadProject(".musher")
		if err != nil {
			t.Fatal(err)
		}

		out, stdout, stderr := clitest.Writer(false, false)
		err = askRepositories(out, prompter, loaded, fallback)

		if stdout.String() != "" {
			t.Errorf("stdout = %q", stdout)
		}

		return loaded.Images, stderr.String(), err
	}

	prompter := &fakePrompter{inputs: []string{" ghcr.io/acme/asked "}}

	images, stderr, err := ask(prompter, "")
	if err != nil || images["shop"] != "ghcr.io/acme/asked" || images["worker"] != "ghcr.io/acme/worker" || len(prompter.asked) != 1 {
		t.Errorf("images = %v, %v, asked %v", images, err, prompter.asked)
	}

	clitest.WantAll(t, stderr, "add to spec.images in .musher/config.yaml: shop: ghcr.io/acme/asked")

	// The setting answers it, and so nobody is asked.
	prompter = &fakePrompter{}
	if _, _, err = ask(prompter, "ghcr.io/acme/setting"); err != nil || len(prompter.asked) != 0 {
		t.Errorf("asked %v, %v", prompter.asked, err)
	}

	_, _, err = ask(&fakePrompter{inputs: []string{"ghcr.io/acme/web:v1"}}, "")
	clitest.WantCLIError(t, err, clierrors.ExitUsage, "Invalid image repository")

	// Nobody can answer: build and deploy say what is missing.
	if images, _, err = ask(nil, ""); err != nil || images["shop"] != "" {
		t.Errorf("images = %v, %v", images, err)
	}

	_, err = resolveBuilds(clitest.DiscardWriter(), nil, &buildFlags{}, config.Load())
	clitest.WantCLIError(t, err, clierrors.ExitUsage, "no image repository to push shop to", "--repository")

	if !maps.Equal(projecttest.Tree(t, root), before) {
		t.Error("an answer was written to the project")
	}
}

func TestBuildProjectWithNothingToBuild(t *testing.T) {
	projecttest.InShop(t, map[string]string{
		".musher/components/shop.yaml": strings.Replace(projecttest.Component,
			"build: {dockerfile: Dockerfile, arguments: {MODE: release}}", "source: {image: 'ghcr.io/acme/shop:v1'}", 1),
	})

	_, err := resolveBuilds(clitest.DiscardWriter(), nil, &buildFlags{}, config.Load())
	clitest.WantCLIError(t, err, clierrors.ExitUsage, "nothing to build")

	builds, err := resolveBuilds(clitest.DiscardWriter(), nil, &buildFlags{dockerfile: "Dockerfile", repository: "ghcr.io/acme/x"}, config.Load())
	if err != nil || len(builds) != 1 || builds[0].component != "" {
		t.Errorf("one-off build = %+v, %v", builds, err)
	}
}

func TestAConfigOnlyProjectPointsToInit(t *testing.T) {
	projecttest.InShop(t, map[string]string{
		".musher/config.yaml": handConfig, ".musher/blueprint.yaml": "", ".musher/components/shop.yaml": "",
	})

	_, err := resolveBuilds(clitest.DiscardWriter(), nil, &buildFlags{}, config.Load())
	clitest.WantCLIError(t, err, clierrors.ExitUsage, "nothing to build", "'musher init'")

	_, err = resolveDeployInput(clitest.DiscardWriter(), nil, &deployFlags{}, config.Load())
	clitest.WantCLIError(t, err, clierrors.ExitUsage, "nothing to deploy", "'musher init'")

	// A one-off build needs no document.
	builds, err := resolveBuilds(clitest.DiscardWriter(), nil, &buildFlags{dockerfile: "Dockerfile", repository: "ghcr.io/acme/x"}, config.Load())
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
