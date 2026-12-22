package project

import (
	"fmt"
	"slices"
	"strings"

	"github.com/musher-dev/musher-cli/internal/document"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/valueschema"
)

// blueprintCheck decides the semantic rules of a blueprint, most of which read
// the components it runs (blueprint v2).
type blueprintCheck struct {
	*check

	nodes      []*node
	parameters place
	uses       map[string]*use
}

// node is a node of a blueprint.
type node struct {
	member

	// runs is false when the component is not known: it is in a catalog, or
	// something is wrong with it. No rule that reads it is then decided.
	runs      bool
	component place
	kind      string
	reference string
}

// use is what a blueprint does with one of its parameters.
type use struct {
	// named says that a binding or something else needs the parameter.
	named bool
	// bound are the value inputs that parameter bindings give it to.
	bound []receiver
	// templated are the inputs of the templates that name it.
	templated []receiver
}

// receiver is an input that a parameter's value reaches.
type receiver struct {
	node  *node
	name  string
	input place
}

func (c *check) blueprint() error {
	spec := rootOf(c.source).at("spec")
	decided := &blueprintCheck{check: c, parameters: spec.at("parameters"), uses: map[string]*use{}}

	for _, declared := range spec.at("nodes").members() {
		decided.nodes = append(decided.nodes, &node{member: declared, reference: declared.at("componentRef").text()})
	}

	if err := decided.dependencies(); err != nil {
		return err
	}

	decided.exports(spec.at("exports"))

	for _, declared := range decided.nodes {
		for _, exposed := range declared.at("exposure").members() {
			decided.apiKey(exposed.at("apiKey", "parameter"))
		}

		if declared.runs {
			decided.allocation(declared)
			decided.exposure(declared)
			decided.exposedOutputs(declared)
			decided.unboundInputs(declared)
		}

		for _, binding := range declared.at("bindings").members() {
			decided.binding(declared, binding)
		}
	}

	decided.hostMounts()
	decided.startOrder()

	for _, parameter := range decided.parameters.members() {
		decided.parameter(parameter)
	}

	decided.valueFlow()

	return nil
}

func (c *blueprintCheck) node(name string) *node {
	for _, declared := range c.nodes {
		if declared.name == name {
			return declared
		}
	}

	return nil
}

func (c *blueprintCheck) use(parameter string) *use {
	if c.uses[parameter] == nil {
		c.uses[parameter] = &use{}
	}

	return c.uses[parameter]
}

func (n *node) endpoint(name string) place {
	return n.component.at("spec", "workload", "endpoints", name)
}

func (n *node) input(name string) place {
	return n.component.at("spec", "contract", "inputs", name)
}

func (n *node) output(name string) place {
	return n.component.at("spec", "contract", "outputs", name)
}

// within is a place in the node's component, for a diagnostic about both.
func (n *node) within(at place) Location {
	return Location{Artifact: n.reference, Pointer: at.pointer}
}

// dependencies finds the component document of every node (blueprint v2 §4.1).
func (c *blueprintCheck) dependencies() error {
	used := map[string]bool{}

	for _, declared := range c.nodes {
		field := declared.at("componentRef")

		if !isLocal(declared.reference) {
			c.lack(RuleDependency, field.pointer,
				fmt.Sprintf("contract:%s@%v", declared.reference, declared.at("revision").value))

			continue
		}

		if c.item == nil {
			c.lack(RuleDependency, field.pointer, missingRoot)

			continue
		}

		target := c.item.resolve(declared.reference)

		switch {
		case !contains(c.item.resolved, target):
			c.report(RuleReferenceInside, "ERR_REFERENCE_ESCAPE", field.pointer, "leads outside the item")
		case !isRegular(target):
			c.report(RuleReferenceExists, "ERR_COMPONENT_NOT_FOUND", field.pointer, "there is no component document at this path")
		default:
			used[target] = true

			if err := c.dependency(declared, field.pointer); err != nil {
				return err
			}
		}
	}

	if c.item == nil {
		return nil
	}

	for _, component := range c.item.components() {
		if contains(c.item.resolved, component.resolved) && !used[component.resolved] {
			c.report(RuleUnusedComponent, "ERR_UNREFERENCED_COMPONENT", "/spec/nodes",
				"no node uses the component document "+component.path, Location{Artifact: component.path})
		}
	}

	return nil
}

// isLocal says whether a componentRef names a file of the item (blueprint v2
// §4.1), and not a component of a catalog.
func isLocal(reference string) bool {
	return strings.HasPrefix(reference, "./") || strings.HasPrefix(reference, "../")
}

// dependency decides whether a node can run the component document it names: one
// that is valid, and that has everything a published one needs.
func (c *blueprintCheck) dependency(declared *node, pointer string) error {
	source := c.item.read(declared.reference).source

	valid, err := validComponent(source, c.protocols)
	if err != nil {
		return err
	}

	if !valid {
		c.report(RuleDependency, codeInvalidDependency, pointer,
			"the document at this path is not a valid component; its own problems say why",
			Location{Artifact: declared.reference})

		return nil
	}

	component := rootOf(source)
	awaits := awaitsBuild(component)

	lacking := slices.DeleteFunc(obligations(component), func(found obligation) bool {
		return awaits && found.source
	})

	if len(lacking) > 0 {
		reasons := make([]string, 0, len(lacking))
		related := make([]Location, 0, len(lacking))

		for _, found := range lacking {
			reasons = append(reasons, found.pointer+" has no "+found.what)
			related = append(related, Location{Artifact: declared.reference, Pointer: found.pointer})
		}

		c.report(RuleFinishedComponent, codeInvalidDependency, pointer,
			"the component is not finished, so it cannot run: "+strings.Join(reasons, ", "), related...)

		return nil
	}

	if awaits {
		c.lack(RuleFinishedComponent, pointer, "source:"+declared.reference)
	}

	declared.runs = true
	declared.component = component
	declared.kind = component.at("spec", "type").text()

	return nil
}

func validComponent(source *document.Document, protocols map[string]*protocol) (bool, error) {
	if source == nil || lookup(source.Value(), "kind") != kindComponent {
		return false, nil
	}

	refused, err := source.ValidateStructure(document.Component)
	if err != nil {
		return false, clierrors.Errorf("check %s: %w", source.File(), err)
	}

	if len(refused) > 0 {
		return false, nil
	}

	decided := &check{source: source, protocols: protocols}
	decided.component()

	return !anyError(decided.found), nil
}

// awaitsBuild says whether a component has a recipe for its image and no image.
func awaitsBuild(component place) bool {
	workload := component.at("spec", "workload")

	return workload.at("build").present && !workload.at("source").present
}

// obligation is something a component needs before it is published (component v2
// §4 and §5), and so before a node runs it (BP-REF-003).
type obligation struct {
	pointer, what string
	// source says that it is the image, which a build can still give.
	source bool
}

// obligations lists what a component lacks. Its own description is left out: a
// node can run a component without one.
func obligations(component place) []obligation {
	var found []obligation

	spec := component.at("spec")
	workload, contract := spec.at("workload"), spec.at("contract")
	kind := spec.at("type").text()

	lack := func(at place, what string) {
		found = append(found, obligation{pointer: at.pointer, what: what, source: what == "source"})
	}

	switch {
	case kind == typeExternal && len(contract.at("outputs").members()) == 0:
		lack(deepest(spec, "contract", "outputs"), "output")
	case kind == typeExternal:
	case !workload.present:
		lack(spec, "workload")
	default:
		if !workload.at("source").present {
			lack(workload, "source")
		}

		if kind == typeService && len(workload.at("endpoints").members()) == 0 {
			lack(deepest(workload, "endpoints"), "endpoint")
		}

		if kind == typeJob && !workload.at("command").present && !workload.at("entrypoint").present {
			lack(workload, "command or entrypoint")
		}
	}

	for _, direction := range []string{"inputs", "outputs"} {
		for _, value := range contract.at(direction).members() {
			if !value.at("description").present {
				lack(value.place, "description")
			}
		}
	}

	return found
}

// deepest is the last place on a path that is there.
func deepest(from place, names ...string) place {
	for _, name := range names {
		next := from.at(name)
		if !next.present {
			break
		}

		from = next
	}

	return from
}

func (c *blueprintCheck) exports(exports place) {
	for _, export := range exports.members() {
		field, name := export.at("node"), export.at("endpoint").text()
		exported := c.node(field.text())

		switch {
		case exported == nil:
			c.report(RuleExport, codeUnknownNode, field.pointer, "the blueprint has no node of this name")
		case !exported.runs:
		case exported.kind != typeService && exported.kind != typeWorker:
			c.report(RuleExport, codeNotExportable, field.pointer, "must name a node whose component is a SERVICE or a WORKER")
		case !exported.endpoint(name).present:
			c.report(RuleExport, codeUnknownEndpoint, export.at("endpoint").pointer, "the node's component declares no endpoint of this name")
		case exposureOf(exported, name).public:
			c.report(RuleExport, codeNotExportable, export.at("endpoint").pointer, "is PUBLIC, so it needs no export")
		}
	}
}

// allocation decides whether a node gives its component what it runs on.
func (c *blueprintCheck) allocation(declared *node) {
	compute := declared.at("compute")

	switch {
	case declared.kind == typeExternal && compute.present:
		c.report(RuleComputeForbidden, "ERR_COMPUTE_FORBIDDEN", compute.pointer, "nothing runs for an EXTERNAL component, so it takes no compute")
	case declared.kind != typeExternal && !compute.present:
		c.report(RuleComputeRequired, "ERR_COMPUTE_REQUIRED", declared.pointer, "needs compute.profile, such as general.standard.small, because its component runs")
	}

	needed, given := declared.component.at("spec", "workload", "volumes"), declared.at("volumes")

	for _, volume := range needed.members() {
		size := given.at(volume.name)
		least := number(volume.at("minSizeGiB").value)

		if !size.present {
			c.report(RuleVolumeAllocation, codeInvalidAllocation, size.pointer, "the component declares this volume, so the node must give its sizeGiB")
		} else if number(size.at("sizeGiB").value) < least {
			c.report(RuleVolumeAllocation, codeInvalidAllocation, size.pointer, fmt.Sprintf("is smaller than the %v GiB the component needs", least))
		}
	}

	for _, volume := range given.members() {
		if !needed.at(volume.name).present {
			c.report(RuleVolumeAllocation, codeInvalidAllocation, volume.pointer, "the component declares no volume of this name")
		}
	}
}

func (c *blueprintCheck) unboundInputs(declared *node) {
	for _, input := range declared.component.at("spec", "contract", "inputs").members() {
		if !declared.at("bindings", input.name).present && !input.at("default").present && input.at("required").value != false {
			c.report(RuleRequiredInput, "ERR_UNSATISFIED_REQUIRED_INPUT", declared.at("componentRef").pointer,
				"the component needs its input "+input.name+", and the node does not bind it", declared.within(input.place))
		}
	}
}

func isConnectionParameter(parameter place) bool {
	return originOf(parameter).namespace == namespaceConnections
}

func isImportParameter(parameter place) bool {
	return originOf(parameter).namespace == namespaceExports
}

// originOf is the placeholder of a parameter's from, or an empty one when it has
// none or it is not one whole placeholder (BP-PLACEHOLDER-001).
func originOf(parameter place) placeholder {
	text := parameter.at("from").text()

	read := readTemplate(text, originNamespaces...)
	if len(read.wrong) > 0 || len(read.found) != 1 || read.found[0].start != 0 || read.found[0].end != len(text) {
		return placeholder{}
	}

	return read.found[0]
}

// importProperties are the facts an import parameter has, with their types
// (BP-EXPORT-004).
var importProperties = map[string]string{"privateHostname": typeString, "privatePort": "integer", "privateAddress": typeString}

// binding decides the rules of one binding of a node.
func (c *blueprintCheck) binding(declared *node, binding member) {
	input := declared.input(binding.name)

	if declared.runs && !input.present {
		c.report(RuleBindingNames, codeUnknownInput, binding.pointer, "the node's component declares no input of this name")
	}

	switch {
	case binding.at("parameter").present:
		c.parameterBinding(declared, binding, input)
	case binding.at("connection").present:
		c.connectionBinding(binding, input)
	case binding.at("node").present:
		c.outputBinding(binding, input)
	case binding.at("template").present:
		c.templateBinding(declared, binding, input)
	default:
		c.valueBinding(binding, input)
	}
}

func (c *blueprintCheck) parameterBinding(declared *node, binding member, input place) {
	field, property := binding.at("parameter"), binding.at("property")
	parameter := c.parameters.at(field.text())

	if !parameter.present {
		c.report(RuleBindingNames, codeUnknownParameter, field.pointer, "the blueprint declares no parameter of this name")

		return
	}

	used := c.use(field.text())
	used.named = true

	imported := isImportParameter(parameter)

	if property.present && !imported {
		c.report(RuleImportBinding, codeInvalidImport, property.pointer, "only a parameter that imports an export has properties")
	}

	if input.present && isConnection(input) != isConnectionParameter(parameter) {
		c.report(RuleConnectionBinding, codeInvalidConnection, field.pointer, "a connection goes to a connection input, and a value to a value input")
	}

	switch {
	case isConnectionParameter(parameter), input.present && isConnection(input):
	case imported && !property.present:
		c.report(RuleImportBinding, codeInvalidImport, field.pointer, "imports an export, so the binding must name a property of it")
	case imported:
		if input.present && !valueschema.Supplies(typed(importProperties[property.text()]), input.at("schema").value) {
			c.report(RuleImportBinding, codeIncompatibleType, property.pointer, "the type of the property is not the type of the input")
		}
	case input.present:
		used.bound = append(used.bound, receiver{node: declared, name: binding.name, input: input})
	}
}

func typed(kind string) any {
	return map[string]any{"type": kind}
}

func (c *blueprintCheck) connectionBinding(binding member, input place) {
	field, name := binding.at("node"), binding.at("connection")

	if input.present && !isConnection(input) {
		c.report(RuleConnectionBinding, codeInvalidConnection, binding.pointer, "a connection cannot supply a value input")
	}

	producer := c.node(field.text())
	if producer == nil {
		c.report(RuleProvidedBinding, codeUnknownNode, field.pointer, "the blueprint has no node of this name")

		return
	}

	if !producer.runs {
		return
	}

	provided := producer.component.at("spec", "contract", "providedConnections", name.text())
	if !provided.present {
		c.report(RuleProvidedBinding, "ERR_UNKNOWN_PROVIDED_CONNECTION", name.pointer, "the node's component provides no connection of this name")

		return
	}

	if !input.present || !isConnection(input) {
		return
	}

	offered, wanted := provided.at("connection"), input.at("connection")
	lacking := slices.ContainsFunc(wanted.at("capabilities").list(), func(capability any) bool {
		return !slices.Contains(offered.at("capabilities").list(), capability)
	})

	if lacking || offered.at("protocol").value != wanted.at("protocol").value {
		c.report(RuleProvidedBinding, codeInvalidConnection, name.pointer, "must be of the input's protocol, with every capability the input needs")
	}
}

func (c *blueprintCheck) outputBinding(binding member, input place) {
	field, name := binding.at("node"), binding.at("output")

	if input.present && isConnection(input) {
		c.report(RuleConnectionBinding, codeInvalidConnection, binding.pointer, "an output cannot supply a connection input")
	}

	producer := c.node(field.text())
	if producer == nil {
		c.report(RuleOutputBinding, codeUnknownNode, field.pointer, "the blueprint has no node of this name")

		return
	}

	output := producer.output(name.text())

	switch {
	case !producer.runs:
	case !output.present:
		c.report(RuleOutputBinding, codeUnknownOutput, name.pointer, "the node's component declares no output of this name")
	case input.present && !isConnection(input) && !valueschema.Supplies(output.at("schema").value, input.at("schema").value):
		c.report(RuleValueTypes, codeIncompatibleType, name.pointer, "the type of the output is not the type of the input")
	}
}

func (c *blueprintCheck) valueBinding(binding member, input place) {
	field := binding.at("value")

	switch {
	case !input.present:
		return
	case isConnection(input):
		c.report(RuleConnectionBinding, codeInvalidConnection, binding.pointer, "a value cannot supply a connection input")

		return
	case !valueschema.Fits(input.at("schema").value, field.value):
		c.report(RuleValueTypes, codeValueConstraint, field.pointer, "does not satisfy the schema of the input")
	}

	if sensitive(input) {
		c.report(RuleValueSecret, codeSensitiveLiteral, field.pointer,
			"the input is sensitive, so its value cannot be written in the document; use a parameter")
	}
}
