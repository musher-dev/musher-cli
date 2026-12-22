package main

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/document"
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

func TestValidateFailureKeepsAnUnexpectedCause(t *testing.T) {
	t.Parallel()

	cause := errors.New("disk on fire")

	var failure *clierrors.CLIError
	if err := validateFailure(cause); !clierrors.As(err, &failure) || failure.Code != clierrors.ExitGeneral || !errors.Is(err, cause) {
		t.Errorf("the failure is %v", err)
	}
}

// TestProblemIsOneSafeLine checks that a file's name or keys cannot write
// control codes, or a second line, to a terminal or a CI log.
func TestProblemIsOneSafeLine(t *testing.T) {
	t.Parallel()

	line := problem(&project.Diagnostic{Diagnostic: document.Diagnostic{
		Code: "ERR_X", Severity: document.SeverityError, Pointer: "/a\x1b[2J", Message: "bad\nline", File: "a\r.yaml", Line: 2,
	}})

	if strings.ContainsAny(line, "\x1b\r\n") {
		t.Errorf("unsafe: %q", line)
	}

	if want := `"a\r.yaml":2: error: "bad\nline" [ERR_X "/a\x1b[2J"]`; line != want {
		t.Errorf("got %s, want %s", line, want)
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
		out, stdout, _ := testWriter(false, asJSON)
		err := runValidate(out, []string{root})
		wantCLIError(t, err, clierrors.ExitInvalidSpec, "1 project has no config.yaml")

		if !strings.Contains(stdout.String(), want) {
			t.Errorf("stdout is %q", stdout)
		}
	}
}

func TestInvalidDocumentsCountsBoth(t *testing.T) {
	t.Parallel()

	report := &project.Report{
		Documents:  []project.Result{{Status: project.StatusInvalid}, {Status: project.StatusValid}},
		Incomplete: []string{"a/.musher", "b/.musher"},
	}

	if got, want := invalidDocuments(report), "1 of 2 documents are invalid, and 2 projects have no config.yaml"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
