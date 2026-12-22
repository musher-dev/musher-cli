package valueschema

import (
	"encoding/json"
	"maps"
	"math"
	"slices"
)

// Same says whether two schemas are one: they differ at most in the order of a
// mapping or of a set, required or enum (BP-PARAM-002).
func Same(one, other any) bool {
	return key(one) == key(other)
}

// key is a text two equal values share. encoding/json writes a mapping's members
// in order.
func key(value any) string {
	text, _ := json.Marshal(normal(value, "")) //nolint:errcheck,errchkjson // a document's values always encode

	return string(text)
}

func normal(value any, name string) any {
	switch parent := value.(type) {
	case []any:
		members := make([]any, 0, len(parent))
		for _, item := range parent {
			members = append(members, normal(item, ""))
		}

		if name == keyRequired || name == keyEnum {
			slices.SortFunc(members, func(a, b any) int {
				if key(a) < key(b) {
					return -1
				}

				return 1
			})
		}

		return members
	case map[string]any:
		members := make(map[string]any, len(parent))
		for field, item := range parent {
			members[field] = normal(item, field)
		}

		return members
	default:
		return value
	}
}

// Conflicts lists the keywords that leave several schemas no value in common, by
// the conditions of BP-PARAM-002. It is empty when one may satisfy them all. A
// pattern is never compared with another.
func Conflicts(schemas []any) []string {
	found := map[string]bool{}

	conflicts(schemas, func(name string) { found[name] = true })

	return slices.Sorted(maps.Keys(found))
}

func conflicts(schemas []any, report func(string)) {
	if len(schemas) < 2 {
		return
	}

	shared, joined := sharedType(schemas)
	if !joined {
		report(keyType)

		return
	}

	for _, schema := range schemas {
		if members := list(schema, keyEnum); members != nil && !slices.ContainsFunc(members, func(value any) bool {
			return fitsAll(schemas, value)
		}) {
			report(keyEnum)
		}
	}

	switch shared {
	case typeString:
		crossed(schemas, keyMinLength, keyMaxLength, report)
	case typeInteger, typeNumber:
		numericConflicts(schemas, shared == typeInteger, report)
	case typeArray:
		arrayConflicts(schemas, report)
	case typeObject:
		objectConflicts(schemas, report)
	}
}

// sharedType is the type of a value every schema could take: an integer is also a
// number.
func sharedType(schemas []any) (string, bool) {
	shared := Type(schemas[0])

	for _, schema := range schemas[1:] {
		switch name := Type(schema); {
		case name == shared:
		case name == typeInteger && shared == typeNumber, name == typeNumber && shared == typeInteger:
			shared = typeInteger
		default:
			return "", false
		}
	}

	return shared, true
}

func fitsAll(schemas []any, value any) bool {
	return !slices.ContainsFunc(schemas, func(schema any) bool { return !Fits(schema, value) })
}

// crossed reports a lower bound above an upper one, and returns the lower.
func crossed(schemas []any, least, most string, report func(string)) float64 {
	low, high := 0.0, math.Inf(1)

	for _, schema := range schemas {
		if bound, stated := number(member(schema, least)); stated {
			low = max(low, bound)
		}

		if bound, stated := number(member(schema, most)); stated {
			high = min(high, bound)
		}
	}

	if low > high {
		report(least)
		report(most)
	}

	return low
}

// limit is the tightest bound on one side, and the keyword that states it.
type limit struct {
	at      float64
	open    bool
	keyword string
}

func numericConflicts(schemas []any, whole bool, report func(string)) {
	low := tightest(schemas, "minimum", "exclusiveMinimum", func(a, b float64) bool { return a > b })
	high := tightest(schemas, "maximum", "exclusiveMaximum", func(a, b float64) bool { return a < b })

	if low.keyword == "" || high.keyword == "" {
		return
	}

	empty := low.at > high.at || low.at == high.at && (low.open || high.open)

	if whole {
		first, last := math.Ceil(low.at), math.Floor(high.at)
		if low.open {
			first = math.Floor(low.at) + 1
		}

		if high.open {
			last = math.Ceil(high.at) - 1
		}

		empty = first > last
	}

	if empty {
		report(low.keyword)
		report(high.keyword)
	}
}

func tightest(schemas []any, closed, open string, tighter func(a, b float64) bool) limit {
	var found limit

	for _, schema := range schemas {
		for _, keyword := range []string{closed, open} {
			bound, stated := number(member(schema, keyword))
			if !stated {
				continue
			}

			if found.keyword == "" || tighter(bound, found.at) || bound == found.at && keyword == open {
				found = limit{at: bound, open: keyword == open, keyword: keyword}
			}
		}
	}

	return found
}

func arrayConflicts(schemas []any, report func(string)) {
	if crossed(schemas, keyMinItems, keyMaxItems, report) == 0 {
		return
	}

	conflicts(members(schemas, keyItems), func(name string) { report(keyItems + "/" + name) })
}

// objectConflicts looks at each required property: a closed object holds only
// what every closed schema declares, and an entry map holds any name of its
// grammar.
func objectConflicts(schemas []any, report func(string)) {
	var open, closed []any

	for _, schema := range schemas {
		if IsEntryMap(schema) {
			open = append(open, schema)
		} else {
			closed = append(closed, schema)
		}
	}

	for _, schema := range closed {
		for _, required := range list(schema, keyRequired) {
			name, _ := required.(string) //nolint:errcheck // Check refuses another type

			undeclared := slices.ContainsFunc(closed, func(other any) bool {
				return member(member(other, keyProperties), name) == nil
			})

			switch {
			case undeclared:
				report(keyRequired)
				report(keyProperties)
			case len(open) > 0 && !entryName.MatchString(name):
				report(keyRequired)
				report(keyAdditionalProperties)
			default:
				property := append(members(members(closed, keyProperties), name), members(open, keyAdditionalProperties)...)
				conflicts(property, func(keyword string) { report(keyProperties + "/" + name + "/" + keyword) })
			}
		}
	}
}

func members(schemas []any, name string) []any {
	found := make([]any, 0, len(schemas))
	for _, schema := range schemas {
		found = append(found, member(schema, name))
	}

	return found
}

func number(value any) (float64, bool) {
	switch number := value.(type) {
	case int64:
		return float64(number), true
	case float64:
		return number, true
	default:
		return 0, false
	}
}
