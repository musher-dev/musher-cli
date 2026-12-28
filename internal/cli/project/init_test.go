package project

import (
	"context"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/build/detect"
	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	"github.com/musher-dev/musher-cli/internal/cli/source"
	settings "github.com/musher-dev/musher-cli/internal/config"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/project"
	"github.com/musher-dev/musher-cli/internal/testutil"
	"github.com/musher-dev/musher-cli/internal/testutil/projecttest"
)

// fakePrompter answers init's questions from a script.
type fakePrompter struct {
	selectIndex int
	inputs      []string
	asked       []string
}

func (f *fakePrompter) Select(message string, _ []string) (int, error) {
	f.asked = append(f.asked, message)

	return f.selectIndex, nil
}

func (f *fakePrompter) Input(message, defaultValue string) (string, error) {
	f.asked = append(f.asked, message)

	if len(f.inputs) == 0 {
		return defaultValue, nil
	}

	answer := f.inputs[0]
	f.inputs = f.inputs[1:]

	return answer, nil
}

// initialized runs init with no terminal and checks what every run promises:
// the project it leaves passes validate, each new file names its schema, and a
// second run finds everything and changes nothing.
func initialized(t *testing.T, dir string, flags *initFlags) (stdout, stderr string) {
	t.Helper()

	before := projecttest.Tree(t, dir)
	out, answer, story := clitest.Writer(false, false)

	if err := executeInit(t.Context(), out, dir, flags, &initDeps{pin: projecttest.NoPin}); err != nil {
		t.Fatalf("executeInit() error = %v\n%s", err, story)
	}

	after := projecttest.Tree(t, dir)

	// What is left for the author to add is told, and nothing is wrong.
	written, report, err := project.Load(filepath.Join(dir, project.Directory))
	if err != nil || written == nil {
		t.Fatalf("load = %+v, %v", report, err)
	}

	for i := range written.Unfinished {
		clitest.WantAll(t, story.String(), source.Problem(&written.Unfinished[i]))
	}

	for name, content := range after {
		if _, existed := before[name]; !existed && !strings.HasPrefix(content, "# yaml-language-server: $schema=https://specifications.musher.dev/") {
			t.Errorf("%s does not name its schema:\n%s", name, content)
		}
	}

	again := *flags
	again.force = false

	second, secondAnswer, _ := clitest.Writer(false, false)
	if err := executeInit(t.Context(), second, dir, &again, &initDeps{pin: projecttest.NoPin}); err != nil {
		t.Fatalf("a second run: %v", err)
	}

	for line := range strings.Lines(secondAnswer.String()) {
		if !strings.HasPrefix(line, "found ") {
			t.Errorf("a second run says %q", line)
		}
	}

	if !maps.Equal(projecttest.Tree(t, dir), after) {
		t.Error("a second run changed files")
	}

	return answer.String(), story.String()
}

// added lists the files a run added.
func added(before, after map[string]string) []string {
	var names []string

	for name := range after {
		if _, existed := before[name]; !existed {
			names = append(names, name)
		}
	}

	slices.Sort(names)

	return names
}

func wantUsage(t *testing.T, err error, parts ...string) {
	t.Helper()

	var cliErr *clierrors.CLIError
	if !clierrors.As(err, &cliErr) || cliErr.Code != clierrors.ExitUsage {
		t.Fatalf("error = %v, want a usage error", err)
	}

	for _, part := range parts {
		if !strings.Contains(cliErr.Message+"\n"+cliErr.Hint, part) {
			t.Errorf("error = %q (%q), want %q", cliErr.Message, cliErr.Hint, part)
		}
	}
}

func TestInitDockerfile(t *testing.T) {
	t.Parallel()

	dir := projecttest.Dir(t, "Web_Front", "Dockerfile")
	stdout, stderr := initialized(t, dir, &initFlags{})

	want := "created  " + filepath.ToSlash(dir) + "/.musher/blueprint.yaml\n" +
		"created  " + filepath.ToSlash(dir) + "/.musher/components/web-front.yaml\n" +
		"created  " + filepath.ToSlash(dir) + "/.musher/config.yaml\n"
	if stdout != want {
		t.Errorf("stdout = %q\nwant %q", stdout, want)
	}

	clitest.WantAll(t, stderr, "Named the project web-front, from the directory Web_Front", "Recipe: Dockerfile Dockerfile",
		"No image repository yet")

	files := projecttest.Tree(t, dir)
	clitest.WantAll(t, files[".musher/components/web-front.yaml"], "dockerfile: Dockerfile", "targetPort: 8080", "readiness:")
	clitest.WantAll(t, files[".musher/blueprint.yaml"], "slug: web-front", "http: PUBLIC")
	clitest.WantAll(t, files[".musher/config.yaml"], "slug: web-front", "spec: {}")
}

// TestInitEmptyFolder starts a project before there is an app: the first run
// marks the directory, and the next one adds the app once it is there.
func TestInitEmptyFolder(t *testing.T) {
	t.Parallel()

	dir := projecttest.Dir(t, "web")
	before := projecttest.Tree(t, dir)
	stdout, stderr := initialized(t, dir, &initFlags{})

	if names := added(before, projecttest.Tree(t, dir)); !slices.Equal(names, []string{".musher/config.yaml"}) {
		t.Errorf("added %v, want only the config", names)
	}

	if want := "created  " + filepath.ToSlash(dir) + "/.musher/config.yaml\n"; stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}

	clitest.WantAll(t, stderr, "Nothing here to build yet", "'musher init' again", "--dockerfile", "--buildpacks")

	for _, unwanted := range []string{"Next:", "No image repository", "Recipe:", "pin"} {
		if strings.Contains(stderr, unwanted) {
			t.Errorf("stderr says %q:\n%s", unwanted, stderr)
		}
	}

	config := projecttest.Tree(t, dir)[".musher/config.yaml"]

	testutil.WriteTree(t, dir, map[string]string{"Dockerfile": "FROM scratch\n"})
	before = projecttest.Tree(t, dir)
	_, stderr = initialized(t, dir, &initFlags{})

	want := []string{".musher/blueprint.yaml", ".musher/components/web.yaml"}
	if names := added(before, projecttest.Tree(t, dir)); !slices.Equal(names, want) || projecttest.Tree(t, dir)[".musher/config.yaml"] != config {
		t.Errorf("the run after a Dockerfile added %v, want %v beside the same config", names, want)
	}

	clitest.WantAll(t, stderr, "Next: 'musher build'")
}

// TestInitDescribesAnAppThatIsNotThereYet has a flag say what the directory
// does not.
func TestInitDescribesAnAppThatIsNotThereYet(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		flags initFlags
		deps  initDeps
	}{
		"--buildpacks":   {initFlags{noPin: true}, initDeps{buildpacksSet: true}},
		"--kind SERVICE": {initFlags{noPin: true, kind: "SERVICE"}, initDeps{kindSet: true}},
		"--port":         {initFlags{noPin: true, port: 3000}, initDeps{}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			dir := projecttest.Dir(t, "web")
			out, _, _ := clitest.Writer(false, false)

			if err := executeInit(t.Context(), out, dir, &test.flags, &test.deps); err != nil {
				t.Fatal(err)
			}

			clitest.WantAll(t, projecttest.Tree(t, dir)[".musher/components/web.yaml"], "builderImage: "+detect.DefaultBuilder)
		})
	}

	dir := projecttest.Dir(t, "web")
	out, _, _ := clitest.Writer(false, false)
	wantUsage(t, executeInit(t.Context(), out, dir, &initFlags{repository: "ghcr.io/acme/web"}, &initDeps{pin: projecttest.NoPin}),
		"nothing here to build yet", "--buildpacks")

	if files := projecttest.Tree(t, dir); len(files) != 1 {
		t.Errorf("a refusal wrote %v", files)
	}
}

func TestInitWritesTheRepositoryAndTheShape(t *testing.T) {
	t.Parallel()

	dir := projecttest.Dir(t, "queue", "Dockerfile")
	initialized(t, dir, &initFlags{repository: "ghcr.io/acme/queue", kind: "worker", name: "jobs", dockerfile: "./Dockerfile"})

	files := projecttest.Tree(t, dir)
	clitest.WantAll(t, files[".musher/config.yaml"], "jobs: ghcr.io/acme/queue")
	clitest.WantAll(t, files[".musher/components/jobs.yaml"], "type: WORKER", "dockerfile: Dockerfile")

	if strings.Contains(files[".musher/blueprint.yaml"], "PUBLIC") || strings.Contains(files[".musher/components/jobs.yaml"], "endpoints") {
		t.Errorf("a worker serves nothing unless it is asked for:\n%v", files)
	}
}

func TestInitNeverWritesTheRepositoryOfASetting(t *testing.T) {
	t.Parallel()

	dir := projecttest.Dir(t, "web", "Dockerfile")
	out, _, stderr := clitest.Writer(false, false)

	if err := executeInit(t.Context(), out, dir, &initFlags{}, &initDeps{pin: projecttest.NoPin, defaultRepository: "ghcr.io/me/all"}); err != nil {
		t.Fatal(err)
	}

	if config := projecttest.Tree(t, dir)[".musher/config.yaml"]; strings.Contains(config, "ghcr.io/me/all") {
		t.Errorf("a setting of this user is in a shared file:\n%s", config)
	}

	clitest.WantAll(t, stderr.String(), "ghcr.io/me/all, from your build.repository setting")
}

func TestInitSeveralDockerfilesNeedsAChoice(t *testing.T) {
	t.Parallel()

	dir := projecttest.Dir(t, "api", "Dockerfile", "docker/worker.Dockerfile")
	out, _, _ := clitest.Writer(false, false)

	wantUsage(t, executeInit(t.Context(), out, dir, &initFlags{}, &initDeps{pin: projecttest.NoPin}), "--dockerfile")

	if _, err := os.Stat(filepath.Join(dir, ".musher")); err == nil {
		t.Error("something was written despite the error")
	}

	// With a terminal, the choice is asked for.
	prompter := &fakePrompter{selectIndex: 1, inputs: []string{"3000"}}
	if err := executeInit(t.Context(), out, dir, &initFlags{}, &initDeps{pin: projecttest.NoPin, prompter: prompter}); err != nil {
		t.Fatal(err)
	}

	clitest.WantAll(t, projecttest.Tree(t, dir)[".musher/components/api.yaml"], "dockerfile: docker/worker.Dockerfile", "targetPort: 3000")

	// A flag answers it without one.
	other := projecttest.Dir(t, "api", "Dockerfile", "docker/worker.Dockerfile")
	initialized(t, other, &initFlags{dockerfile: "docker/worker.Dockerfile"})
}

func TestInitPinsTheBuilder(t *testing.T) {
	t.Parallel()

	dir := projecttest.Dir(t, "web", "package.json")
	out, _, stderr := clitest.Writer(false, false)
	pin := func(_ context.Context, ref string) (string, error) { return ref + "@" + projecttest.Digest, nil }

	if err := executeInit(t.Context(), out, dir, &initFlags{}, &initDeps{pin: pin}); err != nil {
		t.Fatal(err)
	}

	clitest.WantAll(t, projecttest.Tree(t, dir)[".musher/components/web.yaml"], detect.DefaultBuilder+"@"+projecttest.Digest)
	clitest.WantAll(t, stderr.String(), "detected node")

	// Offline, the tag is written and the user is told.
	offline := projecttest.Dir(t, "web", "package.json")
	if err := executeInit(t.Context(), out, offline, &initFlags{}, &initDeps{pin: projecttest.NoPin}); err != nil {
		t.Fatal(err)
	}

	clitest.WantAll(t, projecttest.Tree(t, offline)[".musher/components/web.yaml"], "builderImage: "+detect.DefaultBuilder+"\n")
	clitest.WantAll(t, stderr.String(), "Could not pin")
}

// TestInitSizesTheApp is the compute profile of a new app: with one, the project
// that init leaves is finished, so validate finds nothing in it.
func TestInitSizesTheApp(t *testing.T) {
	t.Parallel()

	size := func(context.Context) (string, error) { return "general.standard.small", nil }
	external := "specVersion: v2\nkind: COMPONENT\nmetadata: {revision: 1, description: A service elsewhere.}\n" +
		"spec: {type: EXTERNAL, contract: {inputs: {url: {description: Where it is., schema: {type: string}, presentationHint: ENDPOINT_URL}}}}\n"

	for name, tt := range map[string]struct {
		files map[string]string
		asks  bool
		holds string
	}{
		"a new app":                     {map[string]string{"Dockerfile": "FROM scratch\n"}, true, "profile: general.standard.small"},
		"a component with no blueprint": {map[string]string{".musher/components/web.yaml": handComponent}, true, "profile: general.standard.small"},
		"a component that runs nothing": {map[string]string{".musher/components/web.yaml": external}, false, ""},
		"a musher.yaml with no size":    {map[string]string{"musher.yaml": sizedApp("")}, true, "profile: general.standard.small"},
		"a musher.yaml with a size":     {map[string]string{"musher.yaml": sizedApp("size: general.economy.nano, ")}, false, "profile: general.economy.nano"},
		"a blueprint that is there":     {map[string]string{".musher/blueprint.yaml": handBlueprint, ".musher/components/api.yaml": handComponent}, false, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			dir := projecttest.Dir(t, "web")
			testutil.WriteTree(t, dir, tt.files)

			asked := false
			out, _, stderr := clitest.Writer(false, false)
			deps := &initDeps{pin: projecttest.NoPin, size: func(ctx context.Context) (string, error) {
				asked = true

				return size(ctx)
			}}

			if err := executeInit(t.Context(), out, dir, &initFlags{}, deps); err != nil {
				t.Fatalf("executeInit() error = %v\n%s", err, stderr)
			}

			blueprint := projecttest.Tree(t, dir)[".musher/blueprint.yaml"]
			if asked != tt.asks || !strings.Contains(blueprint, tt.holds) || (tt.holds == "" && strings.Contains(blueprint, "profile:")) {
				t.Errorf("asked = %v, want %v, and %q in\n%s", asked, tt.asks, tt.holds, blueprint)
			}

			if tt.asks {
				clitest.WantAll(t, stderr.String(), "Compute: general.standard.small")

				if report, err := project.Validate(dir); err != nil || report.Status == project.StatusInvalid {
					t.Errorf("validate = %+v, %v", report, err)
				}
			}
		})
	}
}

// TestInitOffline leaves the compute profile out, and says so.
func TestInitOffline(t *testing.T) {
	t.Parallel()

	dir := projecttest.Dir(t, "web", "Dockerfile")
	out, _, stderr := clitest.Writer(false, false)
	offline := func(context.Context) (string, error) { return "", clierrors.Errorf("no route to host") }

	if err := executeInit(t.Context(), out, dir, &initFlags{}, &initDeps{pin: projecttest.NoPin, size: offline}); err != nil {
		t.Fatal(err)
	}

	clitest.WantAll(t, stderr.String(), "Could not ask Musher which compute profile it recommends")
	clitest.WantAll(t, stderr.String(), "ERR_COMPUTE_REQUIRED")
}

// TestInitialSize takes the user's setting, and otherwise asks the platform.
func TestInitialSize(t *testing.T) {
	t.Setenv("MUSHER_API_URL", "http://127.0.0.1:1")
	t.Setenv("MUSHER_DEPLOY_SIZE", "mine")

	if size, err := InitialSize(settings.Load())(t.Context()); err != nil || size != "mine" {
		t.Errorf("size = %q, %v, want the setting", size, err)
	}

	t.Setenv("MUSHER_DEPLOY_SIZE", "")

	if size, err := InitialSize(settings.Load())(t.Context()); err == nil {
		t.Errorf("size = %q, want an error from an API that is not there", size)
	}
}

func sizedApp(size string) string {
	return "apiVersion: musher.dev/v1\nkind: App\nmetadata: {name: web}\nspec: {" + size +
		"workload: {image: \"ghcr.io/acme/web:v1\", endpoints: {http: {targetPort: 8080}}}}\n"
}

// TestInitContinues is an interrupted run: whatever it left, the next one adds
// the rest and ends with the same project.
func TestInitContinues(t *testing.T) {
	t.Parallel()

	whole := projecttest.Dir(t, "web", "Dockerfile")
	initialized(t, whole, &initFlags{})

	complete := projecttest.Tree(t, whole)

	for name, left := range map[string][]string{
		"the blueprint":               {".musher/blueprint.yaml"},
		"the blueprint and component": {".musher/blueprint.yaml", ".musher/components/web.yaml"},
		"an empty directory":          {},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// The name of the directory no longer matters: the documents have it.
			dirName := "web"
			if len(left) > 0 {
				dirName = "moved"
			}

			dir := projecttest.Dir(t, dirName, "Dockerfile")
			if err := os.Mkdir(filepath.Join(dir, ".musher"), 0o755); err != nil {
				t.Fatal(err)
			}

			partial := map[string]string{".musher/.config.yaml.new": "half a fi"}
			for _, file := range left {
				partial[file] = complete[file]
			}

			testutil.WriteTree(t, dir, partial)

			// Nobody is asked again about what is there.
			out, stdout, _ := clitest.Writer(false, false)
			if err := executeInit(t.Context(), out, dir, &initFlags{}, &initDeps{pin: projecttest.NoPin}); err != nil {
				t.Fatal(err)
			}

			if got := projecttest.Tree(t, dir); !maps.Equal(got, complete) {
				t.Errorf("files = %v\nwant %v", got, complete)
			}

			if found := strings.Count(stdout.String(), "found "); found != len(left) {
				t.Errorf("stdout = %q, want %d found", stdout, len(left))
			}
		})
	}
}

const (
	handBlueprint = `specVersion: v2
kind: BLUEPRINT
metadata: {slug: shop, revision: 3, description: A shop.}
spec:
  nodes:
    api: {componentRef: ./components/api.yaml}
`
	handComponent = `specVersion: v2
kind: COMPONENT
metadata: {revision: 1, description: Serves the shop.}
spec:
  type: SERVICE
  workload:
    build: {dockerfile: api.Dockerfile}
    endpoints: {http: {protocol: HTTP, targetPort: 9000}}
    health: {readiness: {tcp: {endpoint: http}}}
`
	handConfig = "specVersion: v2\nkind: PROJECT\nmetadata: {slug: shop}\nspec: {}\n"
	handAgent  = "specVersion: v2\nkind: AGENT\nmetadata: {slug: shop}\n"
)

// TestInitPartial is a .musher/ that someone wrote a part of.
func TestInitPartial(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		files map[string]string
		flags initFlags
		added []string
		holds map[string]string
		says  string
	}{
		"only the config is missing": {
			files: map[string]string{".musher/blueprint.yaml": handBlueprint, ".musher/components/api.yaml": handComponent},
			flags: initFlags{repository: "ghcr.io/acme/api"},
			added: []string{".musher/config.yaml"},
			holds: map[string]string{".musher/config.yaml": "slug: shop\nspec:\n  images:\n    api: ghcr.io/acme/api\n"},
		},
		"a component with no blueprint": {
			files: map[string]string{".musher/components/api.yaml": handComponent},
			added: []string{".musher/blueprint.yaml", ".musher/config.yaml"},
			holds: map[string]string{".musher/blueprint.yaml": "componentRef: ./components/api.yaml\n"},
			says:  "makes nothing public",
		},
		"several components with no blueprint": {
			files: map[string]string{".musher/components/api.yaml": handComponent, ".musher/components/web.yaml": handComponent},
			added: []string{".musher/config.yaml"},
			says:  "There is no blueprint.yaml",
		},
		"only the config": {
			files: map[string]string{".musher/config.yaml": handConfig},
			flags: initFlags{repository: "ghcr.io/acme/shop"},
			added: []string{".musher/blueprint.yaml", ".musher/components/shop.yaml"},
			says:  "set spec.images.shop to it in",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			dir := projecttest.Dir(t, "here", "Dockerfile")
			testutil.WriteTree(t, dir, tt.files)

			before := projecttest.Tree(t, dir)
			_, stderr := initialized(t, dir, &tt.flags)
			after := projecttest.Tree(t, dir)

			if got := added(before, after); !slices.Equal(got, tt.added) {
				t.Errorf("added %v, want %v", got, tt.added)
			}

			for file, content := range before {
				if after[file] != content {
					t.Errorf("%s was changed", file)
				}
			}

			for file, part := range tt.holds {
				clitest.WantAll(t, after[file], part)
			}

			clitest.WantAll(t, stderr, tt.says)
		})
	}
}

// TestInitLeavesAnItemOfAnotherKindAlone keeps an app out of a directory that
// holds an agent.
func TestInitLeavesAnItemOfAnotherKindAlone(t *testing.T) {
	t.Parallel()

	dir := projecttest.Dir(t, "here", "Dockerfile")
	testutil.WriteTree(t, dir, map[string]string{".musher/agent.yaml": handAgent})

	before := projecttest.Tree(t, dir)
	out, _, _ := clitest.Writer(false, false)

	// The agent itself is not valid, and it was there before: that is said
	// after the config is written.
	var cliErr *clierrors.CLIError
	if err := executeInit(t.Context(), out, dir, &initFlags{}, &initDeps{pin: projecttest.NoPin}); !clierrors.As(err, &cliErr) ||
		cliErr.Code != clierrors.ExitInvalidSpec {
		t.Errorf("error = %v, want the invalid agent", err)
	}

	after := projecttest.Tree(t, dir)
	if got := added(before, after); !slices.Equal(got, []string{".musher/config.yaml"}) {
		t.Errorf("added %v", got)
	}

	clitest.WantAll(t, after[".musher/config.yaml"], "slug: shop")
}

// TestInitListsAndHints checks, for projects that hold different things, that
// each document is listed and that the next command has something to do.
func TestInitListsAndHints(t *testing.T) {
	t.Parallel()

	const (
		listing = "specVersion: v2\nkind: LISTING\nmetadata: {slug: shop}\nspec:\n  itemType: %s\n  displayName: Shop\n" +
			"  summary: A shop for the tests.\n  category: DEVELOPER_TOOLS\n  lifecycleStage: STABLE\n"
		build  = "Next: 'musher build' to build and push\n"
		both   = "Next: 'musher build' to build and push, or 'musher deploy' to build and deploy\n"
		deploy = "Next: 'musher deploy' to deploy."
	)

	finished := strings.Replace(handComponent, "build: {dockerfile: api.Dockerfile}", "source: {image: 'ghcr.io/acme/api:v1'}", 1)

	for name, tt := range map[string]struct {
		files map[string]string
		flags initFlags
		found []string
		next  string
	}{
		"a listing beside a blueprint": {
			files: map[string]string{
				"blueprint.yaml": handBlueprint, "listing.yaml": strings.Replace(listing, "%s", "BLUEPRINT", 1), "components/api.yaml": handComponent,
			},
			found: []string{"blueprint.yaml", "listing.yaml", "components/api.yaml"},
			next:  both,
		},
		"a listing of a component": {
			files: map[string]string{"listing.yaml": strings.Replace(listing, "%s", "COMPONENT", 1), "components/api.yaml": finished},
			found: []string{"listing.yaml", "components/api.yaml"},
		},
		"nothing to build": {
			files: map[string]string{"blueprint.yaml": handBlueprint, "components/api.yaml": finished},
			found: []string{"blueprint.yaml", "components/api.yaml"},
			next:  deploy,
		},
		"nothing to deploy": {
			files: map[string]string{"components/api.yaml": handComponent, "components/web.yaml": handComponent},
			found: []string{"components/api.yaml", "components/web.yaml"},
			next:  build,
		},
		"a config and nothing else": {
			files: map[string]string{"config.yaml": handConfig},
			flags: initFlags{bare: true},
			found: []string{"config.yaml"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			dir := projecttest.Dir(t, "shop")
			for file, content := range tt.files {
				testutil.WriteTree(t, dir, map[string]string{".musher/" + file: content})
			}

			stdout, stderr := initialized(t, dir, &tt.flags)

			var found []string

			for line := range strings.Lines(stdout) {
				if file, isFound := strings.CutPrefix(line, "found    "+filepath.ToSlash(dir)+"/.musher/"); isFound {
					found = append(found, strings.TrimSpace(file))
				}
			}

			if !slices.Equal(found, tt.found) {
				t.Errorf("found %q, want %q", found, tt.found)
			}

			clitest.WantAll(t, stderr, tt.next)

			if tt.next == "" && strings.Contains(stderr, "Next:") {
				t.Errorf("stderr is %q", stderr)
			}
		})
	}
}

func TestInitRefusals(t *testing.T) {
	t.Parallel()

	const shopApp = "apiVersion: musher.dev/v1\nkind: App\nmetadata: {name: shop}\nspec: {workload: {image: \"ghcr.io/acme/shop:v1\"}}\n"

	for name, tt := range map[string]struct {
		dir   string
		files map[string]string
		flags initFlags
		says  []string
	}{
		"documents that disagree": {
			files: map[string]string{
				".musher/config.yaml":    strings.Replace(handConfig, "shop", "store", 1),
				".musher/blueprint.yaml": handBlueprint, ".musher/components/api.yaml": handComponent,
			},
			says: []string{"/.musher/config.yaml says store", "/.musher/blueprint.yaml says shop"},
		},
		"a name the documents do not have": {
			files: map[string]string{".musher/config.yaml": handConfig},
			flags: initFlags{name: "store"},
			says:  []string{"/.musher/config.yaml says shop", "--name says store"},
		},
		"a musher.yaml with another name": {
			files: map[string]string{".musher/config.yaml": strings.Replace(handConfig, "shop", "store", 1), "musher.yaml": shopApp},
			says:  []string{"config.yaml says store", "musher.yaml says shop"},
		},
		"a musher.yaml and an app of another make": {
			files: map[string]string{"musher.yaml": shopApp, ".musher/components/shop.yaml": handComponent},
			says:  []string{"components/shop.yaml is there already", "--force"},
		},
		"a musher.yaml and flags": {
			files: map[string]string{"musher.yaml": shopApp},
			flags: initFlags{port: 80, dockerfile: "Dockerfile"},
			says:  []string{"--dockerfile, --port would change what"},
		},
		"a repository for an app that is not built": {
			files: map[string]string{"musher.yaml": shopApp},
			flags: initFlags{repository: "ghcr.io/acme/shop"},
			says:  []string{"--repository"},
		},
		"a blueprint that runs what is not there": {
			files: map[string]string{".musher/blueprint.yaml": handBlueprint},
			says:  []string{"runs components/api.yaml, which is not there"},
		},
		"a blueprint that exposes what would not be there": {
			files: map[string]string{".musher/blueprint.yaml": strings.ReplaceAll(
				strings.Replace(handBlueprint, "./components/api.yaml", "./components/shop.yaml, exposure: {admin: PUBLIC}", 1), "api", "web")},
			says: []string{`the endpoint "admin"`},
		},
		"a document that does not parse": {
			files: map[string]string{".musher/blueprint.yaml": "a: [\n"},
			says:  []string{"/.musher/blueprint.yaml cannot be used"},
		},
		"--force with a component it would orphan": {
			files: map[string]string{".musher/blueprint.yaml": handBlueprint, ".musher/components/api.yaml": handComponent},
			flags: initFlags{force: true},
			says:  []string{"would not run components/api.yaml"},
		},
		"--bare with a recipe":     {flags: initFlags{bare: true, dockerfile: "Dockerfile"}, says: []string{"--bare"}},
		"--bare with an image":     {flags: initFlags{bare: true, repository: "ghcr.io/acme/a"}, says: []string{"--bare"}},
		"a directory with no name": {dir: "9lives", says: []string{`"9lives"`, "--name"}},
		"a name in another script": {dir: "caf\u00e9", says: []string{"--name"}},
		"a name that is no slug":   {flags: initFlags{name: "Web App"}, says: []string{`"Web App" is not a project name`}},
		"a repository with a tag":  {flags: initFlags{repository: "ghcr.io/acme/web:v1"}, says: []string{"repository"}},
		"a port that is none":      {flags: initFlags{port: 70000}, says: []string{"Invalid port 70000"}},
		"a kind that is none":      {flags: initFlags{kind: "CRON"}, says: []string{`"CRON" is not SERVICE`}},
		"a job with a port":        {flags: initFlags{kind: "JOB", port: 80}, says: []string{"a JOB serves no endpoints"}},
		"a Dockerfile elsewhere":   {flags: initFlags{dockerfile: "../here/Dockerfile"}, says: []string{"components/here.yaml"}},
		"a Dockerfile not there":   {flags: initFlags{dockerfile: "nope"}, says: []string{"nope not found"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if tt.dir == "" {
				tt.dir = "here"
			}

			dir := projecttest.Dir(t, tt.dir, "Dockerfile")
			testutil.WriteTree(t, dir, tt.files)

			before := projecttest.Tree(t, dir)
			out, stdout, _ := clitest.Writer(false, false)

			err := executeInit(t.Context(), out, dir, &tt.flags, &initDeps{pin: projecttest.NoPin})
			wantUsage(t, err, tt.says...)

			if after := projecttest.Tree(t, dir); !maps.Equal(before, after) || stdout.String() != "" {
				t.Errorf("a refused run wrote %v and said %q", added(before, after), stdout)
			}
		})
	}
}

func TestInitAsksForTheName(t *testing.T) {
	t.Parallel()

	dir := projecttest.Dir(t, "9lives", "Dockerfile")
	out, _, _ := clitest.Writer(false, false)
	prompter := &fakePrompter{inputs: []string{"cats"}}

	if err := executeInit(t.Context(), out, dir, &initFlags{}, &initDeps{pin: projecttest.NoPin, prompter: prompter}); err != nil {
		t.Fatal(err)
	}

	clitest.WantAll(t, projecttest.Tree(t, dir)[".musher/config.yaml"], "slug: cats")
}

// TestInitBare is the catalog repository: its package.json is not an app.
func TestInitBare(t *testing.T) {
	t.Parallel()

	dir := projecttest.Dir(t, "catalog", "package.json")
	before := projecttest.Tree(t, dir)

	stdout, _ := initialized(t, dir, &initFlags{bare: true})

	if got := added(before, projecttest.Tree(t, dir)); !slices.Equal(got, []string{".musher/config.yaml"}) || strings.Count(stdout, "\n") != 1 {
		t.Errorf("added %v, stdout = %q", got, stdout)
	}
}

func TestInitForceReplacesOnlyItsFiles(t *testing.T) {
	t.Parallel()

	dir := projecttest.Dir(t, "web", "Dockerfile")
	initialized(t, dir, &initFlags{})

	complete := projecttest.Tree(t, dir)

	testutil.WriteTree(t, dir, map[string]string{
		".musher/README.md": "Ours.\n", ".musher/media/logo.svg": "<svg/>\n", ".musher/components/web.yaml": handComponent,
	})

	out, stdout, _ := clitest.Writer(false, false)
	if err := executeInit(t.Context(), out, dir, &initFlags{}, &initDeps{pin: projecttest.NoPin}); err != nil {
		t.Fatal(err)
	}

	if projecttest.Tree(t, dir)[".musher/components/web.yaml"] != handComponent {
		t.Error("a file was replaced without --force")
	}

	stdout.Reset()

	if err := executeInit(t.Context(), out, dir, &initFlags{force: true}, &initDeps{pin: projecttest.NoPin}); err != nil {
		t.Fatal(err)
	}

	if strings.Count(stdout.String(), "replaced ") != 3 {
		t.Errorf("stdout = %q", stdout)
	}

	after := projecttest.Tree(t, dir)
	if after[".musher/README.md"] != "Ours.\n" || after[".musher/media/logo.svg"] != "<svg/>\n" {
		t.Error("--force changed a file init does not write")
	}

	delete(after, ".musher/README.md")
	delete(after, ".musher/media/logo.svg")

	if !maps.Equal(after, complete) {
		t.Errorf("files = %v", after)
	}
}

func TestInitConvertsAMusherYAML(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"musher.yaml", "musher.yml"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Neither the directory's name nor its package.json has a say.
			dir := projecttest.Dir(t, "elsewhere", "package.json")
			testutil.WriteTree(t, dir, map[string]string{name: projecttest.StagingFile})

			before := projecttest.Tree(t, dir)
			_, stderr := initialized(t, dir, &initFlags{})
			after := projecttest.Tree(t, dir)

			if after[name] != projecttest.StagingFile {
				t.Errorf("%s was not left as it was", name)
			}

			want := []string{".musher/blueprint.yaml", ".musher/components/shop.yaml", ".musher/config.yaml"}
			if got := added(before, after); !slices.Equal(got, want) {
				t.Errorf("added %v", got)
			}

			clitest.WantAll(t, after[".musher/config.yaml"], "shop: ghcr.io/acme/shop")
			clitest.WantAll(t, after[".musher/components/shop.yaml"], "targetPort: 3000")
			clitest.WantAll(t, stderr, "--environment staging", "--replicas 2", "secrets.TOKEN", "the comments", "then delete it",
				"Added a readiness probe to "+filepath.ToSlash(dir)+"/.musher/components/shop.yaml", "the port of http")
			clitest.WantAll(t, after[".musher/components/shop.yaml"], "readiness:", "endpoint: http")
		})
	}
}

// TestInitContinuesAConversion is a conversion interrupted after each file.
func TestInitContinuesAConversion(t *testing.T) {
	t.Parallel()

	whole := projecttest.Dir(t, "web")
	testutil.WriteTree(t, whole, map[string]string{"musher.yaml": projecttest.StagingFile})
	initialized(t, whole, &initFlags{})

	complete := projecttest.Tree(t, whole)
	order := []string{".musher/blueprint.yaml", ".musher/components/shop.yaml", ".musher/config.yaml"}

	for count := range order {
		dir := projecttest.Dir(t, "web")
		testutil.WriteTree(t, dir, map[string]string{"musher.yaml": projecttest.StagingFile})

		for _, name := range order[:count] {
			testutil.WriteTree(t, dir, map[string]string{name: complete[name]})
		}

		initialized(t, dir, &initFlags{})

		if got := projecttest.Tree(t, dir); !maps.Equal(got, complete) {
			t.Errorf("after %d files: %v", count, got)
		}
	}
}

func TestInitCannotConvertAnInvalidFile(t *testing.T) {
	t.Parallel()

	dir := projecttest.Dir(t, "web")
	testutil.WriteTree(t, dir, map[string]string{"musher.yaml": "kind: App\nreplica: 3\n"})

	out, _, _ := clitest.Writer(false, false)
	err := executeInit(t.Context(), out, dir, &initFlags{}, &initDeps{pin: projecttest.NoPin})

	var cliErr *clierrors.CLIError
	if !clierrors.As(err, &cliErr) || cliErr.Code != clierrors.ExitInvalidSpec || !strings.Contains(cliErr.Message, "Cannot convert") {
		t.Errorf("error = %v", err)
	}
}

func TestInitDryRun(t *testing.T) {
	t.Parallel()

	dir := projecttest.Dir(t, "web", "Dockerfile")
	before := projecttest.Tree(t, dir)
	out, stdout, stderr := clitest.Writer(false, false)

	if err := executeInit(t.Context(), out, dir, &initFlags{dryRun: true}, &initDeps{pin: projecttest.NoPin}); err != nil {
		t.Fatal(err)
	}

	if !maps.Equal(projecttest.Tree(t, dir), before) {
		t.Error("a dry run wrote something")
	}

	if _, err := os.Stat(filepath.Join(dir, ".musher")); err == nil {
		t.Error("a dry run made a directory")
	}

	clitest.WantAll(t, stderr.String(), "Nothing was written")

	// What it prints is what a run writes.
	initialized(t, dir, &initFlags{})

	for name, content := range projecttest.Tree(t, dir) {
		if strings.HasPrefix(name, ".musher/") {
			clitest.WantAll(t, stdout.String(), name+": would be created\n"+content)
		}
	}
}

func TestInitJSON(t *testing.T) {
	t.Parallel()

	dir := projecttest.Dir(t, "web")
	testutil.WriteTree(t, dir, map[string]string{"musher.yaml": projecttest.StagingFile})

	run := func(flags *initFlags) initPayload {
		out, stdout, _ := clitest.Writer(false, true)
		if err := executeInit(t.Context(), out, dir, flags, &initDeps{pin: projecttest.NoPin}); err != nil {
			t.Fatal(err)
		}

		var payload initPayload
		if err := json.Unmarshal(stdout.Bytes(), &payload); err != nil || strings.Count(stdout.String(), "\n") != 1 {
			t.Fatalf("stdout = %q (%v), want one JSON line", stdout, err)
		}

		return payload
	}

	root := filepath.ToSlash(dir) + "/.musher/"
	want := func(status project.WriteStatus) []initFile {
		return []initFile{
			{Path: root + "blueprint.yaml", Status: status},
			{Path: root + "components/shop.yaml", Status: status},
			{Path: root + "config.yaml", Status: status},
		}
	}

	planned := run(&initFlags{dryRun: true})
	if !planned.DryRun || !strings.Contains(planned.Files[2].Content, "slug: shop") {
		t.Errorf("dry run = %+v", planned)
	}

	first := run(&initFlags{})
	if first.Slug != "shop" || !reflect.DeepEqual(first.Files, want(project.StatusCreated)) || len(first.Lost) != 4 ||
		first.ConvertedFrom != filepath.ToSlash(dir)+"/musher.yaml" {
		t.Errorf("payload = %+v", first)
	}

	if second := run(&initFlags{}); !reflect.DeepEqual(second.Files, want(project.StatusFound)) || second.ConvertedFrom != "" {
		t.Errorf("second payload = %+v", second)
	}
}

// TestInitWritesNothingThroughALink plants links that lead out of the
// directory, at every place init writes to.
func TestInitWritesNothingThroughALink(t *testing.T) {
	t.Parallel()

	for _, link := range []string{".musher", ".musher/components", ".musher/blueprint.yaml", ".musher/components/web.yaml", ".musher/config.yaml"} {
		for _, force := range []bool{false, true} {
			t.Run(strings.ReplaceAll(link, "/", "_")+map[bool]string{true: " with --force"}[force], func(t *testing.T) {
				t.Parallel()

				dir := projecttest.Dir(t, "web", "Dockerfile")
				outside := t.TempDir()
				location := filepath.Join(dir, filepath.FromSlash(link))

				if err := os.MkdirAll(filepath.Dir(location), 0o755); err != nil {
					t.Fatal(err)
				}

				target := outside
				if strings.HasSuffix(link, ".yaml") {
					target = filepath.Join(outside, "victim.yaml")
				}

				if err := os.Symlink(target, location); err != nil {
					t.Skipf("this system makes no symbolic links: %v", err)
				}

				out, _, _ := clitest.Writer(false, false)
				wantUsage(t, executeInit(t.Context(), out, dir, &initFlags{force: force}, &initDeps{pin: projecttest.NoPin}))

				if files := projecttest.Tree(t, outside); len(files) != 0 {
					t.Errorf("wrote %v outside the directory", files)
				}
			})
		}
	}
}

func TestInitJSONWithNothingToBuild(t *testing.T) {
	t.Parallel()

	dir := projecttest.Dir(t, "web")
	out, stdout, _ := clitest.Writer(false, true)

	if err := executeInit(t.Context(), out, dir, &initFlags{}, &initDeps{pin: projecttest.NoPin}); err != nil {
		t.Fatal(err)
	}

	var payload initPayload
	if err := json.Unmarshal(stdout.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}

	if len(payload.Files) != 1 || payload.Files[0].Status != project.StatusCreated || len(payload.Notes) != 1 ||
		!strings.Contains(payload.Notes[0], "Nothing here to build yet") {
		t.Errorf("payload = %+v", payload)
	}
}
