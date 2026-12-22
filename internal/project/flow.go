package project

import (
	"slices"
	"strings"

	"github.com/musher-dev/musher-cli/internal/valueschema"
)

// port is an input or an output of a node, in the graph of what each value comes
// from.
type port struct {
	node   string
	output bool
	name   string
}

// valueFlow decides whether every value can be worked out before anything runs
// (BP-BIND-002), and follows the values the document states through every node
// that forwards them (BP-PARAM-008).
func (c *blueprintCheck) valueFlow() {
	ports, sources := c.ports()

	order := ordered(ports, sources)
	if len(order) < len(ports) {
		c.report(RuleValueCycle, "ERR_VALUE_CYCLE", "/spec/nodes", "the inputs and outputs of the nodes depend on each other in a circle")
	}

	known := map[port]any{}

	for _, target := range order {
		value, stated, forwarded := c.statedValue(target, sources[target], known)
		if !stated {
			continue
		}

		known[target] = value
		c.knownValue(target, value, forwarded)
	}
}

// ports lists every input and output, and those each takes its value from.
func (c *blueprintCheck) ports() (found []port, sources map[port][]port) {
	sources = map[port][]port{}

	add := func(at port, from ...port) {
		if _, known := sources[at]; !known {
			found = append(found, at)
		}

		sources[at] = from
	}

	for _, declared := range c.nodes {
		contract := declared.component.at("spec", "contract")

		for _, output := range contract.at("outputs").members() {
			at := port{node: declared.name, output: true, name: output.name}

			if input := output.at("from", "input"); input.present {
				add(at, port{node: declared.name, name: input.text()})
			} else {
				add(at)
			}
		}

		for _, input := range contract.at("inputs").members() {
			add(port{node: declared.name, name: input.name})
		}

		for _, binding := range declared.at("bindings").members() {
			add(port{node: declared.name, name: binding.name}, c.producers(binding)...)
		}
	}

	return found, sources
}

// producers are the outputs a binding reads.
func (c *blueprintCheck) producers(binding member) []port {
	node := binding.at("node").text()

	switch {
	case binding.at("connection").present:
		var found []port

		if producer := c.node(node); producer != nil {
			provided := producer.component.at("spec", "contract", "providedConnections", binding.at("connection").text())
			for _, mapped := range provided.at("members").members() {
				found = append(found, port{node: node, output: true, name: mapped.text()})
			}
		}

		return found
	case binding.at("node").present:
		return []port{{node: node, output: true, name: binding.at("output").text()}}
	case binding.at("template").present:
		var found []port

		for _, placeholder := range readTemplate(binding.at("template").text(), namespaceParameters, namespaceNodes).found {
			if node, output, named := outputNamed(placeholder); named {
				found = append(found, port{node: node, output: true, name: output})
			}
		}

		return found
	default:
		return nil
	}
}

func (c *blueprintCheck) declaration(at port) place {
	if at.output {
		return c.node(at.node).output(at.name)
	}

	return c.node(at.node).input(at.name)
}

// statedValue is the value the documents give an input or an output, when they
// do. forwarded says that it comes from another one.
func (c *blueprintCheck) statedValue(target port, from []port, known map[port]any) (value any, stated, forwarded bool) {
	declared := c.declaration(target)
	origin := declared.at("from")

	if !target.output {
		origin = c.node(target.node).at("bindings", target.name)
	}

	switch {
	case !target.output && isConnection(declared):
		// A connection is several values, and none is written in a document.
		return nil, false, false
	case !origin.present:
		fallback := declared.at("default")

		return fallback.value, fallback.present, false
	case origin.at("connection").present:
		return nil, false, false
	case origin.at("value").present:
		return origin.at("value").value, true, false
	case origin.at("template").present:
		text, constant := readTemplate(origin.at("template").text()).constant()

		return text, constant, false
	case origin.at("parameter").present:
		fallback := c.parameters.at(origin.at("parameter").text(), "default")

		return fallback.value, fallback.present, false
	case len(from) > 0:
		value, stated = known[from[0]]

		return value, stated, true
	default:
		return nil, false, false
	}
}

func (c *blueprintCheck) knownValue(target port, value any, forwarded bool) {
	declared, holder := c.declaration(target), c.node(target.node)
	pointer := holder.at("bindings", target.name).pointer

	var related []Location

	if target.output {
		pointer = holder.at("componentRef").pointer
		related = []Location{holder.within(declared)}
	}

	schema := declared.at("schema")
	if schema.present && !valueschema.Fits(schema.value, value) && !c.misfit(holder, target, pointer) {
		c.report(RuleValueTypes, codeValueConstraint, pointer, "the value the document states does not satisfy the schema of "+target.name, related...)
	}

	if forwarded && sensitive(declared) {
		c.report(RuleLiteralSecret, codeSensitiveLiteral, pointer, "a value written in the document reaches "+target.name+", which is sensitive", related...)
	}
}

// misfit says whether something is already reported about the type or the value of
// an input or an output: of its binding, a part of it, or the default of the
// parameter it takes.
func (c *blueprintCheck) misfit(holder *node, target port, pointer string) bool {
	fallback := ""

	if parameter := holder.at("bindings", target.name, "parameter"); !target.output && parameter.present {
		fallback = c.parameters.at(parameter.text(), "default").pointer
	}

	return slices.ContainsFunc(c.found, func(found Diagnostic) bool {
		return (found.Code == codeValueConstraint || found.Code == codeIncompatibleType) &&
			(found.Pointer == pointer || found.Pointer == fallback || strings.HasPrefix(found.Pointer, pointer+"/"))
	})
}
