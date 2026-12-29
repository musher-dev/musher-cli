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

// TestProblemOfADesk is about a desk that Musher sent. What a file is refused for, it is
// refused for too.
func TestProblemOfADesk(t *testing.T) {
	t.Parallel()

	for name, given := range map[string]struct {
		change func(*project.Desk)
		want   string
	}{
		"nothing":             {func(*project.Desk) {}, ""},
		"no charter":          {func(desk *project.Desk) { desk.Charter = "" }, ""},
		"tabs and lines":      {func(desk *project.Desk) { desk.Charter = "## Never\n\n\t- Lie. \U0001F469\u200D\U0001F527" }, ""},
		"another handle":      {func(desk *project.Desk) { desk.Slug = "Support" }, "its handle must be a lowercase name"},
		"a long name":         {func(desk *project.Desk) { desk.Name = strings.Repeat("a", 201) }, "its name must be a text of 1 to 200"},
		"no purpose":          {func(desk *project.Desk) { desk.Purpose = "" }, "its purpose must be a text of 1 to 280"},
		"HTML":                {func(desk *project.Desk) { desk.Charter = "<b>All</b>" }, "its charter may not hold raw HTML"},
		"too long":            {func(desk *project.Desk) { desk.Charter = strings.Repeat("a", 20001) }, "its charter must fit in 20000"},
		"an escape":           {func(desk *project.Desk) { desk.Charter = "a\x1b[2Jb" }, "its charter may not hold control characters"},
		"a one-byte escape":   {func(desk *project.Desk) { desk.Purpose = "a\u009b2Jb" }, "its purpose may not hold control characters"},
		"a line written over": {func(desk *project.Desk) { desk.Charter = "Never\rAlways" }, "its charter may not hold control characters"},
		"a text turned round": {func(desk *project.Desk) { desk.Name = "a\u202eb" }, "its name may not hold control characters"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			desk := &project.Desk{Slug: "support", Name: "Support", Purpose: "Answers customers.", Charter: "## Never\n\nLie."}
			given.change(desk)

			if got := desk.Problem(); !strings.HasPrefix(got, given.want) || (given.want == "") != (got == "") {
				t.Errorf("problem = %q, want %q", got, given.want)
			}
		})
	}
}
