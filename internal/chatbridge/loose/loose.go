// Package loose reads the JSON of an agent's harness. What a harness sends is up to the
// harness, so each member is looked at before it is used, and one of another type counts
// as missing. One that changed loses only itself.
package loose

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/musher-dev/musher-cli/internal/chatbridge/wire"
)

// Object is a JSON object. A missing one has no members.
type Object map[string]any

// Parse reads an object. It reports false for anything else.
func Parse(text []byte) (Object, bool) {
	decoder := json.NewDecoder(bytes.NewReader(text))
	// What goes back goes back as it came, and a time keeps its digits.
	decoder.UseNumber()

	var members map[string]any
	if err := decoder.Decode(&members); err != nil || members == nil {
		return nil, false
	}

	return members, true
}

// Of is a value that is an object, or a missing one.
func Of(value any) Object {
	members, ok := value.(map[string]any)
	if !ok {
		return nil
	}

	return members
}

// Text is a member that is a text and not empty.
func (o Object) Text(name string) *string {
	if value, ok := o[name].(string); ok && value != "" {
		return &value
	}

	return nil
}

// Object is a member that is an object.
func (o Object) Object(name string) Object { return Of(o[name]) }

// Rows are the objects in the first of these members that is a list.
func (o Object) Rows(names ...string) []Object {
	for _, name := range names {
		if items, ok := o[name].([]any); ok {
			return RowsOf(items)
		}
	}

	return nil
}

// RowsOf are the objects in a value that is a list.
func RowsOf(value any) []Object {
	items, _ := value.([]any) //nolint:errcheck // what is no list has no rows

	var rows []Object

	for _, item := range items {
		if row := Of(item); row != nil {
			rows = append(rows, row)
		}
	}

	return rows
}

// Whole is a member that is a whole number.
func (o Object) Whole(name string) *int64 {
	number, ok := o[name].(json.Number)
	if !ok {
		return nil
	}

	if value, err := number.Int64(); err == nil {
		return &value
	}

	value, err := number.Float64()
	if err != nil || value != float64(int64(value)) {
		return nil
	}

	return new(int64(value))
}

// TextOf is the text of a message, which is one, or a list of parts.
func TextOf(content any) string {
	if text, ok := content.(string); ok {
		return text
	}

	var text strings.Builder

	for _, part := range RowsOf(content) {
		if Value(part.Text("type")) == "text" {
			text.WriteString(Value(part.Text("text")))
		}
	}

	return text.String()
}

// MomentOf is a time of a harness: seconds or milliseconds since 1970, or already a text.
func MomentOf(said any) *string {
	switch said := said.(type) {
	case string:
		return &said
	case json.Number:
		seconds, err := said.Float64()
		if err != nil {
			return nil
		}

		milliseconds := seconds * 1000
		if seconds > 1e12 {
			milliseconds = seconds
		}

		return new(wire.Timestamp(time.UnixMilli(int64(milliseconds))))
	default:
		return nil
	}
}

// Spelled is what a harness said as a text, and other when it said nothing.
func Spelled(said any, other string) string {
	switch said := said.(type) {
	case nil:
		return other
	case string:
		return said
	case json.Number:
		return said.String()
	default:
		text, err := json.Marshal(said)
		if err != nil {
			return fmt.Sprint(said)
		}

		return string(text)
	}
}

// IsTrue reports whether a harness means yes: an error is either a flag or a text.
func IsTrue(said any) bool {
	switch said := said.(type) {
	case nil:
		return false
	case bool:
		return said
	case string:
		return said != ""
	case json.Number:
		return said.String() != "0"
	default:
		return true
	}
}

// Value is what a pointer leads to, or the zero value.
func Value[T any](pointer *T) T {
	if pointer == nil {
		var zero T

		return zero
	}

	return *pointer
}
