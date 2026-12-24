package platform

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/musher-dev/musher-cli/internal/client"
)

// BlueprintForm reads what deploying a version of a blueprint asks for. name is what
// the caller calls it.
func (s *Service) BlueprintForm(ctx context.Context, blueprintID string, revision int, name string) (*client.DeployForm, error) {
	form, err := s.api.GetDeployForm(ctx, blueprintID, revision)
	if err != nil {
		return nil, Failure("Could not read what "+name+" asks for", err)
	}

	return form, nil
}

// DeployForm reads the parameters of the blueprint a deployment runs.
func (s *Service) DeployForm(ctx context.Context, target *DeploymentTarget) (*client.DeployForm, error) {
	spec := &target.Deployment.Spec

	return s.BlueprintForm(ctx, spec.BlueprintID, spec.BlueprintVersion, target.Name())
}

// ParameterAsker asks a person for one value. An empty answer is none.
type ParameterAsker func(field *client.DeployField) (string, error)

// Parameters are the values to deploy with: those given, and those ask is told for
// what the form requires. A nil ask asks nobody.
func Parameters(form *client.DeployForm, given map[string]string, ask ParameterAsker) (map[string]any, error) {
	parameters := make(map[string]any, len(given))

	for name, text := range given {
		// The form leaves out a parameter with no label, which still takes a
		// value. The platform refuses a name that does not exist.
		value, err := ParameterValue(FormField(form, name), name, text)
		if err != nil {
			return nil, err
		}

		parameters[name] = value
	}

	var missing []string

	for index := range form.Fields {
		field := &form.Fields[index]
		if _, ok := parameters[field.Name]; ok || !field.Required || field.Kind != client.FieldSubmitted {
			continue
		}

		text := ""

		if ask != nil {
			var err error
			if text, err = ask(field); err != nil {
				return nil, err
			}
		}

		if text == "" {
			missing = append(missing, field.Name)

			continue
		}

		value, err := ParameterValue(field, field.Name, text)
		if err != nil {
			return nil, err
		}

		parameters[field.Name] = value
	}

	if len(missing) > 0 {
		return nil, misuse("The app needs a value for "+strings.Join(missing, ", "),
			"Give each with --param NAME=VALUE, or a secret with --param-file NAME=PATH, or run this in a terminal to be asked")
	}

	return parameters, nil
}

// FormField is the field of a form for a parameter, or nil when it shows none.
func FormField(form *client.DeployForm, name string) *client.DeployField {
	for index := range form.Fields {
		if form.Fields[index].Name == name {
			return &form.Fields[index]
		}
	}

	return nil
}

// UnlistedParameters are the names given that the form does not show, in order.
func UnlistedParameters(form *client.DeployForm, given map[string]string) []string {
	var names []string

	for name := range given {
		if FormField(form, name) == nil {
			names = append(names, name)
		}
	}

	slices.Sort(names)

	return names
}

// ParameterValue is text as the value the field's schema wants. Text stays
// text; anything else is read as JSON, so that 5 is a number.
func ParameterValue(field *client.DeployField, name, text string) (any, error) {
	if field == nil {
		return text, nil
	}

	if field.Kind != client.FieldSubmitted {
		return nil, misuse(
			name+" is a connection, which --param cannot give",
			"Set the connection up in the Console, and the app uses the organization's own")
	}

	if takesText(field.Schema["type"]) {
		return text, nil
	}

	var value any

	// A Number keeps a long integer whole. Valid refuses anything after the
	// value, which a decoder leaves unread.
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.UseNumber()

	if err := decoder.Decode(&value); err != nil || !json.Valid([]byte(text)) {
		return nil, misuse(
			"The value of "+name+" is not of the type the app takes",
			"Write a number or true or false plainly, and a list or an object as JSON")
	}

	return value, nil
}

// takesText says whether a schema's type admits a string. One that names no
// type is taken to.
func takesText(kind any) bool {
	switch kind := kind.(type) {
	case string:
		return kind == "string"
	case []any:
		return slices.Contains(kind, any("string"))
	default:
		return true
	}
}
