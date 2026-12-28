package home

import (
	"maps"
	"path/filepath"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	"github.com/musher-dev/musher-cli/internal/config"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/testutil"
	"github.com/musher-dev/musher-cli/internal/testutil/projecttest"
	"github.com/musher-dev/musher-cli/internal/tui"
)

func TestTUIProject(t *testing.T) {
	root := projecttest.InShop(t, map[string]string{"musher.yaml": projecttest.RetiredFile})

	builder := &projecttest.Builder{}

	builds := &tuiBuild{dir: root, cfg: config.Load(), engine: builder.Engine()}

	defaults := builds.BuildDefaults(t.Context())
	if defaults.Path != ".musher/components/shop.yaml" || defaults.Recipe != "Dockerfile Dockerfile" ||
		defaults.Repository != "ghcr.io/acme/shop" || defaults.Warning == "" || defaults.Err != nil {
		t.Errorf("build defaults = %+v", defaults)
	}

	result, err := builds.Build(t.Context(), tui.BuildRequest{Repository: "ghcr.io/acme/typed"}, nil)
	if err != nil || result.Repository != "ghcr.io/acme/typed" || builder.Request.Root != root {
		t.Errorf("Build() = %+v, %v from %q", result, err, builder.Request.Root)
	}

	svc := newTestTUIDeploy(t, root, projecttest.Settled(), builder.Engine())

	form := svc.DeployDefaults(t.Context())
	if !form.Project || form.Path != ".musher" || form.Name != "shop" || form.Recipe != "Dockerfile Dockerfile" || form.Err != nil {
		t.Errorf("deploy defaults = %+v", form)
	}

	_, err = svc.Deploy(t.Context(), &tui.DeployRequest{Name: "shop"}, &recordingReporter{})
	clitest.WantCLIError(t, err, clierrors.ExitUsage, "apiKey")

	testutil.WriteFile(t, ".", ".musher/blueprint.yaml",
		strings.Replace(projecttest.Blueprint, "apiKey: {ui: {label: API key}}", "apiKey: {generator: {}}", 1))

	if form = svc.DeployDefaults(t.Context()); form.Err != nil {
		t.Fatal(form.Err)
	}

	outcome, err := svc.Deploy(t.Context(), &tui.DeployRequest{Name: "shop"}, &recordingReporter{})
	if err != nil || outcome == nil || !strings.HasPrefix(outcome.BuiltRef, "ghcr.io/acme/shop:") {
		t.Errorf("Deploy() = %+v, %v", outcome, err)
	}

	testutil.WriteFile(t, ".", ".musher/components/worker.yaml", projecttest.Worker)
	testutil.WriteFile(t, ".", ".musher/config.yaml", projecttest.TwoImagesConfig)
	testutil.WriteFile(t, ".", ".musher/blueprint.yaml", projecttest.TwoNodesBlueprint)

	if defaults = builds.BuildDefaults(t.Context()); defaults.Recipe != "" || !strings.Contains(defaults.Notice, "builds 2 images") {
		t.Errorf("build defaults = %+v", defaults)
	}

	testutil.WriteFile(t, ".", ".musher/components/worker.yaml", "a: [")

	clitest.WantCLIError(t, builds.BuildDefaults(t.Context()).Err, clierrors.ExitInvalidSpec, "worker.yaml", "musher validate")
	clitest.WantCLIError(t, svc.DeployDefaults(t.Context()).Err, clierrors.ExitInvalidSpec, "worker.yaml")
}

// TestTUIRefusesAMusherYAML checks that the screens refuse the file that build and
// deploy refuse, below a project too.
func TestTUIRefusesAMusherYAML(t *testing.T) {
	for name, changes := range map[string]map[string]string{
		"no project": {
			".musher/config.yaml": "", ".musher/blueprint.yaml": "", ".musher/components/shop.yaml": "",
		},
		"a project further up":                   nil,
		"a project further up that is not valid": {".musher/config.yaml": "a: ["},
		"an unfinished project further up":       {".musher/config.yaml": ""},
		"an unfinished project beside it":        {"services/web/.musher/blueprint.yaml": projecttest.Blueprint},
	} {
		t.Run(name, func(t *testing.T) {
			files := map[string]string{"services/web/musher.yaml": projecttest.RetiredFile}
			maps.Copy(files, changes)

			nested := filepath.Join(projecttest.InShop(t, files), "services", "web")
			engine := (&projecttest.Builder{}).Engine()

			clitest.WantCLIError(t, (&tuiBuild{dir: nested, cfg: config.Load(), engine: engine}).BuildDefaults(t.Context()).Err,
				clierrors.ExitUsage, "is not read any more")
			clitest.WantCLIError(t, newTestTUIDeploy(t, nested, projecttest.Settled(), engine).DeployDefaults(t.Context()).Err,
				clierrors.ExitUsage, "is not read any more")
		})
	}
}

func TestTUISaysAConfigOnlyProjectHasNothingToBuild(t *testing.T) {
	projecttest.InShop(t, map[string]string{
		".musher/blueprint.yaml": "", ".musher/components/shop.yaml": "",
		".musher/config.yaml": "specVersion: v2\nkind: PROJECT\nmetadata: {slug: shop}\nspec: {}\n",
	})

	if notice := (&tuiBuild{dir: ".", cfg: config.Load()}).BuildDefaults(t.Context()).Notice; !strings.Contains(notice, "only its config.yaml") {
		t.Errorf("the Build screen says %q", notice)
	}
}
