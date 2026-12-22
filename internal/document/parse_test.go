package document_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/document"
)

func parse(t *testing.T, source string) *document.Document {
	t.Helper()

	doc, diagnostics := document.Parse("test.yaml", []byte(source))
	if doc == nil {
		t.Fatalf("%.80q was refused:\n%s", source, render(t, diagnostics))
	}

	if len(diagnostics) > 0 {
		t.Fatalf("%.80q was read with diagnostics:\n%s", source, render(t, diagnostics))
	}

	return doc
}

// TestParseResolvesScalarsByTheCoreSchema covers where YAML 1.2's core schema
// and yaml.v3's own reading differ, beside the plain cases.
func TestParseResolvesScalarsByTheCoreSchema(t *testing.T) {
	t.Parallel()

	for source, want := range map[string]any{
		"null": nil, "~": nil, "NULL": nil, "nULL": "nULL",
		"true": true, "FALSE": false, "tRUE": "tRUE",
		"yes": "yes", "no": "no", "on": "on", "Off": "Off",
		"0": int64(0), "-12": int64(-12), "+12": int64(12), "0777": int64(777),
		"0o17": int64(15), "0x1F": int64(31), "0b11": "0b11", "0o9": "0o9", "1_000": "1_000",
		"1.5": 1.5, ".5": 0.5, "1e-2": 0.01, "5.0": int64(5), "1e3": int64(1000), "1.": int64(1),
		"2026-01-01": "2026-01-01", "12:30:45": "12:30:45", "1.2.3": "1.2.3", "-": []any{nil}, ".": ".",
		"9007199254740991": int64(9007199254740991), "-9007199254740991": int64(-9007199254740991),
		`"5"`: "5", "'true'": "true", `"~"`: "~", "|-\n  5": "5", ">-\n  null": "null",
	} {
		if got := parse(t, source).Value(); !reflect.DeepEqual(got, want) {
			t.Errorf("%q reads as %#v, want %#v", source, got, want)
		}
	}
}

// TestParseAcceptsYAML12 covers what yaml.v3 alone would refuse or change.
func TestParseAcceptsYAML12(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		source string
		want   any
	}{
		"version directive":          {"# a comment\n%YAML 1.2\n---\na: 1\n", map[string]any{"a": int64(1)}},
		"1.1 directive is still 1.2": {"%YAML 1.1\n---\na: yes\n", map[string]any{"a": "yes"}},
		"version in a value":         {"--- |\n  %YAML 1.2\n", "%YAML 1.2\n"},
		"line separator":             {"a: x\u2028y\nb: \"\u2029\"\nc: x\u0085y\n", map[string]any{"a": "x\u2028y", "b": "\u2029", "c": "x\u0085y"}},
		"escaped slash":              {`{"\/a": "\/b\\/"}`, map[string]any{"/a": `/b\/`}},
		"surrogate pair":             {`{"a": "x\ud83d\ude00\/y"}`, map[string]any{"a": "x\U0001F600/y"}},
		"escapes outside quotes":     {"a: '\\/\\ud83d\\ude00'\nb: \\/x\nc: |\n  \\/\n", map[string]any{"a": `\/\ud83d\ude00`, "b": `\/x`, "c": "\\/\n"}},
		"private-use characters":     {"a: \"\uE000\\/\"\n", map[string]any{"a": "\uE000/"}},
		"byte order mark":            {"\uFEFFa: 1\n", map[string]any{"a": int64(1)}},
		"carriage returns":           {"a: |\r\n  x\r\n  y\r\n", map[string]any{"a": "x\ny\n"}},
		"question marks in a flow":   {"a: [/b?c=1, ?d, e?, f ? g, -?]\n", map[string]any{"a": []any{"/b?c=1", "?d", "e?", "f ? g", "-?"}}},
		"colons in a flow":           {"{a: [:80, ::1, b:c], \"d\":\"e\", f: :g}\n", map[string]any{"a": []any{":80", "::1", "b:c"}, "d": "e", "f": ":g"}},
		"explicit keys":              {"? a\n: {? b : 1, ? \"c\" : 2,\n  ? d : 3}\n", map[string]any{"a": map[string]any{"b": int64(1), "c": int64(2), "d": int64(3)}}},
		"document markers":           {"---\na: 1\n...\n# the end\n", map[string]any{"a": int64(1)}},
		"json":                       {"{\n\t\"a\": [1, null, {\"b\": \"\\u00e9\"}]\n}", map[string]any{"a": []any{int64(1), nil, map[string]any{"b": "é"}}}},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if got := parse(t, tt.source).Value(); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %#v, want %#v", got, tt.want)
			}
		})
	}
}

// TestParseRefuses covers each rule of the profile where the corpus has no
// case for it, and the place each is reported at.
func TestParseRefuses(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		source string
		code   document.Code
		at     document.Position
	}{
		"duplicate key":              {"a: 1\nb:\n  c: 1\n  \"c\": 2\n", document.CodeDuplicateKey, document.Position{Line: 4, Column: 3}},
		"anchor":                     {"a: &x 1\n", document.CodeAnchorOrAlias, document.Position{Line: 1, Column: 4}},
		"anchor on a key":            {"&x a: 1\n", document.CodeAnchorOrAlias, document.Position{Line: 1, Column: 1}},
		"alias with no name":         {"a: '*.png'\nb: *.png\n", document.CodeAnchorOrAlias, document.Position{Line: 2}},
		"alias with no anchor":       {"a: x*y\nb: *y\n", document.CodeAnchorOrAlias, document.Position{Line: 2, Column: 4}},
		"merge key":                  {"a:\n  <<: {b: 1}\n", document.CodeMergeKey, document.Position{Line: 2, Column: 3}},
		"quoted merge key":           {"\"<<\": {b: 1}\n", document.CodeMergeKey, document.Position{Line: 1, Column: 1}},
		"custom tag":                 {"a: !secret b\n", document.CodeExplicitTag, document.Position{Line: 1, Column: 4}},
		"non-specific tag":           {"é: [é, ! 5]\n", document.CodeExplicitTag, document.Position{Line: 1, Column: 8}},
		"tag on a mapping":           {"a: !x\n  b: 1\n", document.CodeExplicitTag, document.Position{Line: 1, Column: 4}},
		"boolean key":                {"true: 1\n", document.CodeNonStringKey, document.Position{Line: 1, Column: 1}},
		"empty key":                  {"a: 1\n? \n: b\n", document.CodeNonStringKey, document.Position{Line: 2, Column: 2}},
		"unsafe negative integer":    {"a: -9007199254740992\n", document.CodeInvalidNumber, document.Position{Line: 1, Column: 4}},
		"unsafe whole float":         {"a: 1e20\n", document.CodeInvalidNumber, document.Position{Line: 1, Column: 4}},
		"number past binary64":       {"a: 1e400\n", document.CodeInvalidNumber, document.Position{Line: 1, Column: 4}},
		"infinity":                   {"a: -.inf\n", document.CodeInvalidNumber, document.Position{Line: 1, Column: 4}},
		"not a number":               {"a: .nan\n", document.CodeInvalidNumber, document.Position{Line: 1, Column: 4}},
		"second document, empty":     {"a: 1\n---\n", document.CodeMultipleDocuments, document.Position{Line: 2, Column: 1}},
		"second document, unmarked":  {"a: 1\n...\nb: 1\n", document.CodeMultipleDocuments, document.Position{Line: 3}},
		"text after the document":    {"[a]\n}\n", document.CodeInvalidYAML, document.Position{Line: 2}},
		"unclosed at the end":        {"a:\n  - [b\n", document.CodeInvalidYAML, document.Position{Line: 2}},
		"no document":                {"# only a comment\n", document.CodeInvalidYAML, document.Position{}},
		"control character":          {"a: 1\r\nb: \"\u0001\"\n", document.CodeInvalidYAML, document.Position{Line: 2, Column: 5}},
		"malformed UTF-8":            {"a: 1\nb: é\xff\n", document.CodeInvalidUTF8, document.Position{Line: 2, Column: 5}},
		"syntax error, first line":   {"a: b: c\n", document.CodeInvalidYAML, document.Position{Line: 1}},
		"syntax error, later line":   {"a: 1\nb: c: d\n", document.CodeInvalidYAML, document.Position{Line: 2}},
		"nesting past yaml.v3's own": {strings.Repeat("[", 20_000), document.CodeDepthExceeded, document.Position{Line: 1}},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			doc, diagnostics := document.Parse("test.yaml", []byte(tt.source))
			if doc != nil || len(diagnostics) != 1 {
				t.Fatalf("want one diagnostic and no document, got:\n%s", render(t, diagnostics))
			}

			got := diagnostics[0]
			if got.Code != tt.code || got.Line != tt.at.Line || got.Column != tt.at.Column {
				t.Errorf("got %s at %d:%d, want %s at %d:%d",
					got.Code, got.Line, got.Column, tt.code, tt.at.Line, tt.at.Column)
			}

			if got.Phase != document.PhaseParser || got.Severity != document.SeverityError ||
				got.Pointer != "" || got.File != "test.yaml" || got.Message == "" {
				t.Errorf("the diagnostic is incomplete: %+v", got)
			}
		})
	}
}

// TestParseReportsEveryBrokenRule proves one run finds them all.
func TestParseReportsEveryBrokenRule(t *testing.T) {
	t.Parallel()

	_, diagnostics := document.Parse("", []byte("a: &x 1\nb: !t 2\nb: *x\n1: .inf\n<<: {}\n"))

	var got []document.Code
	for _, diagnostic := range diagnostics {
		got = append(got, diagnostic.Code)
	}

	want := []document.Code{
		document.CodeAnchorOrAlias, document.CodeExplicitTag, document.CodeAnchorOrAlias,
		document.CodeDuplicateKey, document.CodeInvalidNumber, document.CodeNonStringKey, document.CodeMergeKey,
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// TestParseBounds holds each bound to its exact limit: a document at it must be
// accepted, and one past it refused.
func TestParseBounds(t *testing.T) {
	t.Parallel()

	nested := func(levels int) string {
		return strings.Repeat("[", levels) + "1" + strings.Repeat("]", levels)
	}

	padded := func(size int) string {
		const start = "a: 1\n#"

		return start + strings.Repeat("x", size-len(start))
	}

	tests := map[string]struct {
		within, past string
		code         document.Code
	}{
		"size":   {padded(1 << 20), padded(1<<20 + 1), document.CodeDocumentTooLarge},
		"depth":  {nested(64), nested(65), document.CodeDepthExceeded},
		"scalar": {"a: " + strings.Repeat("é", 32<<10), "a: x" + strings.Repeat("é", 32<<10), document.CodeScalarTooLong},
		"key":    {"? " + strings.Repeat("k", 64<<10) + "\n: 1", "? " + strings.Repeat("k", 64<<10+1) + "\n: 1", document.CodeScalarTooLong},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			parse(t, tt.within)

			doc, diagnostics := document.Parse("", []byte(tt.past))
			if doc != nil || len(diagnostics) != 1 || diagnostics[0].Code != tt.code {
				t.Errorf("want one %s, got:\n%s", tt.code, render(t, diagnostics))
			}
		})
	}
}

func TestPosition(t *testing.T) {
	t.Parallel()

	doc := parse(t, strings.Join([]string{
		"# a comment",
		"kind: COMPONENT",
		"spec:",
		"  a/b: {x~y: 1}",
		"  list:",
		"    - one",
		"    - é: 1",
		"      two: 2",
	}, "\n"))

	for pointer, want := range map[string]document.Position{
		"":                  {Line: 2, Column: 1},
		"/kind":             {Line: 2, Column: 1},
		"/spec":             {Line: 3, Column: 1},
		"/spec/a~1b":        {Line: 4, Column: 3},
		"/spec/a~1b/x~0y":   {Line: 4, Column: 9},
		"/spec/list/0":      {Line: 6, Column: 7},
		"/spec/list/1/two":  {Line: 8, Column: 7},
		"/spec/list/2":      {Line: 5, Column: 3},
		"/spec/missing/now": {Line: 3, Column: 1},
	} {
		if got := doc.Position(pointer); got != want {
			t.Errorf("%q is at %v, want %v", pointer, got, want)
		}
	}

	warning := doc.Diagnose("semantic", "WARN_EXAMPLE", "/spec/list", "an example")
	want := document.Diagnostic{
		Code: "WARN_EXAMPLE", Severity: document.SeverityWarning, Phase: "semantic",
		Pointer: "/spec/list", Message: "an example", File: "test.yaml", Line: 5, Column: 3,
	}

	if warning != want {
		t.Errorf("got %+v, want %+v", warning, want)
	}
}

// TestNamesKeepTheirOrder reads the members of an object as they were written,
// which decides which of two that disagree comes second.
func TestNamesKeepTheirOrder(t *testing.T) {
	t.Parallel()

	parsed := parse(t, "z: 1\na/b: {y: 1, x: [{q: 1, p: 2}]}\n")

	for pointer, want := range map[string]string{"": "z a/b", "/a~1b": "y x", "/a~1b/x/0": "q p", "/a~1b/x": "", "/z": "", "/none/at/all": ""} {
		if got := strings.Join(parsed.Names(pointer), " "); got != want {
			t.Errorf("%q holds %q, want %q", pointer, got, want)
		}
	}
}
