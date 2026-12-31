package project

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"unicode"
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
	// Position is the one that the agent fills, or nil. A desk's document never says who
	// fills which (desk v2 §4.1), so one that was read from a file has none.
	Position *Position
}

// Position is a post at a desk, with its key among the desk's.
type Position struct {
	Key   string
	Title string
}

// The limits of the desk specification, in characters.
const (
	longestDeskName  = 200
	longestPurpose   = 280
	longestCriterion = 280
	longestTitle     = 200
	longestCharter   = 20000
	mostCriteria     = 12
	mostPositions    = 32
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

// Problem says what keeps a desk that did not come from a file from being told to an
// agent, or "" when nothing does. A desk of a file is held to the same rules where they are
// stated. A text from elsewhere may also hold nothing that steers a terminal.
func (d *Desk) Problem() string {
	for _, part := range []struct{ what, problem string }{
		{"handle", slugProblem(d.Slug)},
		{"name", cmp.Or(textProblem(d.Name, longestDeskName), steerProblem(d.Name))},
		{"purpose", cmp.Or(textProblem(d.Purpose, longestPurpose), steerProblem(d.Purpose))},
		{"charter", cmp.Or(htmlProblem(d.Charter), charterProblem(d.Charter), steerProblem(d.Charter))},
		{"position", d.Position.problem()},
	} {
		if part.problem != "" {
			return "its " + part.what + " " + part.problem
		}
	}

	return ""
}

func (p *Position) problem() string {
	if p == nil {
		return ""
	}

	return cmp.Or(slugProblem(p.Key), textProblem(p.Title, longestTitle), lineProblem(p.Title), steerProblem(p.Title))
}

// The rules of a desk's texts. Each answers what is wrong with one, or "".

func slugProblem(slug string) string {
	if dnsLabel.MatchString(slug) {
		return ""
	}

	return "must be a lowercase name of 2 to 63 letters, digits and hyphens"
}

func textProblem(text string, longest int) string {
	if strings.TrimSpace(text) != "" && utf8.RuneCountInString(text) <= longest {
		return ""
	}

	return fmt.Sprintf("must be a text of 1 to %d characters", longest)
}

func lineProblem(text string) string {
	if text == strings.TrimSpace(text) && !strings.ContainsAny(text, "\r\n") {
		return ""
	}

	return "must be one line, with no space around it"
}

func htmlProblem(text string) string {
	if markdown.Read([]byte(text)).HTML {
		return "may not hold raw HTML"
	}

	return ""
}

// charterProblem is about a charter that is written out.
func charterProblem(written string) string {
	if utf8.RuneCountInString(written) <= longestCharter {
		return ""
	}

	return fmt.Sprintf("must fit in %d characters when it is written out", longestCharter)
}

func steerProblem(text string) string {
	if strings.ContainsFunc(text, func(char rune) bool {
		return (unicode.IsControl(char) && char != '\n' && char != '\t') || unicode.Is(unicode.Bidi_Control, char)
	}) {
		return "may not hold control characters"
	}

	return ""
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
	r.fields(spec, "name", "purpose", "reportsTo", "positions", "charter", "channels", "kindsOfWork", "accessRequirements")

	slug := metadata.at("slug")
	if problem := slugProblem(slug.text()); problem != "" {
		r.refuse(document.CodeInvalidValue, slug.pointer, problem)
	}

	r.positions(spec.at("positions"))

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
	if problem := textProblem(text, longest); problem != "" {
		r.refuse(document.CodeInvalidValue, field.pointer, problem)
	}

	return text
}

// positions checks the positions a desk has. Nothing here says which one an agent fills,
// so none is told (DESK-POSITION-001 and 002).
func (r *deskReader) positions(stated place) {
	if !stated.present {
		return
	}

	if _, isObject := stated.value.(map[string]any); !isObject {
		r.refuse(document.CodeInvalidType, stated.pointer, "must be an object")

		return
	}

	positions := stated.members()
	if len(positions) > mostPositions {
		r.refuse(document.CodeInvalidValue, stated.pointer, fmt.Sprintf("must hold at most %d positions", mostPositions))
	}

	for _, position := range positions {
		if problem := slugProblem(position.name); problem != "" {
			r.refuse(document.CodeInvalidValue, stated.pointer, "the key of a position "+problem)
		}

		r.fields(position.place, "title")

		title := position.at("title")
		if !title.present {
			r.refuse(document.CodeMissingField, position.pointer, "must have a title")

			continue
		}

		if problem := lineProblem(r.text(title, longestTitle)); problem != "" {
			r.refuse(document.CodeInvalidValue, title.pointer, problem)
		}
	}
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

		if problem := htmlProblem(text); problem != "" {
			r.refuse("ERR_RAW_HTML", stated.pointer, problem)
		}

		sections = append(sections, "## "+part.heading+"\n\n"+strings.TrimRight(text, " \t\r\n"))
	}

	written := strings.Join(sections, "\n\n")

	problem := charterProblem(written)
	if len(sections) == 0 {
		problem = "must hold at least one part"
	}

	if problem != "" {
		r.refuse(document.CodeInvalidValue, charter.pointer, problem)
	}

	return written
}

func (r *deskReader) criteria(stated place) string {
	lines := []string{}

	for index := range stated.list() {
		criterion := stated.item(index)

		text := r.text(criterion, longestCriterion)
		if problem := lineProblem(text); problem != "" {
			r.refuse(document.CodeInvalidValue, criterion.pointer, problem)
		}

		lines = append(lines, "- "+text)
	}

	if len(lines) == 0 || len(lines) > mostCriteria {
		r.refuse(document.CodeInvalidValue, stated.pointer, fmt.Sprintf("must be a list of 1 to %d criteria", mostCriteria))
	}

	return strings.Join(lines, "\n")
}
