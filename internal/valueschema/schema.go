// Package valueschema reads the value schemas of component v2 §6.3: the small
// part of JSON Schema that an input or an output declares its values with.
//
// It decides whether a schema is one, whether a value fits it, and, for
// blueprint v2 §5.1, whether several schemas have a value in common and whether
// a generator can produce one that fails.
package valueschema

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/musher-dev/musher-cli/internal/document"
)

// The logical types.
const (
	typeString  = "string"
	typeInteger = "integer"
	typeNumber  = "number"
	typeArray   = "array"
	typeObject  = "object"
)

// The keywords this package reads.
const (
	keyType                 = "type"
	keyEnum                 = "enum"
	keyPattern              = "pattern"
	keyItems                = "items"
	keyProperties           = "properties"
	keyRequired             = "required"
	keyAdditionalProperties = "additionalProperties"
	keyMinLength            = "minLength"
	keyMaxLength            = "maxLength"
	keyMinItems             = "minItems"
	keyMaxItems             = "maxItems"
)

// maxDepth is how deep schemas nest (COMP-VAL-003).
const maxDepth = 16

// The bounds of an entry map's value (COMP-ENVFROM-003).
const (
	maxEntries    = 64
	maxEntryBytes = 16384
)

// entryName is the grammar of an environment variable's name (COMP-ENVVAR-004).
var entryName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,127}$`)

var numericKeywords = []string{"minimum", "maximum", "exclusiveMinimum", "exclusiveMaximum"}

// keywords are those each type has beside type and enum.
var keywords = map[string][]string{
	typeString:  {keyMinLength, keyMaxLength, keyPattern},
	typeInteger: numericKeywords,
	typeNumber:  numericKeywords,
	"boolean":   nil,
	"null":      nil,
	typeArray:   {keyItems, keyMinItems, keyMaxItems, "uniqueItems"},
	typeObject:  {keyProperties, keyRequired, keyAdditionalProperties},
}

// Problem is why a schema is not a value schema.
type Problem struct {
	// Pattern says that a pattern is outside the profile of COMP-VAL-007. Every
	// other problem is one of COMP-VAL-003.
	Pattern bool
	Reason  string
}

// Check finds the first problem of a value schema, or nil when it has none.
func Check(schema any) *Problem {
	if IsEntryMap(schema) {
		values := member(schema, keyAdditionalProperties)
		if Type(values) != typeString {
			return &Problem{Reason: "an entry map's values must be strings"}
		}

		return check(values, 1)
	}

	if problem := check(schema, 0); problem != nil {
		return problem
	}

	if _, err := compile(schema); err != nil {
		return &Problem{Reason: "its constraints are not valid"}
	}

	return nil
}

func check(schema any, depth int) *Problem {
	object, isObject := schema.(map[string]any)
	name := Type(schema)
	own, known := keywords[name]

	if !isObject || !known {
		return &Problem{Reason: "it does not declare a logical type"}
	}

	if depth > maxDepth {
		return &Problem{Reason: "it nests deeper than " + strconv.Itoa(maxDepth) + " levels"}
	}

	for keyword := range object {
		if keyword != keyType && keyword != keyEnum && !slices.Contains(own, keyword) {
			return &Problem{Reason: "it has a keyword its type does not take"}
		}
	}

	if pattern, stated := object[keyPattern].(string); stated && !portable(pattern) {
		return &Problem{Pattern: true, Reason: "its pattern is outside what a value schema may use: " +
			"printable ASCII without groups, alternation or backreferences, and at most one quantifier, after a leading ^"}
	}

	switch name {
	case typeArray:
		return check(object[keyItems], depth+1)
	case typeObject:
		return checkObject(object, depth)
	default:
		return nil
	}
}

func checkObject(object map[string]any, depth int) *Problem {
	properties, declared := object[keyProperties].(map[string]any)
	if !declared || object[keyAdditionalProperties] != false {
		return &Problem{Reason: "an object must declare its properties and allow no others"}
	}

	for _, property := range properties {
		if problem := check(property, depth+1); problem != nil {
			return problem
		}
	}

	for _, name := range list(object, keyRequired) {
		text, isText := name.(string)
		if _, named := properties[text]; !isText || !named {
			return &Problem{Reason: "it requires a property it does not declare"}
		}
	}

	return nil
}

var (
	patternAtom       = regexp.MustCompile(`\\.|\[(?:\\.|[^\]\\])*\]`)
	patternQuantifier = regexp.MustCompile(`[*+?]|\{\d+(?:,\d*)?\}`)
	patternNumber     = regexp.MustCompile(`\d+`)
	patternCodePoint  = regexp.MustCompile(`^u\{[0-9a-fA-F]+\}`)
	patternReference  = regexp.MustCompile(`\\[1-9pPkKbB]`)
)

// portable says whether a pattern is in the profile of COMP-VAL-007.
func portable(pattern string) bool {
	const maxPattern, maxBound = 256, 1024

	if len(pattern) > maxPattern || strings.ContainsAny(pattern, "()|") || patternReference.MatchString(pattern) {
		return false
	}

	if strings.ContainsFunc(pattern, func(char rune) bool { return char < ' ' || char > '~' }) {
		return false
	}

	quantifiers := patternQuantifier.FindAllString(patternAtom.ReplaceAllString(pattern, "x"), -1)
	if len(quantifiers) > 1 || len(quantifiers) == 1 && !strings.HasPrefix(pattern, "^") {
		return false
	}

	for _, quantifier := range quantifiers {
		for _, bound := range patternNumber.FindAllString(quantifier, -1) {
			if number, err := strconv.Atoi(bound); err != nil || number > maxBound {
				return false
			}
		}
	}

	_, err := document.CompilePattern(pattern)

	return err == nil && wellFormed(pattern)
}

// wellFormed says whether ECMA-262 takes a pattern in its Unicode mode, where Go
// is looser: Go takes any escaped punctuation, and a lone bracket or brace as
// itself. The pattern compiles, so what both refuse is not looked for.
func wellFormed(pattern string) bool {
	const syntax = `^$\.*+?()[]{}|/`

	inClass, quantifiable := false, false

	for i := 0; i < len(pattern); i++ {
		char := pattern[i]

		switch {
		case char == '\\':
			i++

			escaped := pattern[i]
			if !strings.ContainsRune(syntax+"dDsSwWtnvfrcxu0", rune(escaped)) && (!inClass || escaped != '-') {
				return false
			}

			if point := patternCodePoint.FindString(pattern[i:]); point != "" {
				i += len(point) - 1
			}

			quantifiable = true
		case inClass:
			inClass = char != ']'
		case char == '[':
			inClass, quantifiable = true, true
		case char == ']', char == '}':
			return false
		case char == '{':
			length := len(patternQuantifier.FindString(pattern[i:]))
			if !quantifiable || length < 2 || pattern[i+length-1] != '}' {
				return false
			}

			i += length - 1
			quantifiable = false
		case strings.IndexByte("*+?", char) >= 0:
			if !quantifiable {
				return false
			}

			quantifiable = false
		default:
			quantifiable = char != '^' && char != '$'
		}
	}

	return true
}

// compile makes a validator of a schema that passed check.
func compile(schema any) (*jsonschema.Schema, error) {
	const location = "value.schema.json"

	compiler := jsonschema.NewCompiler()
	compiler.UseRegexpEngine(document.CompilePattern)

	if err := compiler.AddResource(location, schema); err != nil {
		return nil, err //nolint:wrapcheck // only whether it failed is read
	}

	return compiler.Compile(location) //nolint:wrapcheck // see above
}

// Fits says whether a value satisfies a schema. None fits a schema with a
// problem.
func Fits(schema, value any) bool {
	if Check(schema) != nil || IsEntryMap(schema) && !entriesFit(value) {
		return false
	}

	compiled, err := compile(schema)

	return err == nil && compiled.Validate(value) == nil
}

// IsEntryMap says whether a schema is an entry map, the one open object
// (COMP-ENVFROM-002).
func IsEntryMap(schema any) bool {
	object, _ := schema.(map[string]any) //nolint:errcheck // a nil map holds nothing
	_, open := object[keyAdditionalProperties].(map[string]any)

	return open && object[keyType] == typeObject && len(object) == len([]string{keyType, keyAdditionalProperties})
}

func entriesFit(value any) bool {
	entries, isObject := value.(map[string]any)
	if !isObject || len(entries) > maxEntries {
		return false
	}

	for name, entry := range entries {
		text, isText := entry.(string)
		if !isText || len(text) > maxEntryBytes || !entryName.MatchString(name) {
			return false
		}
	}

	return true
}

// Type is a schema's logical type, or "" when it states none.
func Type(schema any) string {
	name, _ := member(schema, keyType).(string) //nolint:errcheck // "" when it states none

	return name
}

// Supplies says whether a value of one schema can go where another is declared,
// by logical type alone (COMP-OUT-002, BP-PARAM-008).
func Supplies(from, into any) bool {
	return Type(from) == Type(into) || Type(from) == typeInteger && Type(into) == typeNumber
}

func member(value any, name string) any {
	object, _ := value.(map[string]any) //nolint:errcheck // a nil map holds nothing

	return object[name]
}

func list(value any, name string) []any {
	members, _ := member(value, name).([]any) //nolint:errcheck // nil when there is none

	return members
}
