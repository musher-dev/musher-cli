package document

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

// The bounds of the profile (core v2 §6.2).
const (
	// MaxBytes is the size of the largest document. A reader of untrusted files
	// needs no more than one byte beyond it.
	MaxBytes = 1 << 20

	maxDepth       = 64
	maxScalarBytes = 64 << 10
)

// Parse reads a document under the Musher YAML profile (core v2 §6.2), the
// parser phase every family shares. The file name is only recorded, for
// diagnostics. A document that breaks the profile returns nil and at least one
// diagnostic; a document returned comes with none.
func Parse(file string, raw []byte) (*Document, []Diagnostic) {
	reader := &profileReader{doc: &Document{file: file}}

	// Size is measured first, because it bounds the work of everything after.
	if len(raw) > MaxBytes {
		reader.reject(CodeDocumentTooLarge, Position{},
			fmt.Sprintf("the document is over the limit of %d bytes", MaxBytes))

		return nil, reader.found
	}

	if !utf8.Valid(raw) {
		reader.reject(CodeInvalidUTF8, malformedUTF8(raw), "the document is not valid UTF-8")

		return nil, reader.found
	}

	reader.doc.text = string(raw)
	reader.src = newSource(raw)

	if root := reader.compose(); root != nil {
		reader.doc.root = reader.read(root, 0)
	}

	if len(reader.found) > 0 {
		return nil, reader.found
	}

	return reader.doc, nil
}

func malformedUTF8(raw []byte) Position {
	place := Position{Line: 1, Column: 1}

	for len(raw) > 0 {
		char, size := utf8.DecodeRune(raw)
		if char == utf8.RuneError && size == 1 {
			break
		}

		raw = raw[size:]
		place = advance(place, char, string(raw[:min(1, len(raw))]))
	}

	return place
}

// profileReader turns YAML nodes into a document and records each rule of the
// profile they break.
type profileReader struct {
	doc   *Document
	src   *source
	found []Diagnostic
}

func (r *profileReader) reject(code Code, at Position, message string) {
	r.found = append(r.found, r.doc.diagnose(PhaseParser, code, "", message, at))
}

// compose returns the stream's one document, or nil after recording why there
// is not exactly one.
func (r *profileReader) compose() *yaml.Node {
	if r.src.unprintable != nil {
		r.reject(CodeInvalidYAML, *r.src.unprintable, "YAML does not allow this control character")

		return nil
	}

	decoder := yaml.NewDecoder(strings.NewReader(r.src.text))

	var first, second yaml.Node

	err := decoder.Decode(&first)

	switch {
	case errors.Is(err, io.EOF):
		r.reject(CodeInvalidYAML, Position{}, "the file holds no document")

		return nil
	case err != nil:
		r.rejectSyntax(err)

		return nil
	}

	err = decoder.Decode(&second)

	switch {
	case errors.Is(err, io.EOF):
		return first.Content[0]
	case err != nil:
		r.rejectSyntax(err)
	default:
		r.reject(CodeMultipleDocuments, Position{Line: second.Line, Column: second.Column},
			secondDocumentMessage)
	}

	return nil
}

var (
	syntaxErrorLine = regexp.MustCompile(`^line (\d+): `)
	// yaml.v3 counts lines from zero in what its parser reports, and from one
	// in what its scanner does. These are the parser's messages.
	parserMessage = regexp.MustCompile(`^did not find expected (?:',' or|'-' indicator|key$|node content$|<)`)
	documentEnd   = regexp.MustCompile(`(?m)^\.{3}(?:[ \t\r]|$)`)
)

// rejectSyntax records an error of yaml.v3. Some of them are rules of the
// profile, which it meets first.
func (r *profileReader) rejectSyntax(err error) {
	message := strings.TrimPrefix(err.Error(), "yaml: ")
	place := Position{Line: 1}

	// An error on the first line names no line.
	if match := syntaxErrorLine.FindStringSubmatch(message); match != nil {
		message = strings.TrimPrefix(message, match[0])

		if line, parseErr := strconv.Atoi(match[1]); parseErr == nil {
			place.Line = line
		}

		if parserMessage.MatchString(message) {
			// It puts the end of the file on a line of its own.
			place.Line = min(place.Line+1, r.src.lastLine)
		}
	}

	_, alias, unanchored := strings.Cut(message, "unknown anchor '")

	switch {
	case unanchored:
		place = cmp.Or(r.src.find("*"+strings.TrimSuffix(alias, "' referenced")), place)
		r.reject(CodeAnchorOrAlias, place, aliasMessage)
	case message == "did not find expected alphabetic or numeric character":
		// An anchor or alias with no name, such as *.png.
		r.reject(CodeAnchorOrAlias, place, "an anchor or alias is not allowed; quote a value that starts with & or *")
	case strings.Contains(message, "exceeded max depth"):
		r.reject(CodeDepthExceeded, place, depthMessage)
	case message == "did not find expected <document start>" && documentEnd.MatchString(r.src.text):
		r.reject(CodeMultipleDocuments, place, secondDocumentMessage)
	default:
		r.reject(CodeInvalidYAML, place, "the document is not valid YAML: "+message)
	}
}

const secondDocumentMessage = "the file holds a second document; put it in a file of its own"

const aliasMessage = "an alias is not allowed; quote a value that starts with *"

var depthMessage = fmt.Sprintf("the document nests deeper than %d levels", maxDepth)

// read converts a node and everything under it.
func (r *profileReader) read(from *yaml.Node, depth int) *node {
	place := Position{Line: from.Line, Column: from.Column}
	into := &node{at: place}

	if depth > maxDepth {
		r.reject(CodeDepthExceeded, place, depthMessage)

		return into
	}

	if from.Kind == yaml.AliasNode {
		r.reject(CodeAnchorOrAlias, place, aliasMessage)

		return into
	}

	if from.Anchor != "" {
		r.reject(CodeAnchorOrAlias, place, "an anchor is not allowed; quote a value that starts with &")
	}

	r.checkTag(from, place)

	switch from.Kind {
	case yaml.MappingNode:
		r.readMapping(from, into, depth)
	case yaml.SequenceNode:
		r.readSequence(from, into, depth)
	default:
		r.readScalar(from, into)
	}

	return into
}

func (r *profileReader) checkTag(from *yaml.Node, place Position) {
	if from.Style&yaml.TaggedStyle == 0 && !r.src.bangs[place] {
		return
	}

	// The mapping `!tag key: value` starts at its key's tag. Report that once.
	if last := len(r.found) - 1; last >= 0 && r.found[last].Code == CodeExplicitTag &&
		r.found[last].Line == place.Line && r.found[last].Column == place.Column {
		return
	}

	r.reject(CodeExplicitTag, place, "a tag is not allowed; quote a value that starts with !")
}

func (r *profileReader) readMapping(from *yaml.Node, into *node, depth int) {
	into.members = make(map[string]*node, len(from.Content)/2)
	value := make(map[string]any, len(from.Content)/2)
	into.value = value

	for i := 0; i+1 < len(from.Content); i += 2 {
		key := r.read(from.Content[i], depth+1)
		member := r.read(from.Content[i+1], depth+1)
		member.at = key.at

		name, isString := key.value.(string)

		switch {
		case from.Content[i].Kind == yaml.AliasNode, depth == maxDepth:
			// The key is already rejected, and was not read.
		case !isString:
			r.reject(CodeNonStringKey, key.at, "a key must be a string; quote it")
		case name == "<<":
			r.reject(CodeMergeKey, key.at, "a merge key (<<) is not allowed; write the fields out")
		case into.members[name] != nil:
			r.reject(CodeDuplicateKey, key.at,
				fmt.Sprintf("the key %q is already on line %d", name, into.members[name].at.Line))
		default:
			into.members[name] = member
			into.names = append(into.names, name)
			value[name] = member.value
		}
	}
}

func (r *profileReader) readSequence(from *yaml.Node, into *node, depth int) {
	into.items = make([]*node, 0, len(from.Content))
	value := make([]any, 0, len(from.Content))

	for _, content := range from.Content {
		item := r.read(content, depth+1)
		into.items = append(into.items, item)
		value = append(value, item.value)
	}

	into.value = value
}

func (r *profileReader) readScalar(from *yaml.Node, into *node) {
	text := r.src.marks.restore(from.Value, from.Style)

	if len(text) > maxScalarBytes {
		r.reject(CodeScalarTooLong, into.at,
			fmt.Sprintf("the value is %d bytes; the limit is %d", len(text), maxScalarBytes))
	}

	value, valid := resolveScalar(text, from.Style)
	if !valid {
		r.reject(CodeInvalidNumber, into.at,
			fmt.Sprintf("a number must be finite, and a whole number within ±%d; quote it to keep it as text", maxSafeInteger))
	}

	into.value = value
}
