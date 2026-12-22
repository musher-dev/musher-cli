package project

import (
	"slices"
	"strconv"

	"github.com/musher-dev/musher-cli/internal/document"
)

// place is a value of a document and where it is, or where it would be.
type place struct {
	source  *document.Document
	pointer string
	value   any
	// present tells a value that is null from one that is not there.
	present bool
}

// member is a member of an object, with its name.
type member struct {
	place

	name string
}

func rootOf(source *document.Document) place {
	return place{source: source, value: source.Value(), present: true}
}

// at is a place further in.
func (p place) at(names ...string) place {
	for _, name := range names {
		object, _ := p.value.(map[string]any) //nolint:errcheck // a nil map holds nothing
		value, present := object[name]
		p = place{source: p.source, pointer: p.pointer + document.Pointer(name), value: value, present: present}
	}

	return p
}

// members are an object's, in the order the document has them, which decides
// which of two that disagree is the later one.
func (p place) members() []member {
	if _, isObject := p.value.(map[string]any); !isObject {
		return nil
	}

	names := p.source.Names(p.pointer)
	found := make([]member, 0, len(names))

	for _, name := range names {
		found = append(found, member{place: p.at(name), name: name})
	}

	return found
}

// sorted are an object's members by name, in UTF-8 order.
func (p place) sorted() []member {
	found := p.members()

	slices.SortFunc(found, func(a, b member) int {
		if a.name < b.name {
			return -1
		}

		return 1
	})

	return found
}

// text is a string, or "" when there is none.
func (p place) text() string {
	text, _ := p.value.(string) //nolint:errcheck // see above

	return text
}

// is says whether the value is this string.
func (p place) is(text string) bool {
	return p.value == any(text)
}

// list is a sequence, or nil when there is none.
func (p place) list() []any {
	items, _ := p.value.([]any) //nolint:errcheck // see above

	return items
}

// item is a member of a sequence, which must have it.
func (p place) item(index int) place {
	return place{
		source: p.source, pointer: p.pointer + document.Pointer(strconv.Itoa(index)), value: p.list()[index], present: true,
	}
}
