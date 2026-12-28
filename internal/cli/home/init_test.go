package home

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/build/detect"
	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/testutil"
	"github.com/musher-dev/musher-cli/internal/testutil/projecttest"
	"github.com/musher-dev/musher-cli/internal/tui"
)

func TestTUIInitDetectRenderWrite(t *testing.T) {
	t.Parallel()

	dir := projecttest.Dir(t, "My App", "Dockerfile")
	svc := &tuiInit{dir: dir, pin: projecttest.NoPin}

	det, err := svc.DetectInit(t.Context())
	if err != nil {
		t.Fatalf("DetectInit() error = %v", err)
	}

	if det.Name != "my-app" || det.NameFixed || len(det.Dockerfiles) != 1 || det.Finished || !det.NeedsRecipe ||
		det.Target != filepath.ToSlash(dir)+"/.musher" {
		t.Errorf("detection = %+v", det)
	}

	req := tui.InitRequest{Name: "other", Repository: "ghcr.io/acme/app", Kind: "SERVICE", Port: 8080, Dockerfile: "Dockerfile"}

	preview, err := svc.RenderInit(&req)
	if err != nil {
		t.Fatalf("RenderInit() error = %v", err)
	}

	result, err := svc.WriteInit(t.Context(), &req)
	if err != nil || len(result.Files) != 3 || !strings.HasPrefix(result.Files[0], "created ") {
		t.Fatalf("WriteInit() = %+v, %v", result, err)
	}

	for name, content := range projecttest.Tree(t, dir) {
		if strings.HasPrefix(name, ".musher/") {
			clitest.WantAll(t, string(preview), content)
		}
	}

	clitest.WantAll(t, string(preview), "slug: other", "other: ghcr.io/acme/app")

	if det, err = svc.DetectInit(t.Context()); err != nil || !det.Finished || det.Name != "other" || !det.NameFixed {
		t.Errorf("detection after writing = %+v, %v", det, err)
	}
}

func TestTUIInitPins(t *testing.T) {
	t.Parallel()

	dir := projecttest.Dir(t, "web", "package.json")
	pin := func(_ context.Context, ref string) (string, error) { return ref + "@" + projecttest.Digest, nil }

	result, err := (&tuiInit{dir: dir, pin: pin}).WriteInit(t.Context(), &tui.InitRequest{Name: "web", Builder: "acme/builder:1"})
	if err != nil || result.Warning != "" {
		t.Fatalf("WriteInit() = %+v, %v", result, err)
	}

	clitest.WantAll(t, projecttest.Tree(t, dir)[".musher/components/web.yaml"], "acme/builder:1@"+projecttest.Digest)

	// Offline, the tag is written and the screen says so.
	offline := projecttest.Dir(t, "web", "package.json")

	result, err = (&tuiInit{dir: offline, pin: projecttest.NoPin}).WriteInit(t.Context(), &tui.InitRequest{Name: "web"})
	if err != nil || !strings.Contains(result.Warning, "Could not pin") {
		t.Fatalf("WriteInit() = %+v, %v", result, err)
	}

	clitest.WantAll(t, projecttest.Tree(t, offline)[".musher/components/web.yaml"], detect.DefaultBuilder)

	// The size is the one deploy would pick, and both warnings fit one line.
	size := func(context.Context) (string, error) { return "general.standard.small", nil }
	sized := projecttest.Dir(t, "web", "package.json")

	result, err = (&tuiInit{dir: sized, pin: pin, size: size}).WriteInit(t.Context(), &tui.InitRequest{Name: "web", Port: 8080})
	if err != nil || result.Warning != "" || strings.Contains(strings.Join(result.Notes, "\n"), "Still to add") {
		t.Fatalf("WriteInit() = %+v, %v", result, err)
	}

	clitest.WantAll(t, projecttest.Tree(t, sized)[".musher/blueprint.yaml"], "profile: general.standard.small")

	unsized := func(context.Context) (string, error) { return "", clierrors.Errorf("offline") }

	result, err = (&tuiInit{dir: projecttest.Dir(t, "web", "package.json"), pin: projecttest.NoPin, size: unsized}).WriteInit(t.Context(), &tui.InitRequest{Name: "web"})
	if err != nil || !strings.Contains(result.Warning, "Could not pin") || !strings.Contains(result.Warning, "Could not ask Musher") {
		t.Fatalf("WriteInit() = %+v, %v", result, err)
	}

	if _, err := (&tuiInit{dir: filepath.Join(dir, "missing")}).DetectInit(t.Context()); err == nil {
		t.Error("a missing directory should fail detection")
	}
}

// TestTUIInitNothingToBuild writes the config alone, and the rest once there is
// an app.
func TestTUIInitNothingToBuild(t *testing.T) {
	t.Parallel()

	dir := projecttest.Dir(t, "web")
	svc := &tuiInit{dir: dir, pin: projecttest.NoPin}

	det, err := svc.DetectInit(t.Context())
	if err != nil || !det.NothingYet || det.NeedsRecipe || det.Finished {
		t.Fatalf("detection = %+v, %v", det, err)
	}

	result, err := svc.WriteInit(t.Context(), &tui.InitRequest{Name: "shop"})
	if err != nil || len(result.Files) != 1 || result.Warning != "" || !strings.Contains(strings.Join(result.Notes, "\n"), "Nothing here to build yet") {
		t.Fatalf("WriteInit() = %+v, %v", result, err)
	}

	if det, err = svc.DetectInit(t.Context()); err != nil || !det.NothingYet || !det.Finished {
		t.Errorf("detection after the config = %+v, %v", det, err)
	}

	testutil.WriteTree(t, dir, map[string]string{"Dockerfile": "FROM scratch\n"})

	if det, err = svc.DetectInit(t.Context()); err != nil || det.NothingYet || det.Finished || !det.NeedsRecipe || det.Name != "shop" {
		t.Errorf("detection with a Dockerfile = %+v, %v", det, err)
	}

	result, err = svc.WriteInit(t.Context(), &tui.InitRequest{Name: "shop", Dockerfile: "Dockerfile"})
	if err != nil || len(result.Files) != 3 {
		t.Errorf("WriteInit() = %+v, %v", result, err)
	}
}

func TestTUIInitConverts(t *testing.T) {
	t.Parallel()

	dir := projecttest.Dir(t, "web")
	testutil.WriteTree(t, dir, map[string]string{"musher.yml": projecttest.StagingFile})

	svc := &tuiInit{dir: dir, pin: projecttest.NoPin}

	det, err := svc.DetectInit(t.Context())
	if err != nil || det.Converts != filepath.ToSlash(dir)+"/musher.yml" || det.NeedsRecipe || !det.NameFixed || det.Name != "shop" {
		t.Fatalf("detection = %+v, %v", det, err)
	}

	result, err := svc.WriteInit(t.Context(), &tui.InitRequest{})
	if err != nil {
		t.Fatal(err)
	}

	clitest.WantAll(t, strings.Join(result.Notes, "\n"), "--environment staging", "then delete it")
}
