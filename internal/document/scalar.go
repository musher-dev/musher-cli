package document

import (
	"math"
	"regexp"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// maxSafeInteger is the largest integer binary64 holds exactly (CORE-YAML-013).
const maxSafeInteger = 1<<53 - 1

// The numbers of the YAML 1.2 core schema (YAML 1.2.2 §10.3.2).
var (
	corePlainInteger = regexp.MustCompile(`^[-+]?\d+$`)
	coreRadixInteger = regexp.MustCompile(`^0(?:o[0-7]+|x[0-9a-fA-F]+)$`)
	coreFloat        = regexp.MustCompile(`^[-+]?(?:\.\d+|\d+(?:\.\d*)?)(?:[eE][-+]?\d+)?$`)
	coreNotFinite    = regexp.MustCompile(`^(?:[-+]?\.(?:inf|Inf|INF)|\.(?:nan|NaN|NAN))$`)
)

// resolveScalar reads a scalar by the YAML 1.2 core schema, which is the only
// one the profile allows. It does not use the tag yaml.v3 resolved: that reads
// 0777 as octal, 1_000 as a number and 2026-01-01 as a time. It reports false
// for a number outside what the profile allows.
func resolveScalar(text string, style yaml.Style) (any, bool) {
	const quoted = yaml.DoubleQuotedStyle | yaml.SingleQuotedStyle | yaml.LiteralStyle | yaml.FoldedStyle
	if style&quoted != 0 {
		return text, true
	}

	switch text {
	case "", "~", "null", "Null", "NULL":
		return nil, true
	case "true", "True", "TRUE":
		return true, true
	case "false", "False", "FALSE":
		return false, true
	}

	if !strings.ContainsRune("+-.0123456789", rune(text[0])) {
		return text, true
	}

	switch {
	case corePlainInteger.MatchString(text):
		return safeInteger(text, 10)
	case coreRadixInteger.MatchString(text):
		if text[1] == 'o' {
			return safeInteger(text[2:], 8)
		}

		return safeInteger(text[2:], 16)
	case coreFloat.MatchString(text):
		return finiteNumber(text)
	case coreNotFinite.MatchString(text):
		return nil, false
	default:
		return text, true
	}
}

func safeInteger(digits string, base int) (any, bool) {
	number, err := strconv.ParseInt(digits, base, 64)
	if err != nil || number > maxSafeInteger || number < -maxSafeInteger {
		return nil, false
	}

	return number, true
}

// finiteNumber reads a decimal. A whole one is held to the integer range too:
// 1e20 is an integer to JSON Schema, and rounds like any other.
func finiteNumber(text string) (any, bool) {
	number, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return nil, false
	}

	if number != math.Trunc(number) {
		return number, true
	}

	if math.Abs(number) > maxSafeInteger {
		return nil, false
	}

	return int64(number), true
}
