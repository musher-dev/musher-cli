package project

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/musher-dev/musher-cli/internal/valueschema"
)

// originNamespaces are those a parameter's from can name (BP-PLACEHOLDER-001).
var originNamespaces = []string{"variables", namespaceConnections, namespaceDeployment, namespaceExports}

// deploymentFacts are the paths of the deployment namespace (BP-PARAM-011).
var deploymentFacts = []string{"creator.identity", "creator.email", "creator.name"}

// parameter decides the rules of one parameter, once every binding has been read.
func (c *blueprintCheck) parameter(parameter member) {
	used := c.use(parameter.name)

	c.parameterUse(parameter, used)
	c.origin(parameter.at("from"))
	c.hash(parameter)
	c.literals(parameter, used)
	c.sharedSchema(parameter, used)
	c.offer(parameter, used)
}

func (c *blueprintCheck) parameterUse(parameter member, used *use) {
	has := func(field string) bool { return parameter.at(field).present }

	// A hash of a generated parameter that the form shows is a use of it.
	hashed := has("generator") && has("ui") && slices.ContainsFunc(c.parameters.members(), func(other member) bool {
		return other.at("hash", "parameter").is(parameter.name)
	})

	if !used.named && !hashed {
		c.report(RuleParameterUsed, "ERR_UNBOUND_PARAMETER", parameter.pointer, "no binding names this parameter")
	}

	if slices.ContainsFunc([]string{"generator", "hash", "from", "ui", "default"}, has) {
		return
	}

	for _, reached := range slices.Concat(used.bound, used.templated) {
		if reached.input.at("required").value != false {
			c.report(RuleParameterOffered, "ERR_PARAMETER_NOT_OFFERED", parameter.pointer,
				"a required input needs this parameter, and nobody is asked for it; add ui or a default")

			return
		}
	}
}

func (c *blueprintCheck) origin(from place) {
	if !from.present {
		return
	}

	read := readTemplate(from.text(), originNamespaces...)
	c.refuseTemplate(from.pointer, read)

	if len(read.wrong) > 0 {
		return
	}

	origin := originOf(place{source: from.source, value: map[string]any{"from": from.value}, present: true})
	path := strings.Join(origin.path, ".")

	switch {
	case origin.namespace == "":
		c.report(RuleOrigin, "ERR_INVALID_PARAMETER_ORIGIN", from.pointer, "must be exactly one placeholder, with nothing around it")
	case origin.namespace == namespaceDeployment && !slices.Contains(deploymentFacts, path):
		c.report(RuleDeploymentFact, "ERR_UNKNOWN_DEPLOYMENT_FACT", from.pointer,
			"must name a fact of the deployment: "+strings.Join(deploymentFacts, " or "))
	case origin.namespace == namespaceExports && !dnsLabel.MatchString(path):
		c.report(RuleExportPath, "ERR_INVALID_EXPORT_PATH", from.pointer, "must name one export, in lowercase letters, digits and hyphens")
	}
}

func (c *blueprintCheck) hash(parameter member) {
	// bcrypt ignores what comes after this many bytes.
	const maxHashed = 72

	field := parameter.at("hash", "parameter")
	if !field.present {
		return
	}

	hashed := c.parameters.at(field.text())
	algorithm := parameter.at("hash", "algorithm")

	switch {
	case !hashed.present:
		c.report(RuleHash, codeUnknownParameter, field.pointer, "the blueprint declares no parameter of this name")
	case !hashed.at("generator").present:
		c.report(RuleHash, codeInvalidHashed, field.pointer, "must name a parameter that has a generator")
	case algorithm.is("BCRYPT") && valueschema.GeneratedLength(hashed.at("generator").value) > maxHashed:
		c.report(RuleHash, codeInvalidHashed, algorithm.pointer,
			fmt.Sprintf("BCRYPT reads only %d characters, and the parameter it hashes is longer; lower its byteLength", maxHashed))
	}
}

// literals decides whether what the document writes for a parameter fits every
// input it reaches, and may be written there at all.
func (c *blueprintCheck) literals(parameter member, used *use) {
	fallback := parameter.at("default")
	options := parameter.at("ui", "options")

	if fallback.present {
		for _, reached := range used.bound {
			if !valueschema.Fits(reached.input.at("schema").value, fallback.value) {
				c.report(RuleValueTypes, codeValueConstraint, fallback.pointer, "does not satisfy the schema of an input it is bound to: "+reached.String())
			}
		}
	}

	var secrets []receiver

	for _, reached := range slices.Concat(used.bound, used.templated) {
		if sensitive(reached.input) && !reached.among(secrets) {
			secrets = append(secrets, reached)
		}
	}

	if fallback.present {
		for _, reached := range secrets {
			c.report(RuleDefaultSecret, codeSensitiveLiteral, fallback.pointer,
				"reaches a sensitive input, so it cannot be written in the document: "+reached.String())
		}
	}

	if len(secrets) > 0 {
		for i := range options.list() {
			c.report(RuleLiteralSecret, codeSensitiveLiteral, options.item(i).at("value").pointer,
				"the parameter reaches a sensitive input, so its values cannot be written in the document")
		}
	}

	for _, supply := range []struct {
		field string
		rule  Rule
	}{{"generator", RuleGeneratedType}, {"hash", RuleHash}} {
		at := parameter.at(supply.field)

		if at.present && slices.ContainsFunc(used.bound, func(reached receiver) bool {
			return valueschema.Type(reached.input.at("schema").value) != typeString
		}) {
			c.report(supply.rule, codeValueConstraint, at.pointer, "makes a text, and an input it is bound to does not take one")
		}
	}
}

// String names an input as the document does.
func (r receiver) String() string {
	return r.name + " of the node " + r.node.name
}

// among says whether a list has the same input.
func (r receiver) among(list []receiver) bool {
	return slices.ContainsFunc(list, func(other receiver) bool { return other.node == r.node && other.name == r.name })
}

func schemasOf(receivers []receiver) []any {
	schemas := make([]any, 0, len(receivers))
	for _, reached := range receivers {
		schemas = append(schemas, reached.input.at("schema").value)
	}

	return schemas
}

// sharedSchema decides whether one value can satisfy every input the parameter is
// bound to (BP-PARAM-002).
func (c *blueprintCheck) sharedSchema(parameter member, used *use) {
	schemas := schemasOf(used.bound)
	if len(schemas) == 0 {
		return
	}

	differ := slices.ContainsFunc(schemas, func(schema any) bool { return !valueschema.Same(schema, schemas[0]) })

	var conflicts, failing []string

	if differ {
		conflicts = valueschema.Conflicts(schemas)
	}

	generator := parameter.at("generator")
	texts := !slices.ContainsFunc(schemas, func(schema any) bool { return valueschema.Type(schema) != typeString })

	if generator.present && texts {
		for _, schema := range schemas {
			failing = append(failing, valueschema.GeneratorConflicts(generator.value, schema)...)
		}
	}

	// 2.1.0 accepted a generator outside the one schema its inputs share.
	if !differ && len(failing) > 0 {
		slices.Sort(failing)
		c.report(RuleGeneratorFits, "WARN_GENERATOR_OUTSIDE_SCHEMA", generator.pointer,
			"can make a value that its input refuses, by "+strings.Join(slices.Compact(failing), ", "))

		return
	}

	conflicts = append(conflicts, failing...)
	if len(conflicts) == 0 {
		return
	}

	related := make([]Location, 0, len(used.bound))
	for _, reached := range used.bound {
		related = append(related, reached.node.within(reached.input.at("schema")))
	}

	slices.Sort(conflicts)
	c.report(RuleSharedSchema, "ERR_CONFLICTING_INPUT_SCHEMA", parameter.pointer,
		"no value satisfies every input it is bound to: they disagree on "+strings.Join(slices.Compact(conflicts), ", "), related...)
}

// offer decides the rules of what the deploy form shows (blueprint v2 §6).
func (c *blueprintCheck) offer(parameter member, used *use) {
	if len(used.bound) > 0 {
		members := sharedMembers(schemasOf(used.bound))

		for _, label := range parameter.at("ui", "enumLabels").members() {
			if !slices.Contains(members, label.name) {
				c.report(RuleEnumLabel, "ERR_UNKNOWN_ENUM_MEMBER", label.pointer, "is not a value the inputs of the parameter list in an enum")
			}
		}
	}

	options, fallback := parameter.at("ui", "options"), parameter.at("default")
	if !options.present {
		return
	}

	var values []any

	for i := range options.list() {
		field := options.item(i).at("value")
		value, pointer := field.value, field.pointer

		if slices.ContainsFunc(values, func(other any) bool { return valueschema.Same(value, other) }) {
			c.report(RuleOptionDistinct, codeValueConstraint, pointer, "an earlier option has the same value")
		}

		values = append(values, value)

		for _, reached := range used.bound {
			if !valueschema.Fits(reached.input.at("schema").value, value) {
				c.report(RuleOptionFits, codeValueConstraint, pointer, "does not satisfy the schema of an input it is bound to: "+reached.String())
			}
		}
	}

	if fallback.present && parameter.at("ui", "editable").value != true &&
		!slices.ContainsFunc(values, func(value any) bool { return valueschema.Same(value, fallback.value) }) {
		c.report(RuleOptionFits, codeValueConstraint, fallback.pointer, "must be the value of one of the options, which are not editable")
	}
}

// sharedMembers are the enum members every schema admits, as the text a label
// names them by. A list's members are those of its items.
func sharedMembers(schemas []any) []string {
	var enums [][]any

	for _, schema := range schemas {
		enum, stated := lookup(schema, "enum").([]any)
		if !stated {
			enum, stated = lookup(schema, "items", "enum").([]any)
		}

		if stated {
			enums = append(enums, enum)
		}
	}

	if len(enums) == 0 {
		return nil
	}

	var shared []string

	for _, value := range enums[0] {
		text, scalar := scalarText(value)

		if scalar && !slices.ContainsFunc(enums[1:], func(enum []any) bool {
			return !slices.ContainsFunc(enum, func(other any) bool { return valueschema.Same(value, other) })
		}) {
			shared = append(shared, text)
		}
	}

	return shared
}

// scalarText is the string representation of a value that is not a list or an
// object.
func scalarText(value any) (string, bool) {
	switch scalar := value.(type) {
	case nil:
		return "null", true
	case string:
		return scalar, true
	case bool, int64:
		return fmt.Sprint(scalar), true
	case float64:
		return strconv.FormatFloat(scalar, 'g', -1, 64), true
	default:
		return "", false
	}
}
