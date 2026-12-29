package project

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/musher-dev/musher-cli/internal/document"
	"github.com/musher-dev/musher-cli/internal/markdown"
)

const kindDesk = "DESK"

// Desk is what a desk document says to whoever staffs the desk.
type Desk struct {
	Slug    string
	Name    string
	Purpose string
	// Charter is the desk's charter written out as one Markdown text (desk v2 §5.1), or
	// "" for a desk that states none.
	Charter string
}

// The limits of the desk specification, in characters.
const (
	longestDeskName  = 200
	longestPurpose   = 280
	longestCriterion = 280
	longestCharter   = 20000
	mostCriteria     = 12
)

const successCriteria = "successCriteria"

// charterParts are the parts of a desk's charter in the order they are written out, each
// with its heading (desk v2 §5).
var charterParts = []struct{ name, heading string }{
	{"mission", "Mission"},
	{successCriteria, "Success criteria"},
	{"owns", "Owns"},
	{"doesNotOwn", "Does not own"},
	{"priorities", "Priorities"},
	{"never", "Never"},
	{"stopsAndAsks", "Stops and asks"},
}

// LoadDesk reads a desk document for what an agent that staffs the desk is told. The
// desk is nil when the document is wrong, and the report then says why.
//
// This is not the whole of the desk specification: what is read here is held to it, and
// so are the names of the fields around it, because a misspelled one would be a limit
// that nobody is told. The rest, such as its access requirements, is not checked.
func LoadDesk(name string) (*Desk, *Report, error) {
	report := newReport()

	source, refused := parseFile(name, name)
	if source == nil {
		report.record(name, "", refused, nil)
		report.conclude()

		return nil, report, nil
	}

	root := rootOf(source)
	if !root.at("kind").is(kindDesk) {
		return nil, nil, &PathError{Path: name, Reason: "is not a desk document: its kind is not " + kindDesk}
	}

	read := &deskReader{source: source}
	desk := read.desk(root)

	report.record(name, kindDesk, read.found, nil)
	report.conclude()

	if report.Status == StatusInvalid {
		return nil, report, nil
	}

	return desk, report, nil
}

// deskReader collects what is wrong with a desk document.
type deskReader struct {
	source *document.Document
	found  []document.Diagnostic
}

func (r *deskReader) refuse(code document.Code, pointer, message string) {
	r.found = append(r.found, r.source.Diagnose(document.PhaseStructural, code, pointer, message))
}

func (r *deskReader) desk(root place) *Desk {
	r.fields(root, "specVersion", "kind", "metadata", "spec")

	if !root.at("specVersion").is("v2") {
		r.refuse(document.CodeUnsupportedSpecVersion, "/specVersion", "must be v2")
	}

	metadata, spec := root.at("metadata"), root.at("spec")
	r.fields(metadata, "slug")
	r.fields(spec, "name", "purpose", "reportsTo", "charter", "channels", "kindsOfWork", "accessRequirements")

	slug := metadata.at("slug")
	if !dnsLabel.MatchString(slug.text()) {
		r.refuse(document.CodeInvalidValue, slug.pointer, "must be a lowercase name of 2 to 63 letters, digits and hyphens")
	}

	return &Desk{
		Slug:    slug.text(),
		Name:    r.text(spec.at("name"), longestDeskName),
		Purpose: r.text(spec.at("purpose"), longestPurpose),
		Charter: r.charter(spec.at("charter")),
	}
}

// fields refuses a member that the specification does not name.
func (r *deskReader) fields(object place, known ...string) {
	if _, isObject := object.value.(map[string]any); !isObject {
		r.refuse(document.CodeInvalidType, object.pointer, "must be an object")

		return
	}

	for _, member := range object.members() {
		if !slices.Contains(known, member.name) {
			r.refuse(document.CodeUnknownField, member.pointer, "is not a field of a desk; use one of "+strings.Join(known, ", "))
		}
	}
}

// text is a text that has to be there.
func (r *deskReader) text(field place, longest int) string {
	text := field.text()
	if length := utf8.RuneCountInString(text); strings.TrimSpace(text) == "" || length > longest {
		r.refuse(document.CodeInvalidValue, field.pointer, fmt.Sprintf("must be a text of 1 to %d characters", longest))
	}

	return text
}

// charter writes a desk's charter out (desk v2 §5.1).
func (r *deskReader) charter(charter place) string {
	if !charter.present {
		return ""
	}

	names := make([]string, 0, len(charterParts))
	for _, part := range charterParts {
		names = append(names, part.name)
	}

	r.fields(charter, names...)

	var sections []string

	for _, part := range charterParts {
		stated := charter.at(part.name)
		if !stated.present {
			continue
		}

		var text string
		if part.name == successCriteria {
			text = r.criteria(stated)
		} else {
			text = r.text(stated, longestCharter)
		}

		if markdown.Read([]byte(text)).HTML {
			r.refuse("ERR_RAW_HTML", stated.pointer, "may not hold raw HTML")
		}

		sections = append(sections, "## "+part.heading+"\n\n"+strings.TrimRight(text, " \t\r\n"))
	}

	written := strings.Join(sections, "\n\n")

	switch {
	case len(sections) == 0:
		r.refuse(document.CodeInvalidValue, charter.pointer, "must hold at least one part")
	case utf8.RuneCountInString(written) > longestCharter:
		r.refuse(document.CodeInvalidValue, charter.pointer, fmt.Sprintf("must fit in %d characters when it is written out", longestCharter))
	}

	return written
}

func (r *deskReader) criteria(stated place) string {
	lines := []string{}

	for index := range stated.list() {
		criterion := stated.item(index)

		text := r.text(criterion, longestCriterion)
		if text != strings.TrimSpace(text) || strings.ContainsAny(text, "\r\n") {
			r.refuse(document.CodeInvalidValue, criterion.pointer, "must be one line, with no space around it")
		}

		lines = append(lines, "- "+text)
	}

	if len(lines) == 0 || len(lines) > mostCriteria {
		r.refuse(document.CodeInvalidValue, stated.pointer, fmt.Sprintf("must be a list of 1 to %d criteria", mostCriteria))
	}

	return strings.Join(lines, "\n")
}
