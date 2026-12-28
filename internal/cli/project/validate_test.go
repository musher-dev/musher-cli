package project

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/project"
	"github.com/musher-dev/musher-cli/internal/testutil"
)

func TestValidateExitCodes(t *testing.T) {
	t.Parallel()

	root := t.TempDir()

	const component = "specVersion: v2\nkind: COMPONENT\nmetadata: {revision: 1}\nspec: {type: WORKER}\n"

	testutil.WriteFile(t, root, "valid.yaml", component)
	testutil.WriteFile(t, root, "invalid.yaml", component+"extra: 1\n")
	testutil.WriteFile(t, root, "other.yaml", "a: 1\n")

	for name, want := range map[string]int{
		"valid.yaml":   clierrors.ExitSuccess,
		"invalid.yaml": clierrors.ExitInvalidSpec,
		"other.yaml":   clierrors.ExitUsage,
		"missing.yaml": clierrors.ExitUsage,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			out, stdout, _ := testutil.TestOutputWriter(t)
			err := runValidate(out, []string{filepath.Join(root, name)})

			got := clierrors.ExitSuccess

			var failure *clierrors.CLIError
			if clierrors.As(err, &failure) {
				got = failure.Code
			} else if err != nil {
				t.Fatal(err)
			}

			if got != want {
				t.Errorf("exits %d, want %d: %v", got, want, err)
			}

			if invalid := want == clierrors.ExitInvalidSpec; (stdout.Len() > 0) != invalid {
				t.Errorf("stdout is %q", stdout)
			}
		})
	}
}

func TestUndecidedSaysWhy(t *testing.T) {
	t.Parallel()

	for missing, want := range map[string]string{
		"source:./web.yaml": "./web.yaml has a build and no image yet",
		"contract:018f@3":   "the component 018f@3 is in a catalog",
		"itemRoot":          "not one that places it in an item",
	} {
		if got := undecided(project.Deferred{Rule: "BP-REF-002", Missing: missing}); !strings.Contains(got, want) {
			t.Errorf("%s gives %q", missing, got)
		}
	}
}

// TestValidateTreeWithAnIncompleteProject checks that a .musher/ that nothing
// marks as a project fails the command and is named on stdout.
func TestValidateTreeWithAnIncompleteProject(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	testutil.WriteFile(t, root, "listings/bare/.musher/README.md", "")
	testutil.WriteFile(t, root, "listings/shop/.musher/config.yaml", handConfig)

	for asJSON, want := range map[bool]string{
		false: "/listings/bare/.musher: error: the project is incomplete, and was not checked: it has no config.yaml\n",
		true:  `/listings/bare/.musher"]`,
	} {
		out, stdout, _ := clitest.Writer(false, asJSON)
		err := runValidate(out, []string{root})
		clitest.WantCLIError(t, err, clierrors.ExitInvalidSpec, "1 project has no config.yaml")

		if !strings.Contains(stdout.String(), want) {
			t.Errorf("stdout is %q", stdout)
		}
	}
}
