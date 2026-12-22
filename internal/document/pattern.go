package document

import (
	"errors"
	"fmt"
	"regexp"
	"regexp/syntax"
	"strconv"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"

	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// What ECMA-262 means by `\s` and by the line endings `.` stops at, as members
// of a Go character class. Go's own `\s` is ASCII, and its `.` stops only at \n.
const (
	ecmaSpaces  = `\t\n\v\f\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}`
	ecmaEndings = `\n\r\x{2028}\x{2029}`
	// ecmaNonSpaces is every character that is not in ecmaSpaces: a class cannot
	// hold a negated class.
	ecmaNonSpaces = `\x{0}-\x{8}\x{e}-\x{1f}!-\x{9f}\x{a1}-\x{167f}\x{1681}-\x{1fff}\x{200b}-\x{2027}` +
		`\x{202a}-\x{202e}\x{2030}-\x{205e}\x{2060}-\x{2fff}\x{3001}-\x{fefe}\x{ff00}-\x{10ffff}`
)

const (
	// unicodeEscape is the length of `\u001f`.
	unicodeEscape = 6
	// controls is how many control characters `\cX` names.
	controls = 32
)

var (
	codePointEscape = regexp.MustCompile(`^\\u\{[0-9a-fA-F]+\}`)
	controlEscape   = regexp.MustCompile(`^\\c[A-Za-z]`)
)

// ecmaPattern is a schema's pattern. It prints as the schema wrote it.
type ecmaPattern struct {
	*regexp.Regexp

	written string
}

func (p *ecmaPattern) String() string {
	return p.written
}

// CompilePattern compiles a `pattern` with Go's engine. JSON Schema writes
// patterns in ECMA-262, which spells some constructs in a way Go refuses
// (`\u001f`) and others in a way Go reads differently (`\s`, `.`).
func CompilePattern(pattern string) (jsonschema.Regexp, error) {
	translated, err := translatePattern(pattern)
	if err != nil {
		return nil, err
	}

	compiled, err := regexp.Compile(translated)

	var refused *syntax.Error
	if errors.As(err, &refused) && refused.Code == syntax.ErrInvalidRepeatSize {
		compiled, err = regexp.Compile(unrollGroups(splitBounds(translated)))
	}

	if err != nil {
		return nil, clierrors.Errorf("pattern %q: %w", pattern, err)
	}

	return &ecmaPattern{Regexp: compiled, written: pattern}, nil
}

var (
	patternAtom = regexp.MustCompile(`^(?s:\\x\{[0-9a-fA-F]+\}|\\.|\[(?:\\.|[^\]\\])*\]|.)`)
	atomBounds  = regexp.MustCompile(`^\{(\d+)(,?)(\d*)\}`)
)

// splitBounds writes the bounds of a single character or class that Go refuses,
// those over 1000, as several: `a{0,1024}` becomes `a{0,1000}a{0,24}`.
func splitBounds(pattern string) string {
	var out strings.Builder

	for pattern != "" {
		atom := patternAtom.FindString(pattern)
		pattern = pattern[len(atom):]

		out.WriteString(atom)

		match := atomBounds.FindStringSubmatch(pattern)
		if match == nil {
			continue
		}

		pattern = pattern[len(match[0]):]

		if atom == ")" {
			out.WriteString(match[0])
		} else {
			out.WriteString(splitBound(atom, match[1], match[2], match[3]))
		}
	}

	return out.String()
}

// splitBound is the bounds of one atom, with the atom again before each further
// one.
func splitBound(atom, from, comma, upTo string) string {
	const largest = 1000

	least, err := strconv.Atoi(from)
	if err != nil {
		return "{" + from + comma + upTo + "}"
	}

	if upTo == "" {
		var out strings.Builder

		for ; least > largest; least -= largest {
			out.WriteString("{" + strconv.Itoa(largest) + "}" + atom)
		}

		return out.String() + "{" + strconv.Itoa(least) + comma + "}"
	}

	most, err := strconv.Atoi(upTo)
	if err != nil || most < least {
		return "{" + from + comma + upTo + "}"
	}

	var out strings.Builder

	for ; most > largest; most -= largest {
		part := min(least, largest)
		least -= part

		out.WriteString("{" + strconv.Itoa(part) + "," + strconv.Itoa(largest) + "}" + atom)
	}

	return out.String() + "{" + strconv.Itoa(least) + "," + strconv.Itoa(most) + "}"
}

var bounds = regexp.MustCompile(`^\{(\d+),(\d+)\}`)

// unrollGroups writes out each outermost group that has bounds: `(ab){1,3}`
// becomes `(ab)(ab)?(ab)?`, which matches the same text. Go refuses nested
// bounds whose product is over 1000, and ECMA-262 has no such limit.
func unrollGroups(pattern string) string {
	var out strings.Builder

	written, opened, depth, inClass := 0, 0, 0, false

	for i := 0; i < len(pattern); i++ {
		switch char := pattern[i]; {
		case char == '\\':
			i++
		case inClass:
			inClass = char != ']'
		case char == '[':
			inClass = true
		case char == '(':
			if depth == 0 {
				opened = i
			}

			depth++
		case char == ')':
			depth--

			match := bounds.FindStringSubmatch(pattern[i+1:])
			if depth > 0 || match == nil {
				continue
			}

			group := pattern[opened : i+1]
			out.WriteString(pattern[written:opened] + repeat(group, match[1], match[2]))

			i += len(match[0])
			written = i + 1
		}
	}

	return out.String() + pattern[written:]
}

// repeat writes a group out from its least to its most times.
func repeat(group, least, most string) string {
	low, lowErr := strconv.Atoi(least)
	high, highErr := strconv.Atoi(most)

	if lowErr != nil || highErr != nil || high < low {
		return group + "{" + least + "," + most + "}"
	}

	return strings.Repeat(group, low) + strings.Repeat(group+"?", high-low)
}

func translatePattern(pattern string) (string, error) {
	var out strings.Builder

	inClass := false

	for i := 0; i < len(pattern); i++ {
		rest := pattern[i:]

		switch {
		case rest[0] == '\\' && len(rest) > 1:
			escape, length, err := translateEscape(rest, inClass)
			if err != nil {
				return "", clierrors.Errorf("pattern %q: %w", pattern, err)
			}

			out.WriteString(escape)

			i += length - 1
		case rest[0] == '.' && !inClass:
			out.WriteString("[^" + ecmaEndings + "]")
		case rest[0] == '[' && inClass:
			// Go would read [: as the start of a named class.
			out.WriteString(`\[`)
		default:
			switch rest[0] {
			case '[':
				inClass = true
			case ']':
				inClass = false
			}

			out.WriteByte(rest[0])
		}
	}

	return out.String(), nil
}

// translateEscape translates the escape text starts with, and returns how much
// of text it was.
func translateEscape(text string, inClass bool) (translated string, length int, err error) {
	switch {
	case codePointEscape.MatchString(text):
		escape := codePointEscape.FindString(text)

		return `\x` + escape[len(`\u`):], len(escape), nil
	case text[1] == 'u' && len(text) >= unicodeEscape:
		return `\x{` + text[2:unicodeEscape] + `}`, unicodeEscape, nil
	case text[1] == 's' && inClass:
		return ecmaSpaces, 2, nil
	case text[1] == 's':
		return "[" + ecmaSpaces + "]", 2, nil
	case text[1] == 'S' && !inClass:
		return "[^" + ecmaSpaces + "]", 2, nil
	case text[1] == 'S':
		return ecmaNonSpaces, 2, nil
	case text[1] == 'c' && controlEscape.MatchString(text):
		return fmt.Sprintf(`\x{%x}`, text[2]%controls), len(`\cJ`), nil
	default:
		return text[:2], 2, nil
	}
}
