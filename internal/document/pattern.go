package document

import (
	"errors"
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
)

// unicodeEscape is the length of `\u001f`.
const unicodeEscape = 6

// ecmaPattern is a schema's pattern. It prints as the schema wrote it.
type ecmaPattern struct {
	*regexp.Regexp

	written string
}

func (p *ecmaPattern) String() string {
	return p.written
}

// compilePattern compiles a `pattern` with Go's engine. JSON Schema writes
// patterns in ECMA-262, which spells some constructs in a way Go refuses
// (`\u001f`) and others in a way Go reads differently (`\s`, `.`).
func compilePattern(pattern string) (jsonschema.Regexp, error) {
	translated, err := translatePattern(pattern)
	if err != nil {
		return nil, err
	}

	compiled, err := regexp.Compile(translated)

	var refused *syntax.Error
	if errors.As(err, &refused) && refused.Code == syntax.ErrInvalidRepeatSize {
		compiled, err = regexp.Compile(unrollGroups(translated))
	}

	if err != nil {
		return nil, clierrors.Errorf("pattern %q: %w", pattern, err)
	}

	return &ecmaPattern{Regexp: compiled, written: pattern}, nil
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
	case text[1] == 'u' && len(text) >= unicodeEscape:
		return `\x{` + text[2:unicodeEscape] + `}`, unicodeEscape, nil
	case text[1] == 's' && inClass:
		return ecmaSpaces, 2, nil
	case text[1] == 's':
		return "[" + ecmaSpaces + "]", 2, nil
	case text[1] == 'S' && !inClass:
		return "[^" + ecmaSpaces + "]", 2, nil
	case text[1] == 'S':
		return "", 0, clierrors.Errorf(`\S inside a character class has no translation`)
	default:
		return text[:2], 2, nil
	}
}
