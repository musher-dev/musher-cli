package document

import (
	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"
)

// The jsonschema library says too little about two keywords. Each vocabulary
// here checks one of them again and reports what the library leaves out.
var vocabularies = []*jsonschema.Vocabulary{
	{URL: "https://musher.dev/internal/property-names", Compile: compilePropertyNames},
	{URL: "https://musher.dev/internal/conditional", Compile: compileConditional},
}

// propertyNames finds the object that holds a name `propertyNames` refuses.
// The library reports the name alone, and structural.go drops that report.
type propertyNames struct {
	names *jsonschema.Schema
}

// refusedName is a name `propertyNames` refuses, reported at its object.
type refusedName struct {
	kind.PropertyNames
}

func compilePropertyNames(ctx *jsonschema.CompilerContext, schema map[string]any) (jsonschema.SchemaExt, error) {
	if _, used := schema["propertyNames"]; !used {
		return nil, nil //nolint:nilnil // the library's contract: nil for a schema without the keyword
	}

	return &propertyNames{names: ctx.Enqueue([]string{"propertyNames"})}, nil
}

// Validate implements [jsonschema.SchemaExt].
func (p *propertyNames) Validate(ctx *jsonschema.ValidatorContext, value any) {
	object, isObject := value.(map[string]any)
	if !isObject {
		return
	}

	for name := range object {
		if p.names.Validate(name) != nil {
			ctx.AddError(&refusedName{kind.PropertyNames{Property: name}})
		}
	}
}

// conditional reports a failed `then` or `else` at the value the condition is
// about. The library reports only what failed inside the branch, and the
// specifications' corpora also declare the place of the condition itself.
type conditional struct {
	condition, then, otherwise *jsonschema.Schema
}

// brokenCondition is a value that meets a condition and not what it demands.
type brokenCondition struct {
	kind.Not
}

func compileConditional(ctx *jsonschema.CompilerContext, schema map[string]any) (jsonschema.SchemaExt, error) {
	if _, used := schema["if"]; !used {
		return nil, nil //nolint:nilnil // the library's contract: nil for a schema without the keyword
	}

	branch := func(keyword string) *jsonschema.Schema {
		if _, used := schema[keyword]; !used {
			return nil
		}

		return ctx.Enqueue([]string{keyword})
	}

	return &conditional{condition: branch("if"), then: branch("then"), otherwise: branch("else")}, nil
}

// Validate implements [jsonschema.SchemaExt].
func (c *conditional) Validate(ctx *jsonschema.ValidatorContext, value any) {
	branch := c.then
	if c.condition.Validate(value) != nil {
		branch = c.otherwise
	}

	if branch != nil && branch.Validate(value) != nil {
		ctx.AddError(&brokenCondition{})
	}
}
