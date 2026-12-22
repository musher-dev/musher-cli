package valueschema_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/document"
	"github.com/musher-dev/musher-cli/internal/valueschema"
)

// value reads a value as a document holds it: whole numbers are int64.
func value(t *testing.T, text string) any {
	t.Helper()

	parsed, refused := document.Parse("value.yaml", []byte("value: "+text+"\n"))
	if len(refused) > 0 {
		t.Fatalf("%s: %+v", text, refused)
	}

	return parsed.Value().(map[string]any)["value"]
}

func TestCheck(t *testing.T) {
	t.Parallel()

	deep := `{type: string}`
	for range 16 {
		deep = `{type: array, items: ` + deep + `}`
	}

	for _, schema := range []string{
		`{type: string, minLength: 1, pattern: "^[a-z]{1,1024}$"}`, `{type: "null"}`, `{type: integer, minimum: 1, enum: [1, 2]}`,
		`{type: object, properties: {a: {type: string}}, required: [a], additionalProperties: false}`,
		`{type: object, additionalProperties: {type: string, maxLength: 9}}`, deep,
	} {
		if problem := valueschema.Check(value(t, schema)); problem != nil {
			t.Errorf("%s: %s", schema, problem.Reason)
		}
	}

	for _, schema := range []string{
		`{}`, `text`, `{type: [string]}`, `{type: string, minimum: 1}`, `{type: array}`, `{type: object, properties: {}}`,
		`{type: object, properties: {}, required: [a], additionalProperties: false}`,
		`{type: object, additionalProperties: {type: integer}}`, `{type: array, items: ` + deep + `}`,
		`{type: array, items: {type: object, additionalProperties: {type: string}}}`,
	} {
		if problem := valueschema.Check(value(t, schema)); problem == nil || problem.Pattern {
			t.Errorf("%s: %+v", schema, problem)
		}
	}
}

// TestPatterns holds the profile of COMP-VAL-007, and what ECMA-262 refuses that
// Go takes.
func TestPatterns(t *testing.T) {
	t.Parallel()

	for pattern, allowed := range map[string]bool{
		`abc`: true, `^a+$`: true, `^[^\s]{3,}$`: true, `^\u{e9}?$`: true, `^\/\-?$`: false, `^[a\-z]*$`: true, `^\d\.\d+$`: true,
		`a+`: false, `^a+b+$`: false, `(a)`: false, `a|b`: false, `^\1$`: false, `^\p{L}$`: false, `\bword`: false, "é": false,
		`^a{1,2000}$`: false, `^a]$`: false, `^a}$`: false, `^{2}$`: false, `^+$`: false, `^a{,3}$`: false, `^\a$`: false, `^\Qa$`: false,
		`^[$`: false, `^a{3,1}$`: false, `[+*?{2}]+`: false, `^[+*?{2}]+$`: true, strings.Repeat("a", 257): false,
	} {
		problem := valueschema.Check(map[string]any{"type": "string", "pattern": pattern})
		if (problem == nil) != allowed || problem != nil && !problem.Pattern {
			t.Errorf("%s: %+v, want it allowed: %v", pattern, problem, allowed)
		}
	}
}

func TestFits(t *testing.T) {
	t.Parallel()

	entries := `{type: object, additionalProperties: {type: string}}`

	for _, tt := range []struct {
		schema, value string
		fits          bool
	}{
		{`{type: integer}`, `8.0`, true},
		{`{type: integer}`, `8.5`, false},
		{`{type: integer}`, `"8"`, false},
		{`{type: number}`, `8`, true},
		{`{type: "null"}`, `null`, true},
		{`{type: string, minLength: 2}`, `é`, false},
		{`{type: string, pattern: "^a$"}`, `b`, false},
		{`{type: array, items: {type: string}, uniqueItems: true}`, `[a, a]`, false},
		{`{type: array, items: {type: string, enum: [a]}}`, `[a, b]`, false},
		{`{type: number, exclusiveMinimum: 1}`, `1`, false},
		{`{type: string, minimum: 1}`, `a`, false},
		{entries, `{A_1: x}`, true},
		{entries, `{1A: x}`, false},
		{entries, `{A: 1}`, false},
		{entries, `[]`, false},
	} {
		if got := valueschema.Fits(value(t, tt.schema), value(t, tt.value)); got != tt.fits {
			t.Errorf("%s takes %s: %v, want %v", tt.schema, tt.value, got, tt.fits)
		}
	}

	large := map[string]any{}
	for i := range 65 {
		large["A"+strings.Repeat("B", i)] = "x"
	}

	if valueschema.Fits(value(t, entries), large) || valueschema.Fits(value(t, entries), map[string]any{"A": strings.Repeat("x", 16385)}) {
		t.Error("an entry map past its bounds fits")
	}
}

func TestConflicts(t *testing.T) {
	t.Parallel()

	object := func(properties, required string) string {
		return `{type: object, properties: ` + properties + `, required: ` + required + `, additionalProperties: false}`
	}

	for _, tt := range []struct {
		schemas []string
		want    []string
	}{
		{[]string{`{type: string}`, `{type: string, minLength: 3}`}, nil},
		{[]string{`{type: string}`, `{type: integer}`}, []string{"type"}},
		{[]string{`{type: number, maximum: 1.5}`, `{type: integer, minimum: 1}`}, nil},
		{[]string{`{type: number, maximum: 1.5}`, `{type: integer, exclusiveMinimum: 1}`}, []string{"exclusiveMinimum", "maximum"}},
		{[]string{`{type: number, maximum: 1}`, `{type: number, exclusiveMinimum: 1}`}, []string{"exclusiveMinimum", "maximum"}},
		{[]string{`{type: number, maximum: 1}`, `{type: number, minimum: 1}`}, nil},
		{[]string{`{type: string, minLength: 9}`, `{type: string, maxLength: 8}`}, []string{"maxLength", "minLength"}},
		{[]string{`{type: string, enum: [a, b]}`, `{type: string, enum: [b, c]}`}, nil},
		{[]string{`{type: string, enum: [a]}`, `{type: string, enum: [b]}`}, []string{"enum"}},
		{[]string{`{type: string, enum: [a]}`, `{type: string, pattern: "^b"}`}, []string{"enum"}},
		{[]string{`{type: string, pattern: "^a"}`, `{type: string, pattern: "^b"}`}, nil},
		{[]string{`{type: array, items: {type: string}}`, `{type: array, items: {type: integer}}`}, nil},
		{[]string{`{type: array, items: {type: string}, minItems: 1}`, `{type: array, items: {type: integer}}`}, []string{"items/type"}},
		{[]string{`{type: array, items: {type: string}, minItems: 2}`, `{type: array, items: {type: string}, maxItems: 1}`}, []string{"maxItems", "minItems"}},
		{[]string{object(`{a: {type: string}}`, `[a]`), object(`{b: {type: string}}`, `[]`)}, []string{"properties", "required"}},
		{[]string{object(`{a: {type: string}}`, `[]`), object(`{b: {type: string}}`, `[]`)}, nil},
		{[]string{object(`{a: {type: string}}`, `[a]`), object(`{a: {type: integer}}`, `[]`)}, []string{"properties/a/type"}},
		{[]string{object(`{a-b: {type: string}}`, `[a-b]`), `{type: object, additionalProperties: {type: string}}`}, []string{"additionalProperties", "required"}},
		{[]string{object(`{a: {type: integer}}`, `[a]`), `{type: object, additionalProperties: {type: string}}`}, []string{"properties/a/type"}},
	} {
		schemas := make([]any, 0, len(tt.schemas))
		for _, schema := range tt.schemas {
			schemas = append(schemas, value(t, schema))
		}

		for range 2 {
			if got := valueschema.Conflicts(schemas); !slices.Equal(got, tt.want) {
				t.Errorf("%v: %v, want %v", tt.schemas, got, tt.want)
			}

			slices.Reverse(schemas)
		}
	}
}

func TestSame(t *testing.T) {
	t.Parallel()

	one := value(t, `{type: object, properties: {enum: {type: string, enum: [a, b]}, c: {type: string}}, required: [enum, c]}`)
	other := value(t, `{required: [c, enum], type: object, properties: {c: {type: string}, enum: {enum: [b, a], type: string}}}`)

	if !valueschema.Same(one, other) {
		t.Error("the order of a mapping or a set told two schemas apart")
	}

	if valueschema.Same(value(t, `[1, 2]`), value(t, `[2, 1]`)) || valueschema.Same(value(t, `1`), value(t, `"1"`)) {
		t.Error("two different values are the same")
	}
}

func TestGenerators(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		generator, schema string
		length            int64
		want              []string
	}{
		{`{}`, `{type: string, minLength: 64, maxLength: 64}`, 64, nil},
		{`{}`, `{type: string, maxLength: 63}`, 64, []string{"maxLength"}},
		{`{byteLength: 16}`, `{type: string, minLength: 33}`, 32, []string{"minLength"}},
		{`{}`, `{type: string, enum: [a]}`, 64, []string{"enum"}},
		{`{}`, `{type: integer}`, 64, []string{"type"}},
		{`{}`, `{type: string, pattern: "^[0-9a-f]{64}$"}`, 64, nil},
		{`{}`, `{type: string, pattern: "^[a-f]"}`, 64, []string{"pattern"}},
		{`{}`, `{type: string, pattern: "^[0-9a-f]+$"}`, 64, nil},
		{`{}`, `{type: string, pattern: "^[0-9a-f]{65,}$"}`, 64, []string{"pattern"}},
		{`{}`, `{type: string, pattern: "f"}`, 64, []string{"pattern"}},
		{`{}`, `{type: string, pattern: "[0-9a-f]"}`, 64, nil},
		{`{byteLength: 16, encoding: BASE64}`, `{type: string, pattern: "^[A-Za-z0-9+/]*==$"}`, 24, nil},
		{`{byteLength: 18, encoding: BASE64}`, `{type: string, pattern: "=$"}`, 24, []string{"pattern"}},
		{`{byteLength: 16, encoding: BASE64URL}`, `{type: string, pattern: "^[A-Za-z0-9_-]{22}$"}`, 22, nil},
		{`{byteLength: 16, encoding: BASE64URL}`, `{type: string, pattern: "^[A-Za-z0-9]*$"}`, 22, []string{"pattern"}},
	} {
		generator := value(t, tt.generator)
		if got := valueschema.GeneratedLength(generator); got != tt.length {
			t.Errorf("%s: %d characters, want %d", tt.generator, got, tt.length)
		}

		if got := valueschema.GeneratorConflicts(generator, value(t, tt.schema)); !slices.Equal(got, tt.want) {
			t.Errorf("%s into %s: %v, want %v", tt.generator, tt.schema, got, tt.want)
		}
	}
}

func TestSupplies(t *testing.T) {
	t.Parallel()

	var integer, number any
	if json.Unmarshal([]byte(`{"type":"integer"}`), &integer) != nil || json.Unmarshal([]byte(`{"type":"number"}`), &number) != nil {
		t.Fatal("not JSON")
	}

	if !valueschema.Supplies(integer, number) || valueschema.Supplies(number, integer) {
		t.Error("an integer is a number, and not the other way round")
	}
}
