package document_test

import (
	"cmp"
	"encoding/json"
	"slices"
	"testing"

	"github.com/musher-dev/musher-cli/internal/document"
	"github.com/musher-dev/musher-cli/internal/testutil"
)

// coreFamily is the release with a parser corpus and no schema.
const coreFamily = "core"

// conformanceCase is a case of a family's corpus, in the format of
// docs/conformance.md in the specifications repository.
type conformanceCase struct {
	ID       string         `json:"id"`
	Phase    document.Phase `json:"phase"`
	Path     string         `json:"path"`
	Expected string         `json:"expected"`
	// Document is the case's document under tree/. A case with no tree has a
	// case.yaml.
	Document string `json:"document"`

	source []byte
	want   []expectedDiagnostic
}

type expectedDiagnostic struct {
	Code     document.Code     `json:"code"`
	Pointer  string            `json:"path"`
	Severity document.Severity `json:"severity"`
}

// loadCases reads a release's corpus through its index, which is what decides
// that a case exists.
func loadCases(t *testing.T, rel *testutil.SpecRelease) []*conformanceCase {
	t.Helper()

	var index struct {
		Family string             `json:"family"`
		Cases  []*conformanceCase `json:"cases"`
	}

	rel.Decode(t, "conformance/cases.json", &index)

	if index.Family != rel.Family() || len(index.Cases) == 0 {
		t.Fatalf("%s indexes %d cases of %q", rel.Tag, len(index.Cases), index.Family)
	}

	for _, tc := range index.Cases {
		directory := "conformance/" + tc.Path

		rel.Decode(t, directory+"/metadata.json", tc)

		file := directory + "/case.yaml"
		if tc.Document != "" {
			file = directory + "/tree/" + tc.Document
		}

		source, ok := rel.Files[file]
		if !ok {
			t.Fatalf("%s holds no %s", rel.Archive.Path, file)
		}

		tc.source = source

		if tc.Expected == "fail" {
			rel.Decode(t, directory+"/diagnostics.json", &tc.want)
		}
	}

	return index.Cases
}

// check runs the phases this package has, in order, for as far as a case goes.
func check(t *testing.T, family string, tc *conformanceCase) []document.Diagnostic {
	t.Helper()

	doc, diagnostics := document.Parse(tc.ID, tc.source)
	if doc == nil || family == coreFamily {
		return diagnostics
	}

	diagnostics, err := doc.ValidateStructure(document.Family(family))
	if err != nil {
		t.Fatal(err)
	}

	return diagnostics
}

// TestConformance runs every document case of core's corpus and of each family
// this package has a schema for. A desk release has none: the CLI reads the
// worklist cases it holds, not desk documents. A parser
// or structural case must be accepted, or refused in its phase with each
// diagnostic it declares. A case of a later phase must reach that phase: this
// package decides nothing else about it.
func TestConformance(t *testing.T) {
	t.Parallel()

	for _, rel := range testutil.LoadSpecReleases(t) {
		if rel.Schema == nil && rel.Family() != coreFamily {
			continue
		}

		t.Run(rel.Family(), func(t *testing.T) {
			t.Parallel()

			for _, tc := range loadCases(t, rel) {
				t.Run(tc.ID, func(t *testing.T) {
					t.Parallel()

					got := check(t, rel.Family(), tc)
					ours := tc.Phase == document.PhaseParser || tc.Phase == document.PhaseStructural

					if !ours || tc.Expected != "fail" {
						if len(got) > 0 {
							t.Fatalf("a document that passes these phases was refused:\n%s", render(t, got))
						}

						return
					}

					expectRefusal(t, tc, got)
				})
			}
		})
	}
}

func expectRefusal(t *testing.T, tc *conformanceCase, got []document.Diagnostic) {
	t.Helper()

	if len(tc.want) == 0 {
		t.Fatal("the case declares no diagnostics")
	}

	for _, want := range tc.want {
		severity := cmp.Or(want.Severity, document.SeverityError)

		if !slices.ContainsFunc(got, func(d document.Diagnostic) bool {
			return d.Code == want.Code && d.Pointer == want.Pointer && d.Severity == severity
		}) {
			t.Errorf("no %s %s at %q in:\n%s", severity, want.Code, want.Pointer, render(t, got))
		}
	}

	for _, diagnostic := range got {
		if diagnostic.Phase != tc.Phase {
			t.Errorf("%s was reported in the %s phase, not %s", diagnostic.Code, diagnostic.Phase, tc.Phase)
		}
	}
}

func render(t *testing.T, diagnostics []document.Diagnostic) string {
	t.Helper()

	text, err := json.MarshalIndent(diagnostics, "", "  ")
	if err != nil {
		t.Fatal(err)
	}

	return string(text)
}

// TestCodesAreRegistered holds every code this package reports to core's
// registry, under the phase it is reported in.
func TestCodesAreRegistered(t *testing.T) {
	t.Parallel()

	releases := testutil.LoadSpecReleases(t)

	core := releases[slices.IndexFunc(releases, func(r *testutil.SpecRelease) bool { return r.Family() == coreFamily })]

	var registry struct {
		Diagnostics []struct {
			Code   document.Code    `json:"code"`
			Phases []document.Phase `json:"phases"`
		} `json:"diagnostics"`
	}

	core.Decode(t, "registry/diagnostics.json", &registry)

	phases := map[document.Code][]document.Phase{}
	for _, entry := range registry.Diagnostics {
		phases[entry.Code] = entry.Phases
	}

	for phase, codes := range map[document.Phase][]document.Code{
		document.PhaseParser: {
			document.CodeInvalidUTF8, document.CodeInvalidYAML, document.CodeMultipleDocuments,
			document.CodeNonStringKey, document.CodeDuplicateKey, document.CodeAnchorOrAlias,
			document.CodeMergeKey, document.CodeExplicitTag, document.CodeInvalidNumber,
			document.CodeDocumentTooLarge, document.CodeDepthExceeded, document.CodeScalarTooLong,
		},
		document.PhaseStructural: {
			document.CodeMissingField, document.CodeUnknownField, document.CodeInvalidType,
			document.CodeInvalidValue, document.CodeWrongKind, document.CodeUnsupportedSpecVersion,
		},
	} {
		for _, code := range codes {
			if !slices.Contains(phases[code], phase) {
				t.Errorf("core registers %s for %v, not %s", code, phases[code], phase)
			}
		}

		registered := 0

		for _, in := range phases {
			if slices.Contains(in, phase) {
				registered++
			}
		}

		if registered != len(codes) {
			t.Errorf("core registers %d codes for the %s phase, this package has %d", registered, phase, len(codes))
		}
	}
}
