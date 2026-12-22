package document_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/document"
	"github.com/musher-dev/musher-cli/internal/testutil"
)

const component = `specVersion: v2
kind: COMPONENT
metadata:
  revision: 1
  description: A static web server.
spec:
  type: SERVICE
  workload:
    source:
      image: nginx:1.29.4-alpine
    endpoints:
      web:
        targetPort: 8080
        protocol: HTTP
`

// TestStructuralDiagnosticsPointAtTheMistake covers what the corpus does not
// pin: the line and column each kind of mistake is reported at.
func TestStructuralDiagnosticsPointAtTheMistake(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		old, changed string
		want         document.Diagnostic
	}{
		"unknown field": {
			"    source:\n", "    sorce: {}\n    source:\n",
			document.Diagnostic{Code: document.CodeUnknownField, Pointer: "/spec/workload", Message: `"sorce"`, Line: 9, Column: 5},
		},
		"missing field": {
			"  revision: 1\n", "",
			document.Diagnostic{Code: document.CodeMissingField, Pointer: "/metadata", Message: `"revision"`, Line: 3, Column: 1},
		},
		"refused name": {
			"      web:\n", "      Web_1:\n",
			document.Diagnostic{Code: document.CodeInvalidValue, Pointer: "/spec/workload/endpoints", Message: `"Web_1"`, Line: 12, Column: 7},
		},
		"wrong type": {
			"revision: 1", "revision: one",
			document.Diagnostic{Code: document.CodeInvalidType, Pointer: "/metadata/revision", Message: "must be integer, not string", Line: 4, Column: 3},
		},
		"wrong kind": {
			"kind: COMPONENT", "kind: BLUEPRINT",
			document.Diagnostic{Code: document.CodeWrongKind, Pointer: "/kind", Message: "must be COMPONENT", Line: 2, Column: 1},
		},
		"unsupported version": {
			"specVersion: v2", "specVersion: v1",
			document.Diagnostic{Code: document.CodeUnsupportedSpecVersion, Pointer: "/specVersion", Message: "must be v2", Line: 1, Column: 1},
		},
		"number out of range": {
			"targetPort: 8080", "targetPort: 80800",
			document.Diagnostic{Code: document.CodeInvalidValue, Pointer: "/spec/workload/endpoints/web/targetPort", Message: "must be at most 65535", Line: 13, Column: 9},
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			doc := parse(t, strings.Replace(component, tt.old, tt.changed, 1))

			diagnostics, err := doc.ValidateStructure(document.Component)
			if err != nil {
				t.Fatal(err)
			}

			if len(diagnostics) != 1 {
				t.Fatalf("want one diagnostic, got:\n%s", render(t, diagnostics))
			}

			got := diagnostics[0]
			if !strings.Contains(got.Message, tt.want.Message) {
				t.Errorf("the message is %q, want it to contain %q", got.Message, tt.want.Message)
			}

			tt.want.Message = got.Message
			tt.want.Phase = document.PhaseStructural
			tt.want.Severity = document.SeverityError
			tt.want.File = "test.yaml"

			if got != tt.want {
				t.Errorf("got  %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

// TestUnknownFieldNamesTheRelease follows core v2 §3: a field from a newer
// release looks like a typo, so the message says which release refused it.
func TestUnknownFieldNamesTheRelease(t *testing.T) {
	t.Parallel()

	for _, family := range document.Families() {
		diagnostics, err := parse(t, "nope: 1\n").ValidateStructure(family)
		if err != nil {
			t.Fatal(err)
		}

		var release string

		for _, rel := range testutil.LoadSpecReleases(t) {
			if rel.Family() == string(family) {
				release = string(family) + " v" + rel.Version
			}
		}

		if text := render(t, diagnostics); !strings.Contains(text, release+" does not define it") {
			t.Errorf("no diagnostic names %s:\n%s", release, text)
		}
	}
}

// TestDiagnosticsNeverQuoteAValue guards core v2 §7: a value may be a secret.
func TestDiagnosticsNeverQuoteAValue(t *testing.T) {
	t.Parallel()

	const secret = "hunter2 hunter2"

	for _, field := range []string{
		"specVersion: v2", "kind: COMPONENT", "revision: 1", "type: SERVICE",
		"image: nginx:1.29.4-alpine", "targetPort: 8080", "protocol: HTTP",
	} {
		name, _, _ := strings.Cut(field, ":")
		doc := parse(t, strings.Replace(component, field, name+": "+secret, 1))

		diagnostics, err := doc.ValidateStructure(document.Component)
		if err != nil {
			t.Fatal(err)
		}

		if text := render(t, diagnostics); len(diagnostics) == 0 || strings.Contains(text, "hunter2") {
			t.Errorf("%s reports:\n%s", name, text)
		}
	}
}

// TestATypeMistakeInAListedValueIsBoth holds the pair of diagnostics the
// corpora declare: the wrong type, and not a value the schema lists.
func TestATypeMistakeInAListedValueIsBoth(t *testing.T) {
	t.Parallel()

	for field, want := range map[string]document.Code{
		"specVersion: v2": document.CodeUnsupportedSpecVersion,
		"kind: COMPONENT": document.CodeWrongKind,
		"protocol: HTTP":  document.CodeInvalidValue,
	} {
		name, _, _ := strings.Cut(field, ":")
		doc := parse(t, strings.Replace(component, field, name+": 5", 1))

		diagnostics, err := doc.ValidateStructure(document.Component)
		if err != nil {
			t.Fatal(err)
		}

		codes := make([]document.Code, len(diagnostics))
		for i, diagnostic := range diagnostics {
			codes[i] = diagnostic.Code
		}

		if !slices.Contains(codes, document.CodeInvalidType) || !slices.Contains(codes, want) {
			t.Errorf("%s: 5 reports %v, want %s and %s", name, codes, document.CodeInvalidType, want)
		}
	}
}

func TestValidateStructureNeedsAKnownFamily(t *testing.T) {
	t.Parallel()

	if _, err := parse(t, component).ValidateStructure("desk"); err == nil || !strings.Contains(err.Error(), `"desk"`) {
		t.Errorf("got %v, want an error naming the family", err)
	}
}
