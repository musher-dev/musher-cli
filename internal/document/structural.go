package document

import (
	"cmp"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"

	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// ValidateStructure checks a document against its family's released schema, the
// structural phase. It returns no diagnostics for a document that passes, and
// an error only when this package has no usable schema for the family.
func (d *Document) ValidateStructure(family Family) ([]Diagnostic, error) {
	load, known := schemas[family]
	if !known {
		return nil, clierrors.Errorf("there is no schema for the family %q", family)
	}

	schema, err := load()
	if err != nil {
		return nil, err
	}

	err = schema.Validate(d.Value())
	if err == nil {
		return nil, nil
	}

	var invalid *jsonschema.ValidationError
	if !errors.As(err, &invalid) {
		return nil, clierrors.Errorf("check the document against %s: %w", schema.release, err)
	}

	report := &structuralReport{doc: d, schema: schema}
	report.add(invalid)

	// The library walks objects in no fixed order.
	slices.SortFunc(report.found, func(a, b Diagnostic) int {
		return cmp.Or(
			cmp.Compare(a.Line, b.Line), cmp.Compare(a.Column, b.Column),
			cmp.Compare(a.Pointer, b.Pointer), cmp.Compare(a.Code, b.Code), cmp.Compare(a.Message, b.Message),
		)
	})

	return slices.Compact(report.found), nil
}

type structuralReport struct {
	doc    *Document
	schema *familySchema
	found  []Diagnostic
}

// add records an error of the schema library and everything under it.
func (r *structuralReport) add(invalid *jsonschema.ValidationError) {
	where := invalid.InstanceLocation

	switch rule := invalid.ErrorKind.(type) {
	case *kind.Schema, *kind.Group, *kind.Reference, *kind.AllOf:
		// These only hold the errors under them.
	case *kind.PropertyNames:
		// Reported by the propertyNames vocabulary, with its place.
		return
	case *kind.Required:
		r.missing(where, rule.Missing, "")
	case *kind.DependentRequired:
		r.missing(where, rule.Missing, fmt.Sprintf(", which %q needs", rule.Prop))
	case *kind.AdditionalProperties:
		for _, name := range rule.Properties {
			r.report(CodeUnknownField, where, r.placeOf(where, name),
				fmt.Sprintf("unknown field %q: %s does not define it", name, r.schema.release))
		}
	case *refusedName:
		r.report(CodeInvalidValue, where, r.placeOf(where, rule.Property),
			fmt.Sprintf("the name %q is not one %s allows here", rule.Property, r.schema.release))
	case *kind.Type:
		r.report(CodeInvalidType, where, r.doc.locate(where),
			fmt.Sprintf("must be %s, not %s", alternatives(rule.Want), rule.Got))
		// The library stops here. A value of another type is not one the schema
		// lists either, and the corpora declare that as well.
		r.unlisted(where, r.schema.keywords(invalid.SchemaURL))
	case *kind.Enum:
		r.refused(where, "specVersion", CodeUnsupportedSpecVersion, rule.Want)
	case *kind.Const:
		r.refused(where, "kind", CodeWrongKind, []any{rule.Want})
	case *brokenCondition:
		r.report(CodeInvalidValue, where, r.doc.locate(where), "its fields do not go together: one needs or rules out another")
	default:
		r.report(CodeInvalidValue, where, r.doc.locate(where), constraint(rule))
	}

	for _, cause := range invalid.Causes {
		r.add(cause)
	}
}

func (r *structuralReport) report(code Code, where []string, place Position, message string) {
	r.found = append(r.found, r.doc.diagnose(PhaseStructural, code, joinPointer(where), message, place))
}

func (r *structuralReport) missing(where, names []string, reason string) {
	for _, name := range names {
		r.report(CodeMissingField, where, r.doc.locate(where), fmt.Sprintf("missing field %q%s", name, reason))
	}
}

// placeOf is the place of a member of the object at a location.
func (r *structuralReport) placeOf(where []string, name string) Position {
	return r.doc.locate(append(slices.Clone(where), name))
}

// unlisted reports a value against the const or enum of a subschema.
func (r *structuralReport) unlisted(where []string, keywords map[string]any) {
	if want, used := keywords["const"]; used {
		r.refused(where, "kind", CodeWrongKind, []any{want})
	}

	if want, isList := keywords["enum"].([]any); isList {
		r.refused(where, "specVersion", CodeUnsupportedSpecVersion, want)
	}
}

// refused reports a value that is not one of those wanted. The envelope's
// discriminators each have a code of their own.
func (r *structuralReport) refused(where []string, discriminator string, own Code, want []any) {
	code := CodeInvalidValue
	if len(where) == 1 && where[0] == discriminator {
		code = own
	}

	r.report(code, where, r.doc.locate(where), "must be "+alternatives(want))
}

// alternatives lists what a schema allows. It is given only values the schema
// holds, never the document's.
func alternatives[T any](allowed []T) string {
	written := make([]string, len(allowed))
	for i, value := range allowed {
		written[i] = fmt.Sprint(value)
	}

	if len(written) < 2 {
		return strings.Join(written, "")
	}

	last := len(written) - 1

	return strings.Join(written[:last], ", ") + " or " + written[last]
}

// constraint says which limit a value breaks, without quoting the value.
func constraint(rule jsonschema.ErrorKind) string {
	switch rule := rule.(type) {
	case *kind.Pattern:
		return "must match the pattern " + rule.Want
	case *kind.MinLength:
		return fmt.Sprintf("must be at least %d characters long, not %d", rule.Want, rule.Got)
	case *kind.MaxLength:
		return fmt.Sprintf("must be at most %d characters long, not %d", rule.Want, rule.Got)
	case *kind.Minimum:
		return "must be at least " + decimal(rule.Want)
	case *kind.Maximum:
		return "must be at most " + decimal(rule.Want)
	case *kind.ExclusiveMinimum:
		return "must be more than " + decimal(rule.Want)
	case *kind.ExclusiveMaximum:
		return "must be less than " + decimal(rule.Want)
	case *kind.MultipleOf:
		return "must be a multiple of " + decimal(rule.Want)
	case *kind.MinItems:
		return fmt.Sprintf("must have at least %d items, not %d", rule.Want, rule.Got)
	case *kind.MaxItems:
		return fmt.Sprintf("must have at most %d items, not %d", rule.Want, rule.Got)
	case *kind.UniqueItems:
		return fmt.Sprintf("items %d and %d are the same", rule.Duplicates[0]+1, rule.Duplicates[1]+1)
	case *kind.MinProperties:
		return fmt.Sprintf("must have at least %d fields, not %d", rule.Want, rule.Got)
	case *kind.MaxProperties:
		return fmt.Sprintf("must have at most %d fields, not %d", rule.Want, rule.Got)
	case *kind.OneOf:
		if len(rule.Subschemas) > 0 {
			return "matches more than one of the forms allowed here, which exclude each other"
		}

		return "matches none of the forms allowed here"
	case *kind.AnyOf:
		return "matches none of the forms allowed here"
	default:
		return "is not allowed here"
	}
}

func decimal(number *big.Rat) string {
	const digits = 6

	return strings.TrimSuffix(strings.TrimRight(number.FloatString(digits), "0"), ".")
}
