package valueschema

import (
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/musher-dev/musher-cli/internal/document"
)

const (
	encodingHex       = "HEX"
	encodingBase64    = "BASE64"
	encodingBase64URL = "BASE64URL"
)

const letters = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"

// alphabets are the characters each encoding of a generator draws from
// (BP-PARAM-004).
var alphabets = map[string]string{
	encodingHex:       "0123456789abcdef",
	encodingBase64:    letters + "+/",
	encodingBase64URL: letters + "-_",
}

func generated(generator any) (size int64, encoding string) {
	const defaultBytes = 32

	size, stated := member(generator, "byteLength").(int64)
	if !stated {
		size = defaultBytes
	}

	encoding, stated = member(generator, "encoding").(string)
	if !stated {
		encoding = encodingHex
	}

	return size, encoding
}

// GeneratedLength is how many characters every string of a generator has
// (BP-PARAM-004).
func GeneratedLength(generator any) int64 {
	switch size, encoding := generated(generator); encoding {
	case encodingBase64:
		return (size + 2) / 3 * 4
	case encodingBase64URL:
		return (4*size + 2) / 3
	default:
		return 2 * size
	}
}

// GeneratorConflicts lists the keywords of a schema that some string of a
// generator fails (BP-PARAM-002, BP-PARAM-017).
func GeneratorConflicts(generator, schema any) []string {
	if Type(schema) != typeString {
		return []string{keyType}
	}

	var found []string

	// A generator has more outputs than an enum has members.
	if list(schema, keyEnum) != nil {
		found = append(found, keyEnum)
	}

	length := float64(GeneratedLength(generator))
	if least, stated := number(member(schema, keyMinLength)); stated && length < least {
		found = append(found, keyMinLength)
	}

	if most, stated := number(member(schema, keyMaxLength)); stated && length > most {
		found = append(found, keyMaxLength)
	}

	if pattern, stated := member(schema, keyPattern).(string); stated && !matchesEvery(pattern, positions(generator)) {
		found = append(found, keyPattern)
	}

	return found
}

// positions are the characters each place of a generated string can hold.
// BASE64 pads the end.
func positions(generator any) []string {
	size, encoding := generated(generator)
	found := slices.Repeat([]string{alphabets[encoding]}, int(GeneratedLength(generator)))

	if encoding == encodingBase64 {
		for padding := range (3 - size%3) % 3 {
			found[len(found)-1-int(padding)] = "="
		}
	}

	return found
}

// atom is one character of a pattern, and how often it repeats.
type atom struct {
	matches     jsonschema.Regexp
	least, most int
}

var patternPart = regexp.MustCompile(`^(\\.|\[(?:\\.|[^\]\\])*\]|.)(?:([*+?])|\{(\d+)(,?)(\d*)\})?`)

// atoms splits a pattern of the value-schema profile, which has no groups. It
// reports false for an anchor inside the pattern.
func atoms(pattern string) (found []atom, start, end, readable bool) {
	body, start := strings.CutPrefix(pattern, "^")

	// A $ after an odd number of backslashes is an escaped one.
	if before, last := strings.CutSuffix(body, "$"); last && (len(before)-len(strings.TrimRight(before, `\`)))%2 == 0 {
		body, end = before, true
	}

	for body != "" {
		part := patternPart.FindStringSubmatch(body)
		if len(part) == 0 || part[1] == "^" || part[1] == "$" {
			return nil, start, end, false
		}

		single, err := document.CompilePattern("^" + part[1] + "$")
		if err != nil {
			return nil, start, end, false
		}

		least, most := repeats(part[2], part[3], part[4], part[5])
		found = append(found, atom{matches: single, least: least, most: most})
		body = body[len(part[0]):]
	}

	return found, start, end, true
}

func repeats(symbol, from, comma, upTo string) (least, most int) {
	switch symbol {
	case "*":
		return 0, math.MaxInt
	case "+":
		return 1, math.MaxInt
	case "?":
		return 0, 1
	}

	if from == "" {
		return 1, 1
	}

	least, _ = strconv.Atoi(from) //nolint:errcheck // the pattern matched digits, few enough to fit

	switch {
	case comma == "":
		return least, least
	case upTo == "":
		return least, math.MaxInt
	}

	most, _ = strconv.Atoi(upTo) //nolint:errcheck // see above

	return least, most
}

// state is a place in a pattern: an atom, and how often it has matched.
type state struct{ atom, count int }

// matcher runs a pattern over a string one character at a time, holding every
// place it could be at.
type matcher struct {
	atoms []atom
	start bool
	end   bool
}

// matchesEvery says whether a pattern matches every string that holds, at each
// position, one of that position's characters. It is true for a pattern it
// cannot read, which nothing is then said about.
func matchesEvery(pattern string, positions []string) bool {
	parts, start, end, readable := atoms(pattern)
	if !readable {
		return true
	}

	run := &matcher{atoms: parts, start: start, end: end}
	initial := run.settle(map[state]bool{{}: true})
	frontier := map[string]map[state]bool{fingerprint(initial): initial}

	if !end && run.accepts(initial) {
		return true
	}

	for _, allowed := range positions {
		next, alive := run.advance(frontier, initial, allowed)
		if !alive {
			return false
		}

		frontier = next
	}

	for _, states := range frontier {
		if !run.accepts(states) {
			return false
		}
	}

	return true
}

// advance reads one more character, any of those allowed. It reports false when one
// of them leaves nothing that could still match.
func (m *matcher) advance(
	frontier map[string]map[state]bool, initial map[state]bool, allowed string,
) (next map[string]map[state]bool, alive bool) {
	next = map[string]map[state]bool{}

	for _, states := range frontier {
		for _, char := range allowed {
			after := m.step(states, initial, string(char))

			switch {
			case !m.end && m.accepts(after):
				// It has matched, whatever comes next.
			case len(after) == 0:
				return nil, false
			default:
				next[fingerprint(after)] = after
			}
		}
	}

	return next, true
}

func (m *matcher) accepts(states map[state]bool) bool {
	return states[state{atom: len(m.atoms)}]
}

// settle adds every place that is reached without another character.
func (m *matcher) settle(states map[state]bool) map[state]bool {
	queue := slices.Collect(maps.Keys(states))

	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]

		if current.atom == len(m.atoms) || current.count < m.atoms[current.atom].least {
			continue
		}

		if next := (state{atom: current.atom + 1}); !states[next] {
			states[next] = true
			queue = append(queue, next)
		}
	}

	return states
}

func (m *matcher) step(states, initial map[state]bool, char string) map[state]bool {
	next := map[state]bool{}

	for place := range states {
		if place.atom == len(m.atoms) {
			continue
		}

		part := m.atoms[place.atom]
		if place.count >= part.most || !part.matches.MatchString(char) {
			continue
		}

		// Past the least, a repeat without an end is one place.
		count := place.count + 1
		if part.most == math.MaxInt {
			count = min(count, part.least)
		}

		next[state{atom: place.atom, count: count}] = true
	}

	// A pattern without ^ can begin at any character.
	if !m.start {
		maps.Copy(next, initial)
	}

	return m.settle(next)
}

func fingerprint(states map[state]bool) string {
	var text strings.Builder

	for _, place := range slices.SortedFunc(maps.Keys(states), func(a, b state) int {
		if a.atom != b.atom {
			return a.atom - b.atom
		}

		return a.count - b.count
	}) {
		text.WriteString(strconv.Itoa(place.atom) + ":" + strconv.Itoa(place.count) + ",")
	}

	return text.String()
}
