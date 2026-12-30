package project_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/musher-dev/musher-cli/internal/document"
	"github.com/musher-dev/musher-cli/internal/project"
	"github.com/musher-dev/musher-cli/internal/testutil"
)

// conformanceCase is a case of a family's corpus, in the format of
// conformance.md in the specifications pack.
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
func extract(t *testing.T, spec *testutil.Specification, tc *conformanceCase) string {
	t.Helper()

	root := t.TempDir()
	from := path.Join("conformance", tc.Path)
	name := "case.yaml"

	if tc.Document != "" {
		from = path.Join(from, "tree")
		name = tc.Document
	}

	for file, data := range spec.Files {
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

// alsoWrong are the conditions reported beyond what a case declares, which the
// corpus allows of a case that fails. Each is a second rule the document breaks.
var alsoWrong = map[string][]finding{
	// The case links config.yaml to a file outside the item, which core v2 §11
	// forbids reading, so nothing can show that it parses.
	"semantic-047-config-linked-from-outside-the-item": {{document.CodeInvalidYAML, project.PhaseSemantic, ""}},
	// The only binding that could name the parameter is the one that is wrong.
	"semantic-055-connection-binding-names-unknown-parameter": {unbound("primary")},
	"semantic-161-template-in-a-namespace-not-permitted":      {unbound("dbPassword")},
	"semantic-162-template-names-an-unknown-parameter":        {unbound("dbPassword")},
	"semantic-166-template-names-a-connection-parameter":      {unbound("db")},
	// The GRPC endpoint is PUBLIC, and its component has no readiness probe.
	"semantic-084-restricted-access-to-a-grpc-endpoint": {
		{"ERR_READINESS_REQUIRED", project.PhaseSemantic, "/spec/nodes/web/exposure/web"},
	},
}

func unbound(parameter string) finding {
	return finding{"ERR_UNBOUND_PARAMETER", project.PhaseSemantic, document.Pointer("spec", "parameters", parameter)}
}

// deferrable are the rules that can be left undecided. The others read only the
// document.
var deferrable = []project.Rule{
	project.RuleItemName, project.RuleItemType, project.RuleComponentCount, project.RuleMediaExists,
	project.RuleProjectLocation, project.RuleImageComponent, project.RuleDependency, project.RuleFinishedComponent,
}

// reported collects which codes each rule was seen to report.
type reported struct {
	mu    sync.Mutex
	codes map[project.Rule]map[document.Code]bool
}

func (r *reported) add(result *project.Result) {
	r.mu.Lock()
	defer r.mu.Unlock()

	for i := range result.Diagnostics {
		if result.Diagnostics[i].Phase != project.PhaseSemantic {
			continue
		}

		rule := project.RuleOf(&result.Diagnostics[i])
		if r.codes[rule] == nil {
			r.codes[rule] = map[document.Code]bool{}
		}

		r.codes[rule][result.Diagnostics[i].Code] = true
	}
}

// TestConformance runs every semantic and admission case of the corpus of each
// family the CLI checks, and every case with files around its document, through
// Validate. It must report exactly the conditions the case declares, except that
// nothing here decides the admission phase. The cases, with those of
// [semanticCases], must also make every rule report every one of its codes.
//
//nolint:tparallel // the groups run one after the other, and what they report is read after them
func TestConformance(t *testing.T) {
	t.Parallel()

	seen := &reported{codes: map[project.Rule]map[document.Code]bool{}}

	// The cases run in parallel, and are done when this returns.
	t.Run("corpora", func(t *testing.T) {
		for _, family := range document.Families() {
			t.Run(string(family), func(t *testing.T) {
				runCorpus(t, testutil.LoadSpecification(t, string(family)), seen)
			})
		}
	})

	t.Run("own", func(t *testing.T) { runSemanticCases(t, seen) })

	if t.Failed() {
		return
	}

	for _, rule := range project.Rules() {
		for _, code := range project.CodesOf(rule) {
			if !seen.codes[rule][code] {
				t.Errorf("no case makes %s report %s", rule, code)
			}
		}
	}

	for rule, codes := range seen.codes {
		for code := range codes {
			if !slices.Contains(project.CodesOf(rule), code) {
				t.Errorf("%s reported %s, which is not registered as one of its codes", rule, code)
			}
		}
	}
}

func runCorpus(t *testing.T, spec *testutil.Specification, seen *reported) {
	t.Helper()

	var index struct {
		Cases []*conformanceCase `json:"cases"`
	}

	spec.Decode(t, "conformance/cases.json", &index)

	for _, tc := range index.Cases {
		spec.Decode(t, path.Join("conformance", tc.Path, "metadata.json"), tc)

		// internal/document runs these, told the family. Here only the kind
		// would say it, and some of these cases are about a wrong one.
		if tc.Document == "" && (tc.Phase == document.PhaseParser || tc.Phase == document.PhaseStructural) {
			continue
		}

		t.Run(tc.ID, func(t *testing.T) {
			t.Parallel()

			var want []finding
			if tc.Expected == "fail" {
				spec.Decode(t, path.Join("conformance", tc.Path, "diagnostics.json"), &want)
			}

			got := validateOne(t, extract(t, spec, tc))
			seen.add(got)
			expect(t, tc, got, want)
		})
	}
}

func expect(t *testing.T, tc *conformanceCase, got *project.Result, want []finding) {
	t.Helper()

	declared := map[finding]bool{}

	for _, diagnostic := range want {
		if diagnostic.Phase = tc.Phase; tc.Phase != "admission" {
			declared[diagnostic] = false
		}
	}

	for i := range got.Diagnostics {
		// The corpora do not declare the warnings a document brings.
		if got.Diagnostics[i].Severity == document.SeverityWarning {
			continue
		}

		reported := finding{got.Diagnostics[i].Code, got.Diagnostics[i].Phase, got.Diagnostics[i].Pointer}
		if _, expected := declared[reported]; !expected && !slices.Contains(alsoWrong[tc.ID], reported) {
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

	if got.Status != project.StatusIncomplete {
		t.Errorf("the status is %s, not INCOMPLETE", got.Status)
	}

	for _, rule := range tc.Requirements {
		if slices.Contains(deferrable, rule) && !slices.ContainsFunc(got.Deferred, func(d project.Deferred) bool { return d.Rule == rule }) {
			t.Errorf("%s was not deferred in:\n%s", rule, render(t, got))
		}
	}
}

// TestEveryRuleIsRegistered holds each rule to a requirement of a
// specification.
func TestEveryRuleIsRegistered(t *testing.T) {
	t.Parallel()

	registered := map[project.Rule]bool{}

	for file, data := range testutil.LoadSpecPack(t).Files {
		if path.Base(file) != "requirements.json" {
			continue
		}

		var registry struct {
			Requirements []struct {
				ID project.Rule `json:"id"`
			} `json:"requirements"`
		}

		if err := json.Unmarshal(data, &registry); err != nil {
			t.Fatalf("%s: %v", file, err)
		}

		for _, requirement := range registry.Requirements {
			registered[requirement.ID] = true
		}
	}

	for _, rule := range project.Rules() {
		if !registered[rule] {
			t.Errorf("no specification registers %s", rule)
		}
	}
}

// TestProtocolsAreTheVendoredOnes holds the embedded connection protocols to the
// pack they come from.
func TestProtocolsAreTheVendoredOnes(t *testing.T) {
	t.Parallel()

	vendored := 0

	for name, want := range testutil.LoadSpecification(t, "component").Files {
		if path.Dir(name) != "protocols" || path.Base(name) == "categories.json" {
			continue
		}

		vendored++

		got, err := project.ProtocolFiles.ReadFile(name)
		if err != nil {
			t.Errorf("%s is not embedded; copy it from the pack", name)
		} else if !bytes.Equal(got, want) {
			t.Errorf("%s is not the pack's; copy it from there", name)
		}
	}

	embedded, err := project.ProtocolFiles.ReadDir("protocols")
	if err != nil {
		t.Fatal(err)
	}

	if vendored == 0 || len(embedded) != vendored {
		t.Errorf("%d protocols are embedded, and the pack has %d", len(embedded), vendored)
	}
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
