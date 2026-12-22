package project

import (
	"regexp"
	"slices"
	"strings"

	"github.com/musher-dev/musher-cli/internal/valueschema"
)

// outputNamed is what a ${{ nodes... }} placeholder names, or false when it does
// not have the shape <node>.outputs.<output>.
func outputNamed(found placeholder) (node, output string, named bool) {
	const parts = 3
	if found.namespace != namespaceNodes || len(found.path) != parts || found.path[1] != "outputs" {
		return "", "", false
	}

	return found.path[0], found.path[2], true
}

// templateBinding decides the rules of a binding that composes a text from
// parameters and outputs (blueprint v2 §4.2.1).
func (c *blueprintCheck) templateBinding(declared *node, binding member, input place) {
	field := binding.at("template")
	into := receiver{node: declared, name: binding.name, input: input}

	if input.present && isConnection(input) {
		c.report(RuleConnectionBinding, codeInvalidConnection, binding.pointer, "a text cannot supply a connection input")
	}

	read := readTemplate(field.text(), namespaceParameters, namespaceNodes)
	if len(read.wrong) > 0 {
		c.refuseTemplate(field.pointer, read)

		return
	}

	if input.present && !isConnection(input) && valueschema.Type(input.at("schema").value) != typeString {
		c.report(RuleTemplateNames, codeIncompatibleType, field.pointer, "a template makes a text, and the input does not take one")
	}

	// public says that everything the template holds is in the document or public.
	public := true

	for _, found := range read.found {
		if found.namespace == namespaceParameters {
			c.templateParameter(field.pointer, found, into)

			public = false

			continue
		}

		output := c.templateOutput(field.pointer, found)
		public = public && output.present && !sensitive(output)
	}

	if binding.at("format").is("URL") && !isURL(read) {
		c.report(RuleTemplateURL, "ERR_INVALID_TEMPLATE", field.pointer,
			"must start with its scheme, such as https:, and hold only characters a URL can have")
	}

	if input.present && sensitive(input) && public {
		c.report(RuleLiteralSecret, codeSensitiveLiteral, field.pointer,
			"the input is sensitive, and the template holds nothing but public text; put a parameter or a sensitive output in it")
	}
}

func (c *blueprintCheck) templateParameter(pointer string, found placeholder, into receiver) {
	parameter := c.parameters.at(found.path[0])
	if !parameter.present || len(found.path) > 2 {
		c.report(RuleTemplateNames, codeUnknownParameter, pointer, "a placeholder names no parameter that the blueprint declares")

		return
	}

	used := c.use(found.path[0])
	imported, property := isImportParameter(parameter), ""

	if len(found.path) > 1 {
		property = found.path[1]
	}

	switch {
	case imported && importProperties[property] == "":
		used.named = true

		c.report(RuleImportBinding, codeInvalidImport, pointer, "a placeholder names a parameter that imports an export, and must name a property of it")
	case !imported && property != "":
		used.named = true

		c.report(RuleImportBinding, codeInvalidImport, pointer, "a placeholder names a property of a parameter that imports no export")
	case isConnectionParameter(parameter):
		c.report(RuleConnectionBinding, codeInvalidConnection, pointer, "a placeholder names a connection, which is not a value")
	default:
		used.named = true

		if into.input.present && !into.among(used.templated) {
			used.templated = append(used.templated, into)
		}
	}
}

// templateOutput finds the output a placeholder names, which is not present when
// there is none or its component is not known.
func (c *blueprintCheck) templateOutput(pointer string, found placeholder) place {
	name, output, named := outputNamed(found)
	if !named {
		c.report(RuleTemplateNames, codeUnknownOutput, pointer, "a placeholder in nodes must be <node>.outputs.<output>")

		return place{}
	}

	producer := c.node(name)

	switch {
	case producer == nil:
		c.report(RuleTemplateNames, codeUnknownNode, pointer, "a placeholder names no node of the blueprint")

		return place{}
	case !producer.runs:
		return place{}
	}

	from := producer.output(output)
	scalar := []string{typeString, "integer", "number", "boolean"}

	switch {
	case !from.present:
		c.report(RuleTemplateNames, codeUnknownOutput, pointer, "a placeholder names no output of the node's component")
	case !slices.Contains(scalar, valueschema.Type(from.at("schema").value)):
		c.report(RuleTemplateNames, codeIncompatibleType, pointer, "a placeholder names an output that is not a text, a number or a boolean")
	}

	return from
}

var (
	urlScheme = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:`)
	urlText   = regexp.MustCompile(`^[A-Za-z0-9\-._~:/?#\[\]@!$&'()*+,;=%]*$`)
)

// isURL says whether a template makes a URL: its scheme is literal text, and its
// literal text holds only the characters of RFC 3986 (BP-BIND-010).
func isURL(read *template) bool {
	first := len(read.text)
	if len(read.found) > 0 {
		first = read.found[0].start
	}

	var literal strings.Builder

	from := 0

	for _, found := range read.found {
		literal.WriteString(unescaped(read.text[from:found.start]))

		from = found.end
	}

	literal.WriteString(unescaped(read.text[from:]))

	return urlScheme.MatchString(unescaped(read.text[:first])) && urlText.MatchString(literal.String())
}
