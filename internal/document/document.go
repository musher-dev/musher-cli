// Package document reads Musher documents (components, blueprints, listings, agents
// and project configs) and checks them against the released specifications, without a
// network.
//
// It runs the first two phases of core v2 §6. [Parse] is the parser phase: the
// restricted YAML profile every family shares. [Document.ValidateStructure] is
// the structural phase: the family's JSON Schema. Passing both does not make a
// document valid, because the rules a schema cannot express come after them.
package document

import (
	"slices"
	"strconv"
	"strings"
)

// Document is a document that passed the parser phase.
type Document struct {
	file string
	text string
	root *node
}

// node is a value of a document and where it was written.
type node struct {
	value any
	// at is where to send a reader: a member's key, an item's first character.
	at      Position
	members map[string]*node
	// names are the members' in the order they were written.
	names []string
	items []*node
}

// File is the name the document was parsed under.
func (d *Document) File() string {
	return d.file
}

// Text is the document as its author wrote it, byte for byte.
func (d *Document) Text() string {
	return d.text
}

// Value is the document as JSON values: nil, bool, int64, float64, string,
// []any and map[string]any. A whole number is an int64 however it is written,
// so 8080 and 8080.0 are one value, as they are to JSON Schema.
func (d *Document) Value() any {
	return d.root.value
}

// Names lists the members of the object at a JSON Pointer in the order they were
// written, which [Document.Value] does not keep. It is empty when no object is
// there.
func (d *Document) Names(pointer string) []string {
	current := d.root

	for _, token := range splitPointer(pointer) {
		if current = current.child(token); current == nil {
			return nil
		}
	}

	return slices.Clone(current.names)
}

// Position finds where the value at a JSON Pointer was written: a member at its
// key, an item at its first character. A pointer to something the document does
// not hold, such as a missing field, finds the deepest value above it that is
// there.
func (d *Document) Position(pointer string) Position {
	return d.locate(splitPointer(pointer))
}

func (d *Document) locate(tokens []string) Position {
	current := d.root

	for _, token := range tokens {
		next := current.child(token)
		if next == nil {
			break
		}

		current = next
	}

	return current.at
}

func (n *node) child(token string) *node {
	if n.members != nil {
		return n.members[token]
	}

	index, err := strconv.Atoi(token)
	if err != nil || index < 0 || index >= len(n.items) {
		return nil
	}

	return n.items[index]
}

// Diagnose reports a condition at a JSON Pointer of the document, with its
// severity taken from the code.
func (d *Document) Diagnose(phase Phase, code Code, pointer, message string) Diagnostic {
	return d.diagnose(phase, code, pointer, message, d.Position(pointer))
}

func (d *Document) diagnose(phase Phase, code Code, pointer, message string, place Position) Diagnostic {
	return Diagnostic{
		Code:     code,
		Severity: code.severity(),
		Phase:    phase,
		Pointer:  pointer,
		Message:  message,
		File:     d.file,
		Line:     place.Line,
		Column:   place.Column,
	}
}

var (
	pointerEscaper   = strings.NewReplacer("~", "~0", "/", "~1")
	pointerUnescaper = strings.NewReplacer("~1", "/", "~0", "~")
)

// Pointer is the JSON Pointer to a member or item, given each name or index on
// the way to it.
func Pointer(tokens ...string) string {
	var pointer strings.Builder

	for _, token := range tokens {
		pointer.WriteByte('/')
		pointer.WriteString(pointerEscaper.Replace(token))
	}

	return pointer.String()
}

func splitPointer(pointer string) []string {
	if pointer == "" {
		return nil
	}

	tokens := strings.Split(strings.TrimPrefix(pointer, "/"), "/")
	for i, token := range tokens {
		tokens[i] = pointerUnescaper.Replace(token)
	}

	return tokens
}
