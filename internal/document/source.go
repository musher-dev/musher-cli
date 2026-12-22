package document

import (
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

// source is a document's text, prepared for yaml.v3.
//
// yaml.v3 reads YAML 1.1 where 1.1 and 1.2 differ, and the profile is YAML
// 1.2.2 (core v2 §6.2), of which JSON is a part. Scalars are resolved in
// scalar.go, and the text itself needs five corrections, or a valid document is
// refused:
//
//   - a `%YAML 1.2` directive is an error to yaml.v3;
//   - U+0085, U+2028 and U+2029 end a line in 1.1 and are plain characters in 1.2;
//   - `\/`, which some JSON encoders write, is not an escape in 1.1;
//   - `\ud83d\ude00`, how JSON escapes a character above U+FFFF, is two invalid
//     escapes to yaml.v3;
//   - in a flow collection, yaml.v3 ends `/a?b=c` at the `?` and refuses
//     `:8080`, though each is one plain scalar.
//
// Each correction swaps characters one for one, so a position in the prepared
// text is the same position in the author's file.
type source struct {
	text  string
	marks *marks
	// bangs holds the place of every "!". yaml.v3 does not report the tag "!",
	// so a node that starts at one is how it is found.
	bangs map[Position]bool
	// unprintable is the first character YAML does not allow, if there is one.
	unprintable *Position
	// lastLine is the line of the last character.
	lastLine int
}

const byteOrderMark = "\uFEFF"

// versionDirective matches a %YAML 1.2 directive among the comments, blank
// lines and directives that may come before a document.
var versionDirective = regexp.MustCompile(
	`^((?:(?:%[^\r\n]*|[ \t]*(?:#[^\r\n]*)?)[\r\n]+)*%YAML[ \t]+1\.)2([ \t\r\n])`)

func newSource(raw []byte) *source {
	text := strings.TrimPrefix(string(raw), byteOrderMark)
	text = versionDirective.ReplaceAllString(text, "${1}1${2}")

	src := &source{text: text, bangs: map[Position]bool{}}

	if src.marks = chooseMarks(text); src.marks != nil {
		src.text = src.marks.hide(text)
	}

	src.scan()

	return src
}

// scan walks the text once to record what yaml.v3 does not report.
func (s *source) scan() {
	place := Position{Line: 1, Column: 1}

	for i, char := range s.text {
		if char == '!' {
			s.bangs[place] = true
		}

		if s.unprintable == nil && !printable(char) {
			found := place
			s.unprintable = &found
		}

		s.lastLine = place.Line
		place = advance(place, char, s.text[i+utf8.RuneLen(char):])
	}
}

// find returns the place of the first token in the text that starts with
// prefix, or the zero Position.
func (s *source) find(prefix string) Position {
	place := Position{Line: 1, Column: 1}
	starts := true

	for i, char := range s.text {
		if starts && strings.HasPrefix(s.text[i:], prefix) {
			return place
		}

		starts = strings.ContainsRune(" \t\r\n[{,", char)
		place = advance(place, char, s.text[i+utf8.RuneLen(char):])
	}

	return Position{}
}

// advance moves past char, which rest follows. A CRLF pair is one line ending.
func advance(at Position, char rune, rest string) Position {
	if char == '\n' || (char == '\r' && !strings.HasPrefix(rest, "\n")) {
		return Position{Line: at.Line + 1, Column: 1}
	}

	return Position{Line: at.Line, Column: at.Column + 1}
}

// printable reports whether YAML allows a character in a document (YAML 1.2.2
// §5.1). A byte order mark is allowed only at the start, where it is gone.
func printable(char rune) bool {
	switch {
	case char == '\t', char == '\n', char == '\r', char == '\u0085':
		return true
	case char < ' ', char >= '\u007F' && char < '\u00A0':
		return false
	default:
		return char != '\uFEFF' && char != '\uFFFE' && char != '\uFFFF'
	}
}

// marks are private-use characters, none of them in the document, that stand in
// for what yaml.v3 misreads until its scalars come back.
type marks struct {
	backslash string
	question  string
	colon     string
	breaks    *strings.Replacer
	plain     *strings.Replacer
}

// chooseMarks picks characters the text does not use. It returns nil for a text
// that uses nearly all of them, which is then read as yaml.v3 reads it.
func chooseMarks(text string) *marks {
	const needed = 6

	unused := make([]string, 0, needed)

	for char := '\uE000'; char <= '\uF8FF' && len(unused) < needed; char++ {
		if !strings.ContainsRune(text, char) {
			unused = append(unused, string(char))
		}
	}

	if len(unused) < needed {
		return nil
	}

	return &marks{
		backslash: unused[0],
		question:  unused[1],
		colon:     unused[2],
		breaks:    strings.NewReplacer("\u0085", unused[3], "\u2028", unused[4], "\u2029", unused[5]),
		plain: strings.NewReplacer(unused[1], "?", unused[2], ":",
			unused[3], "\u0085", unused[4], "\u2028", unused[5], "\u2029"),
	}
}

// hide replaces what yaml.v3 misreads. An escape means something only in a
// double-quoted scalar, and which kind of scalar this is comes only from the
// parser, so hide marks the backslash everywhere and restore decides.
func (m *marks) hide(text string) string {
	var out strings.Builder

	out.Grow(len(text))

	for i := 0; i < len(text); i++ {
		rest := text[i:]

		switch {
		case rest[0] == '?' && !indicatesKey(text, i):
			out.WriteString(m.question)
		case rest[0] == ':' && startsScalar(text, i):
			out.WriteString(m.colon)
		case rest[0] != '\\' || len(rest) == 1:
			out.WriteByte(rest[0])
		case rest[1] == '/':
			out.WriteString(m.backslash + "/")

			i++
		case isSurrogatePair(rest):
			out.WriteString(m.backslash + rest[1:6] + m.backslash + rest[7:surrogatePairLen])

			i += surrogatePairLen - 1
		default:
			out.WriteString(rest[:2])

			i++
		}
	}

	return m.breaks.Replace(out.String())
}

// indicatesKey reports whether the "?" at i may start a key (`? key`), rather
// than belong to a scalar.
func indicatesKey(text string, i int) bool {
	return startsToken(text[:i]) && !continuesScalar(text[i+1:])
}

// startsScalar reports whether the ":" at i is the first character of a plain
// scalar, rather than what separates a key from its value.
func startsScalar(text string, i int) bool {
	return startsToken(text[:i]) && continuesScalar(text[i+1:])
}

// startsToken reports whether what comes after before is not part of a scalar
// that before ends with.
func startsToken(before string) bool {
	const lineOrFlow = "\r\n[{,"

	trimmed := strings.TrimRight(before, " \t")
	if trimmed == "" {
		return true
	}

	last := trimmed[len(trimmed)-1]
	if strings.IndexByte(lineOrFlow, last) >= 0 {
		return true
	}

	// An indicator is one only with a blank after it.
	return len(trimmed) < len(before) && strings.IndexByte("-?:", last) >= 0
}

// continuesScalar reports whether after can go on with a plain scalar, inside
// a flow collection or out of one.
func continuesScalar(after string) bool {
	return after != "" && strings.IndexByte(" \t\r\n,[]{}", after[0]) < 0
}

// restore returns a scalar as its author wrote it. A nil marks changed nothing.
func (m *marks) restore(value string, style yaml.Style) string {
	if m == nil {
		return value
	}

	value = m.plain.Replace(value)

	if style&yaml.DoubleQuotedStyle == 0 {
		return strings.ReplaceAll(value, m.backslash, `\`)
	}

	var out strings.Builder

	for {
		before, after, found := strings.Cut(value, m.backslash)
		out.WriteString(before)

		if !found {
			return out.String()
		}

		if strings.HasPrefix(after, "/") {
			value = after

			continue
		}

		high, rest, _ := strings.Cut(after, m.backslash)
		low := rest[:min(len(high), len(rest))]
		out.WriteRune(utf16.DecodeRune(codeUnit(high), codeUnit(low)))

		value = rest[len(low):]
	}
}

// surrogatePairLen is the length of `\ud83d\ude00`.
const surrogatePairLen = 12

func isSurrogatePair(text string) bool {
	if len(text) < surrogatePairLen || text[6] != '\\' {
		return false
	}

	return utf16.DecodeRune(codeUnit(text[1:6]), codeUnit(text[7:surrogatePairLen])) != '\uFFFD'
}

// codeUnit reads the `ud83d` of an escape, or 0 when it is not one.
func codeUnit(escape string) rune {
	digits, found := strings.CutPrefix(escape, "u")
	if !found {
		return 0
	}

	unit, err := strconv.ParseUint(digits, 16, 16)
	if err != nil {
		return 0
	}

	return rune(unit)
}
