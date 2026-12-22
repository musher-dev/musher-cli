package project

import (
	"regexp"
	"slices"
	"strings"

	"github.com/musher-dev/musher-cli/internal/document"
)

// The namespaces the rules here read.
const (
	namespaceSelf        = "self"
	namespaceParameters  = "parameters"
	namespaceNodes       = "nodes"
	namespaceConnections = "connections"
	namespaceDeployment  = "deployment"
	namespaceExports     = "exports"
)

// reservedNamespaces is the closed set of core v2 §5.2.
var reservedNamespaces = []string{
	namespaceSelf, namespaceParameters, "variables", namespaceConnections, namespaceDeployment,
	"environment", "organization", namespaceNodes, namespaceExports,
}

var placeholderSegment = regexp.MustCompile(`^[a-z](?:[a-zA-Z0-9-]*[a-zA-Z0-9])?$`)

const (
	placeholderOpen  = "${{"
	placeholderClose = "}}"
	// placeholderEscape writes a literal opening.
	placeholderEscape = "$" + placeholderOpen
)

// placeholder is one ${{ namespace.path }} in a text.
type placeholder struct {
	namespace string
	path      []string
	// start and end are where it is in the text, its braces included.
	start, end int
}

// misplaced is a rule a placeholder breaks, with its code.
type misplaced struct {
	rule    Rule
	code    document.Code
	message string
}

// template is a text read for its placeholders (core v2 §5.2).
type template struct {
	text  string
	found []placeholder
	wrong []misplaced
}

// readTemplate reads a text at a place that permits these namespaces.
func readTemplate(text string, permitted ...string) *template {
	read := &template{text: text}

	for from := 0; ; {
		open := strings.Index(text[from:], placeholderOpen)
		if open < 0 {
			return read
		}

		open += from
		inside := open + len(placeholderOpen)

		if open > 0 && text[open-1] == '$' {
			from = inside

			continue
		}

		length := strings.Index(text[inside:], placeholderClose)
		if length < 0 {
			read.refuse(RulePlaceholderGrammar, codeMalformedPlaceholder, "a placeholder opens and is never closed")

			return read
		}

		from = inside + length + len(placeholderClose)

		segments := strings.Split(strings.TrimSpace(text[inside:inside+length]), ".")

		switch {
		case len(segments) < 2 || slices.ContainsFunc(segments, func(segment string) bool {
			return !placeholderSegment.MatchString(segment)
		}):
			read.refuse(RulePlaceholderGrammar, codeMalformedPlaceholder,
				"a placeholder must be a namespace and names joined with dots; write $${{ for a literal ${{")
		case !slices.Contains(reservedNamespaces, segments[0]):
			read.refuse(RulePlaceholderReserved, codeUnknownNamespace, "a placeholder names a namespace that does not exist")
		case !slices.Contains(permitted, segments[0]):
			read.refuse(RulePlaceholderPermitted, codeNamespaceNotPermitted,
				"a placeholder names a namespace that cannot be used here; use "+strings.Join(permitted, " or "))
		default:
			read.found = append(read.found, placeholder{namespace: segments[0], path: segments[1:], start: open, end: from})
		}
	}
}

func (t *template) refuse(rule Rule, code document.Code, message string) {
	t.wrong = append(t.wrong, misplaced{rule: rule, code: code, message: message})
}

// constant is the text of a template that has no placeholder.
func (t *template) constant() (string, bool) {
	return unescaped(t.text), len(t.found) == 0 && len(t.wrong) == 0
}

func unescaped(text string) string {
	return strings.ReplaceAll(text, placeholderEscape, placeholderOpen)
}

// refuseTemplate reports what is wrong with the placeholders of a template.
func (c *check) refuseTemplate(pointer string, read *template) {
	for _, wrong := range read.wrong {
		c.report(wrong.rule, wrong.code, pointer, wrong.message)
	}
}
