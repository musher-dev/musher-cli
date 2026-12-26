package mcpserver

import (
	"slices"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/musher-dev/musher-cli/internal/deskwork"
	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
)

// words are the closed lists of the arguments that have one, by their path in
// the input. An array adds nothing to a path.
var words = map[string][]any{
	"phase":            enum(deskwork.PhaseBacklog, deskwork.PhaseReady, deskwork.PhaseInProgress, deskwork.PhaseClosed),
	"outcome":          enum(deskwork.OutcomeCompleted, deskwork.OutcomeNotPlanned, deskwork.OutcomeDuplicate, deskwork.OutcomeHandedOff),
	"to":               enum(deskwork.PositionTop, deskwork.PositionBottom),
	"source.priority":  enum(deskwork.PriorityUrgent, deskwork.PriorityHigh, deskwork.PriorityMedium, deskwork.PriorityLow),
	"source.state":     enum(deskwork.SourceOpen, deskwork.SourceClosed),
	"addBlocks.reason": enum(deskwork.BlockInput, deskwork.BlockDependency, deskwork.BlockExternal),
}

func enum[W ~string](values ...W) []any {
	list := make([]any, len(values))
	for i, value := range values {
		list[i] = string(value)
	}

	return list
}

// inputSchema describes In to a client: what its struct tags say, and the closed
// lists.
func inputSchema[In any]() (*jsonschema.Schema, error) {
	schema, err := jsonschema.For[In](nil)
	if err != nil {
		return nil, repoerrors.Errorf("describe a tool's arguments: %w", err)
	}

	refine(schema, "")

	return schema, nil
}

// refine adds the closed lists, and says that an optional argument is left out
// and not null.
func refine(schema *jsonschema.Schema, path string) {
	if len(schema.Types) > 0 {
		kinds := slices.DeleteFunc(slices.Clone(schema.Types), func(kind string) bool { return kind == "null" })
		if len(kinds) == 1 {
			schema.Type, schema.Types = kinds[0], nil
		}
	}

	if list, closed := words[path]; closed {
		schema.Enum = list
	}

	if schema.Items != nil {
		refine(schema.Items, path)
	}

	for name, property := range schema.Properties {
		if path != "" {
			name = path + "." + name
		}

		refine(property, name)
	}
}
