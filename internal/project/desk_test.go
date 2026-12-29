package project_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/document"
	"github.com/musher-dev/musher-cli/internal/project"
)

func deskFile(t *testing.T, content string) string {
	t.Helper()

	file := filepath.Join(t.TempDir(), "desk.yaml")
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	return file
}

// The specification's own example of a charter written out (desk v2 §5.1).
func TestLoadDeskWritesTheCharterOut(t *testing.T) {
	t.Parallel()

	// The parts are stated in another order than they are written out in.
	desk, report, err := project.LoadDesk(deskFile(t, `specVersion: v2
kind: DESK
metadata: {slug: support}
spec:
  name: Support
  purpose: Answers customers.
  charter:
    never: |
      - Promise a date.

    successCriteria:
      - Every customer has an answer within a day.
      - No question is asked twice.
    mission: Customers are never stuck.
  accessRequirements: []
`))
	if err != nil || desk == nil {
		t.Fatalf("%v, %+v", err, report)
	}

	const want = `## Mission

Customers are never stuck.

## Success criteria

- Every customer has an answer within a day.
- No question is asked twice.

## Never

- Promise a date.`

	if desk.Slug != "support" || desk.Name != "Support" || desk.Purpose != "Answers customers." || desk.Charter != want {
		t.Errorf("desk = %+v\nwant the charter:\n%s", desk, want)
	}
}

func TestLoadDeskWithoutACharter(t *testing.T) {
	t.Parallel()

	desk, report, err := project.LoadDesk(deskFile(t,
		"specVersion: v2\nkind: DESK\nmetadata: {slug: support}\nspec: {name: Support, purpose: Answers customers.}\n"))
	if err != nil || desk == nil || desk.Charter != "" {
		t.Errorf("desk = %+v, %v, %+v", desk, err, report)
	}
}

func TestLoadDeskRefuses(t *testing.T) {
	t.Parallel()

	const (
		start = "specVersion: v2\nkind: DESK\nmetadata: {slug: support}\nspec:\n  name: Support\n  purpose: Answers customers.\n"
		long  = "a word and "
	)

	for name, given := range map[string]struct {
		content string
		code    document.Code
		pointer string
	}{
		"a limit under a wrong name":  {start + "  charter: {mission: Help., nevr: Lie.}\n", document.CodeUnknownField, "/spec/charter/nevr"},
		"a charter under a wrong one": {start + "  charters: {mission: Help.}\n", document.CodeUnknownField, "/spec/charters"},
		"a charter as one text":       {start + "  charter: Help.\n", document.CodeInvalidType, "/spec/charter"},
		"an empty charter":            {start + "  charter: {}\n", document.CodeInvalidValue, "/spec/charter"},
		"an empty part":               {start + "  charter: {never: ' '}\n", document.CodeInvalidValue, "/spec/charter/never"},
		"no criteria":                 {start + "  charter: {successCriteria: []}\n", document.CodeInvalidValue, "/spec/charter/successCriteria"},
		"a criterion of two lines":    {start + "  charter: {successCriteria: [\"a\\nb\"]}\n", document.CodeInvalidValue, "/spec/charter/successCriteria/0"},
		"raw HTML":                    {start + "  charter: {owns: '<b>All</b>'}\n", "ERR_RAW_HTML", "/spec/charter/owns"},
		"too long when written out": {
			start + "  charter:\n    owns: " + strings.Repeat(long, 1200) + "\n    never: " + strings.Repeat(long, 1200) + "\n",
			document.CodeInvalidValue, "/spec/charter",
		},
		"another version": {
			strings.Replace(start, "v2", "v3", 1), document.CodeUnsupportedSpecVersion, "/specVersion",
		},
		"no name":  {"specVersion: v2\nkind: DESK\nmetadata: {slug: support}\nspec: {purpose: Help.}\n", document.CodeInvalidValue, "/spec/name"},
		"no slug":  {"specVersion: v2\nkind: DESK\nmetadata: {}\nspec: {name: Support, purpose: Help.}\n", document.CodeInvalidValue, "/metadata/slug"},
		"two keys": {start + "  name: Again\n", document.CodeDuplicateKey, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			desk, report, err := project.LoadDesk(deskFile(t, given.content))
			if err != nil || desk != nil || report.Status != project.StatusInvalid {
				t.Fatalf("desk = %+v, %v, %+v", desk, err, report)
			}

			for _, found := range report.Documents[0].Diagnostics {
				if found.Code == given.code && found.Pointer == given.pointer {
					return
				}
			}

			t.Errorf("no %s at %s in %+v", given.code, given.pointer, report.Documents[0].Diagnostics)
		})
	}

	if _, _, err := project.LoadDesk(deskFile(t, "specVersion: v2\nkind: AGENT\nmetadata: {slug: support}\n")); err == nil {
		t.Error("an agent was taken for a desk")
	}

	if desk, report, err := project.LoadDesk(filepath.Join(t.TempDir(), "gone.yaml")); err != nil || desk != nil || report.Status != project.StatusInvalid {
		t.Errorf("a file that is not there: %+v, %v", desk, err)
	}
}
