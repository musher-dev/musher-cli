package workflow

import (
	"encoding/json"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/musher-dev/musher-cli/internal/client"
	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
)

// This file changes a project's documents, which are JSON values and not
// structs: a field this version of the CLI has never heard of has to reach the
// platform as it was written.

// Field names of component v2 and blueprint v2 that are read in several places.
const (
	fieldBindings   = "bindings"
	fieldBuild      = "build"
	fieldCompute    = "compute"
	fieldComponent  = "componentRef"
	fieldContract   = "contract"
	fieldDefault    = "default"
	fieldInput      = "input"
	fieldInputs     = "inputs"
	fieldMetadata   = "metadata"
	fieldNodes      = "nodes"
	fieldParameter  = "parameter"
	fieldParameters = "parameters"
	fieldRevision   = "revision"
	fieldSecrets    = "secrets"
	fieldSource     = "source"
	fieldSpec       = "spec"
	fieldTarget     = "target"
	fieldTemplate   = "template"
	fieldValue      = "value"
	fieldWorkload   = "workload"
)

// typeExternal is the component type that runs nothing (component v2 §5).
const typeExternal = "EXTERNAL"

// templateParameter finds the parameters a template names (blueprint v2
// §4.2.1). An import's property follows its name, and is not part of it.
var templateParameter = regexp.MustCompile(`\$\{\{\s*parameters\.([A-Za-z0-9]+)`)

// object finds the object at a path of member names, or nil.
func object(value any, names ...string) map[string]any {
	for _, name := range names {
		holder, _ := value.(map[string]any) //nolint:errcheck // a nil map holds nothing
		value = holder[name]
	}

	found, _ := value.(map[string]any) //nolint:errcheck // nil when it is not an object

	return found
}

// text is a member that is a string, or "".
func text(holder map[string]any, name string) string {
	value, _ := holder[name].(string) //nolint:errcheck // "" when it is not a string

	return value
}

// ensureObject finds a member object, and adds it when it is missing.
func ensureObject(holder map[string]any, name string) map[string]any {
	found, ok := holder[name].(map[string]any)
	if !ok {
		found = map[string]any{}
		holder[name] = found
	}

	return found
}

// cloneValue copies a JSON value, so that a change never reaches the document
// it was read from.
func cloneValue(value any) any {
	switch value := value.(type) {
	case map[string]any:
		copied := make(map[string]any, len(value))
		for name, member := range value {
			copied[name] = cloneValue(member)
		}

		return copied
	case []any:
		copied := make([]any, len(value))
		for i, member := range value {
			copied[i] = cloneValue(member)
		}

		return copied
	default:
		return value
	}
}

func cloneObject(value any) map[string]any {
	copied, _ := cloneValue(value).(map[string]any) //nolint:errcheck // nil when it is not an object

	return copied
}

// atRevision is a document with its revision replaced. The platform's lineage
// decides the number, whatever the file says.
func atRevision(document map[string]any, revision int) map[string]any {
	copied := maps.Clone(document)

	metadata := maps.Clone(object(document, fieldMetadata))
	if metadata == nil {
		metadata = map[string]any{}
	}

	metadata[fieldRevision] = revision
	copied[fieldMetadata] = metadata

	return copied
}

// members visits every member of every object under a value.
func members(value any, visit func(name string, value any)) {
	switch value := value.(type) {
	case map[string]any:
		for name, member := range value {
			visit(name, member)
			members(member, visit)
		}
	case []any:
		for _, member := range value {
			members(member, visit)
		}
	}
}

// awaitsBuild says whether a component has a recipe and no source: its image
// is built from the project (project v2 §5).
func awaitsBuild(component any) bool {
	workload := object(component, fieldSpec, fieldWorkload)

	return workload[fieldBuild] != nil && workload[fieldSource] == nil
}

// dropBuild removes the recipe of a component whose image is built already,
// and the inputs that only the recipe read. A component with an image has no
// use for either, and the platform refuses both. It returns the inputs' names.
func dropBuild(component map[string]any) []string {
	workload := object(component, fieldSpec, fieldWorkload)
	secrets := object(workload, fieldBuild, fieldSecrets)

	delete(workload, fieldBuild)

	inputs := object(component, fieldSpec, fieldContract, fieldInputs)
	read := inputsRead(component)

	var dropped []string

	for _, id := range sortedKeys(secrets) {
		name := text(object(secrets[id]), fieldInput)

		declared, exists := inputs[name].(map[string]any)
		if !exists || declared[fieldTarget] != nil || read[name] {
			continue
		}

		delete(inputs, name)

		dropped = append(dropped, name)
	}

	if len(dropped) > 0 {
		pruneEmpty(object(component, fieldSpec, fieldContract), fieldInputs)
		pruneEmpty(object(component, fieldSpec), fieldContract)
	}

	return dropped
}

// inputsRead are the inputs a component reads by name: every reference is an
// object with an "input" member that is a string.
func inputsRead(component map[string]any) map[string]bool {
	read := map[string]bool{}
	note := func(name string, value any) {
		if input, ok := value.(string); ok && name == fieldInput {
			read[input] = true
		}
	}

	members(object(component, fieldSpec, fieldWorkload), note)

	for name, declared := range object(component, fieldSpec, fieldContract) {
		if name != fieldInputs {
			members(declared, note)
		}
	}

	return read
}

func pruneEmpty(holder map[string]any, name string) {
	if member, ok := holder[name].(map[string]any); ok && len(member) == 0 {
		delete(holder, name)
	}
}

// dropBindings removes the bindings of inputs that are gone from a node, and
// the parameters nothing but those bindings read: a parameter that nothing
// binds makes a blueprint invalid (BP-PARAM-001).
func dropBindings(blueprint map[string]any, node string, inputs []string) {
	holder := object(blueprint, fieldSpec, fieldNodes, node)
	bindings := object(holder, fieldBindings)

	var candidates []string

	for _, name := range inputs {
		candidates = append(candidates, parametersOf(bindings[name])...)

		delete(bindings, name)
	}

	pruneEmpty(holder, fieldBindings)

	parameters := object(blueprint, fieldSpec, fieldParameters)

	for len(candidates) > 0 {
		name := candidates[0]
		candidates = candidates[1:]

		if parameters[name] == nil || slices.Contains(parametersOf(object(blueprint, fieldSpec)), name) {
			continue
		}

		// A hash reads another parameter, which may now be unread too.
		candidates = append(candidates, parametersOf(parameters[name])...)

		delete(parameters, name)
	}

	pruneEmpty(object(blueprint, fieldSpec), fieldParameters)
}

// parametersOf are the parameters a part of a blueprint reads: by a binding, a
// template, a hash or an endpoint's API key.
func parametersOf(part any) []string {
	var names []string

	members(part, func(name string, value any) {
		written, ok := value.(string)

		switch {
		case !ok:
		case name == fieldParameter:
			names = append(names, written)
		case name == fieldTemplate:
			for _, match := range templateParameter.FindAllStringSubmatch(written, -1) {
				names = append(names, match[1])
			}
		}
	})

	return names
}

// isSubmitted says whether a deployer supplies a parameter's value, rather
// than the platform (blueprint v2 §5).
func isSubmitted(parameter map[string]any) bool {
	return parameter["generator"] == nil && parameter["hash"] == nil && parameter["from"] == nil
}

// requiredParameters are the parameters a deployment cannot be created
// without: submitted, with no default, and read by an input that is required
// (blueprint v2 BP-PARAM-005). component finds the document of a node's
// component, or nil when it is not known what its inputs require.
func requiredParameters(blueprint map[string]any, component func(node map[string]any) map[string]any) []string {
	parameters := object(blueprint, fieldSpec, fieldParameters)
	nodes := object(blueprint, fieldSpec, fieldNodes)
	required := map[string]bool{}

	for _, node := range sortedKeys(nodes) {
		inputs := object(component(object(nodes[node])), fieldSpec, fieldContract, fieldInputs)

		for input, binding := range object(nodes[node], fieldBindings) {
			declared, known := inputs[input].(map[string]any)
			if !known || declared["required"] == false {
				continue
			}

			for _, name := range parametersOf(map[string]any{fieldInput: binding}) {
				parameter, exists := parameters[name].(map[string]any)
				if _, defaulted := parameter[fieldDefault]; exists && !defaulted && isSubmitted(parameter) {
					required[name] = true
				}
			}
		}
	}

	return sortedKeys(required)
}

// inputForEnv finds the input a component writes to an environment variable.
func inputForEnv(component map[string]any, key string) (name string, input map[string]any) {
	inputs := object(component, fieldSpec, fieldContract, fieldInputs)

	for _, name = range sortedKeys(inputs) {
		if text(object(inputs[name], fieldTarget), "envVar") == key {
			return name, object(inputs[name])
		}
	}

	return "", nil
}

// setEnv gives an environment variable of a project's one component a value
// for this deploy. It returns the parameter to submit it as, or "" when the
// value is in the blueprint. No error repeats the value, which can be secret.
func setEnv(component, blueprint map[string]any, node, key, value string) (parameter string, submitted any, err error) {
	name, input := inputForEnv(component, key)
	bindings := ensureObject(object(blueprint, fieldSpec, fieldNodes, node), fieldBindings)

	if input == nil {
		return "", nil, addEnv(component, bindings, key, value)
	}

	typed, err := typedValue(text(object(input, "schema"), "type"), value)
	if err != nil {
		return "", nil, repoerrors.Errorf("--env %s: %w", key, err)
	}

	binding := object(bindings[name])
	if bound := text(binding, fieldParameter); bound != "" {
		if !isSubmitted(object(blueprint, fieldSpec, fieldParameters, bound)) {
			return "", nil, repoerrors.Errorf(
				"--env %s: the blueprint fills it from the parameter %q, whose value the platform supplies", key, bound)
		}

		return bound, typed, nil
	}

	if input["sensitive"] == true {
		return "", nil, repoerrors.Errorf(
			"--env %s: the input %q is sensitive, and a blueprint must not hold its value; bind it to a parameter in blueprint.yaml",
			key, name)
	}

	if _, literal := binding[fieldValue]; binding != nil && !literal {
		return "", nil, repoerrors.Errorf("--env %s: the blueprint fills it from another node or a template", key)
	}

	bindings[name] = map[string]any{fieldValue: typed}

	return "", nil, nil
}

// addEnv declares an environment variable the component does not have, as a
// deploy from musher.yaml does.
func addEnv(component, bindings map[string]any, key, value string) error {
	name := envInputName(key)
	if len(name) > maxInputNameLength || !inputNameRE.MatchString(name) {
		return repoerrors.Errorf("--env %s cannot be expressed as a platform input (derived name %q); rename it", key, name)
	}

	inputs := ensureObject(ensureObject(object(component, fieldSpec), fieldContract), fieldInputs)
	if inputs[name] != nil {
		return repoerrors.Errorf("--env %s needs an input named %q, which the component uses for something else", key, name)
	}

	inputs[name] = map[string]any{
		"description": envInputDescription(key),
		"schema":      map[string]any{"type": client.ValueTypeString},
		fieldTarget:   map[string]any{"envVar": key},
	}
	bindings[name] = map[string]any{fieldValue: value}

	return nil
}

// typedValue reads the text of an environment variable as a value of a
// component's value schema.
func typedValue(want, value string) (any, error) {
	if want == "" || want == client.ValueTypeString {
		return value, nil
	}

	decoder := json.NewDecoder(strings.NewReader(value))
	decoder.UseNumber()

	var decoded any

	fits := decoder.Decode(&decoded) == nil && !decoder.More()

	switch decoded.(type) {
	case json.Number:
		fits = fits && (want == "number" || want == "integer" && !strings.ContainsAny(value, ".eE"))
	case bool:
		fits = fits && want == "boolean"
	case []any:
		fits = fits && want == "array"
	case map[string]any:
		fits = fits && want == "object"
	default:
		fits = false
	}

	if !fits {
		return nil, repoerrors.Errorf("the component reads it as %s %s, and the value given is not one", article(want), want)
	}

	return decoded, nil
}

func article(word string) string {
	if strings.ContainsRune("aeiou", rune(word[0])) {
		return "an"
	}

	return "a"
}
