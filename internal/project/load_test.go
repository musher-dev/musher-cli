package project_test

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/musher-dev/musher-cli/internal/project"
)

func TestLoadReturnsTheDocumentsItValidated(t *testing.T) {
	t.Parallel()

	root := shop(t, map[string]string{
		"config.yaml": `specVersion: v2
kind: PROJECT
metadata: {slug: shop}
spec: {images: {web: ghcr.io/acme/shop}}
`,
	})

	loaded, report, err := project.Load(filepath.Join(root, ".musher"))
	if err != nil {
		t.Fatal(err)
	}

	if report.Status != project.StatusValid {
		t.Errorf("status = %s", report.Status)
	}

	if loaded.Slug != "shop" || loaded.Source != root || loaded.Images["web"] != "ghcr.io/acme/shop" {
		t.Errorf("project = %+v", loaded)
	}

	if loaded.Blueprint == nil || len(loaded.Components) != 1 || loaded.Components[0].Stem != "web" {
		t.Fatalf("project = %+v, want its blueprint and one component", loaded)
	}

	if loaded.Component("./components/web.yaml") != loaded.Components[0] {
		t.Error("the blueprint's reference does not find the component")
	}

	if loaded.Component("018f6b3a-4c21-7b8e-9d5f-2a1c6e0b4d73") != nil {
		t.Error("a catalog reference found a component of the project")
	}
}

func TestLoadRefusesAnInvalidProject(t *testing.T) {
	t.Parallel()

	root := shop(t, map[string]string{"components/web.yaml": "kind: COMPONENT\nspecVersion: v2\n"})

	loaded, report, err := project.Load(filepath.Join(root, ".musher"))
	if err != nil {
		t.Fatal(err)
	}

	if loaded != nil || report.Status != project.StatusInvalid {
		t.Errorf("project = %v, status = %s, want none and INVALID", loaded, report.Status)
	}
}

func TestLoadNeedsAConfig(t *testing.T) {
	t.Parallel()

	root := shop(t, map[string]string{"config.yaml": ""})

	_, _, err := project.Load(filepath.Join(root, ".musher"))

	var incomplete *project.IncompleteError
	if !errors.As(err, &incomplete) {
		t.Fatalf("error = %v, want an IncompleteError", err)
	}
}
