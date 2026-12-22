package project_test

import (
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/document"
	"github.com/musher-dev/musher-cli/internal/project"
	"github.com/musher-dev/musher-cli/internal/testutil"
)

// conformanceCase is a case of a family's corpus, in the format of
// docs/conformance.md in the specifications repository.
type conformanceCase struct {
	ID           string         `json:"id"`
	Phase        document.Phase `json:"phase"`
	Path         string         `json:"path"`
	Expected     string         `json:"expected"`
	Requirements []project.Rule `json:"requirements"`
	// Document is the case's document under tree/. A case with no tree has a
	// case.yaml, which is a document with no item around it.
	Document string `json:"document"`
	// Symlinks are the links to make in the tree, each to its target as written.
	Symlinks map[string]string `json:"symlinks"`
}

type finding struct {
	Code    document.Code  `json:"code"`
	Phase   document.Phase `json:"-"`
	Pointer string         `json:"path"`
}

// extract writes a case's files somewhere writable and returns its document.
func extract(t *testing.T, rel *testutil.SpecRelease, tc *conformanceCase) string {
	t.Helper()

	root := t.TempDir()
	from := path.Join("conformance", tc.Path)
	name := "case.yaml"

	if tc.Document != "" {
		from = path.Join(from, "tree")
		name = tc.Document
	}

	for file, data := range rel.Files {
		inside, found := strings.CutPrefix(file, from+"/")
		if !found {
			continue
		}

		write(t, filepath.Join(root, filepath.FromSlash(inside)), string(data))
	}

	for link, target := range tc.Symlinks {
		location := filepath.Join(root, filepath.FromSlash(link))
		if err := os.MkdirAll(filepath.Dir(location), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.Symlink(target, location); err != nil {
			t.Fatal(err)
		}
	}

	return filepath.Join(root, filepath.FromSlash(name))
}

func write(t *testing.T, location, content string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(location), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(location, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// decided says whether this package reports a condition: every one of the
// parser and structural phases, and of the semantic phase those of its rules.
func decided(rules map[document.Code]project.Rule, want finding) bool {
	_, ours := rules[want.Code]

	return want.Phase == document.PhaseParser || want.Phase == document.PhaseStructural ||
		want.Phase == project.PhaseSemantic && ours
}

// unreadLink is the one condition reported beyond what a case declares. The
// case links config.yaml to a file outside the item, which core v2 §11 forbids
// reading, so nothing can show that it parses and CORE-ITEM-002 is reported.
const unreadLink = "semantic-047-config-linked-from-outside-the-item"

// TestConformance runs every semantic and admission case of every vendored
// corpus, and every case with files around its document, through Validate. It must report each declared condition of a rule it decides, and
// nothing the case does not declare: a condition of a rule it does not decide
// must leave the document standing, never be reported as something else.
func TestConformance(t *testing.T) {
	t.Parallel()

	rules := codesOfRules(t)

	for _, rel := range testutil.LoadSpecReleases(t) {
		if rel.Schema == nil {
			continue
		}

		t.Run(rel.Family(), func(t *testing.T) {
			t.Parallel()

			var index struct {
				Cases []*conformanceCase `json:"cases"`
			}

			rel.Decode(t, "conformance/cases.json", &index)

			for _, tc := range index.Cases {
				rel.Decode(t, path.Join("conformance", tc.Path, "metadata.json"), tc)

				// internal/document runs these, told the family. Here only the kind
				// would say it, and some of these cases are about a wrong one.
				if tc.Document == "" && (tc.Phase == document.PhaseParser || tc.Phase == document.PhaseStructural) {
					continue
				}

				t.Run(tc.ID, func(t *testing.T) {
					t.Parallel()

					var want []finding
					if tc.Expected == "fail" {
						rel.Decode(t, path.Join("conformance", tc.Path, "diagnostics.json"), &want)
					}

					expect(t, rules, tc, validateOne(t, extract(t, rel, tc)), want)
				})
			}
		})
	}
}

func expect(t *testing.T, rules map[document.Code]project.Rule, tc *conformanceCase, got *project.Result, want []finding) {
	t.Helper()

	declared := map[finding]bool{}

	for _, diagnostic := range want {
		diagnostic.Phase = tc.Phase
		if decided(rules, diagnostic) {
			declared[diagnostic] = false
		}
	}

	for i := range got.Diagnostics {
		reported := finding{got.Diagnostics[i].Code, got.Diagnostics[i].Phase, got.Diagnostics[i].Pointer}
		if _, expected := declared[reported]; !expected && (tc.ID != unreadLink || reported.Code != document.CodeInvalidYAML) {
			t.Errorf("reported %+v, which the case does not declare", reported)
		}

		declared[reported] = true
	}

	for diagnostic, found := range declared {
		if !found {
			t.Errorf("did not report %+v in:\n%s", diagnostic, render(t, got))
		}
	}

	if tc.Expected != "incomplete" {
		return
	}

	for _, rule := range tc.Requirements {
		ours := slices.Contains(project.Rules(), rule) || rule == "BP-REF-003"
		if ours && !slices.ContainsFunc(got.Deferred, func(d project.Deferred) bool { return d.Rule == rule }) {
			t.Errorf("%s was not deferred in:\n%s", rule, render(t, got))
		}
	}
}

// TestEveryRuleHasACase holds the list of rules to what the corpora prove, and
// each rule to a requirement its family's registry holds.
func TestEveryRuleHasACase(t *testing.T) {
	t.Parallel()

	proven := map[project.Rule]bool{}
	registered := map[project.Rule]bool{}
	rules := codesOfRules(t)

	for _, rel := range testutil.LoadSpecReleases(t) {
		var registry struct {
			Requirements []struct {
				ID project.Rule `json:"id"`
			} `json:"requirements"`
		}

		rel.Decode(t, "registry/requirements.json", &registry)

		for _, requirement := range registry.Requirements {
			registered[requirement.ID] = true
		}

		for file, data := range rel.Files {
			if !strings.HasSuffix(file, "/diagnostics.json") || !strings.Contains(file, "/semantic/") {
				continue
			}

			var want []finding
			if err := json.Unmarshal(data, &want); err != nil {
				t.Fatal(err)
			}

			for _, diagnostic := range want {
				proven[rules[diagnostic.Code]] = true
			}
		}
	}

	for _, rule := range project.Rules() {
		if !registered[rule] {
			t.Errorf("no family registers %s", rule)
		}

		if !proven[rule] {
			t.Errorf("no case declares a diagnostic of %s", rule)
		}
	}
}

// codesOfRules is the code each rule reports, as this package has it.
func codesOfRules(t *testing.T) map[document.Code]project.Rule {
	t.Helper()

	rules := map[document.Code]project.Rule{}
	for _, rule := range project.Rules() {
		rules[project.CodeOf(rule)] = rule
	}

	if len(rules) != len(project.Rules()) {
		t.Fatal("two rules share a code")
	}

	return rules
}

func validateOne(t *testing.T, name string) *project.Result {
	t.Helper()

	report, err := project.Validate(name)
	if err != nil {
		t.Fatal(err)
	}

	if len(report.Documents) != 1 {
		t.Fatalf("%d documents were checked, not 1", len(report.Documents))
	}

	return &report.Documents[0]
}

func render(t *testing.T, value any) string {
	t.Helper()

	text, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		t.Fatal(err)
	}

	return string(text)
}
