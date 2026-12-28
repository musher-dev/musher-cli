package policy_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/testutil"
)

// slimNeverLinks are the packages, and those below them, that the slim edition is made to
// do without (docs/decisions/0007).
var slimNeverLinks = map[string][]string{
	"the build engine": {
		moduleRoot + "/internal/build", moduleRoot + "/internal/workflow", moduleRoot + "/internal/cli/project",
		"github.com/moby", "github.com/buildpacks", "github.com/docker", "github.com/google/go-containerregistry",
	},
	"runner mode":        {moduleRoot + "/internal/runner", moduleRoot + "/internal/cli/runner"},
	"the interactive UI": {moduleRoot + "/internal/tui", moduleRoot + "/internal/cli/home", "charm.land"},
	"the updater": {
		moduleRoot + "/internal/update", moduleRoot + "/internal/doctor", moduleRoot + "/internal/cli/machine",
		"github.com/creativeprojects/go-selfupdate",
	},
}

// TestSlimLinksNoEngine reads what each edition really links. The full one must link all
// of it, or a package that was renamed would never be found in the slim one.
func TestSlimLinksNoEngine(t *testing.T) {
	t.Parallel()

	slim, full := testutil.LinkedPackages(t, "slim"), testutil.LinkedPackages(t, "")

	for part, denied := range slimNeverLinks {
		for _, name := range denied {
			under := func(pkg testutil.LinkedPackage) bool {
				return pkg.ImportPath == name || strings.HasPrefix(pkg.ImportPath, name+"/")
			}

			if at := slices.IndexFunc(slim, under); at >= 0 {
				t.Errorf("the slim edition links %s, a part of %s", slim[at].ImportPath, part)
			}

			if !slices.ContainsFunc(full, under) {
				t.Errorf("the full edition links no %s: correct or remove it here", name)
			}
		}
	}
}
