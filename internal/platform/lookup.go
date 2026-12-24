package platform

import (
	"slices"
	"strconv"
	"strings"

	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// named is how a resource can be asked for.
type named struct {
	id    string
	names []string
}

// lookup finds the one item that wanted names, or returns nil. Every name that is
// not a route of its own is looked up here.
//
// An ID wins over a name, and a name in the same case over one in another. Several
// matches are an error that lists them: taking the first would act on whichever
// the server happened to sort first.
func lookup[T any](kind, wanted string, items []T, describe func(*T) named) (*T, error) {
	exact, folded := []*T{}, []*T{}

	for index := range items {
		item := &items[index]
		known := describe(item)

		switch {
		case strings.EqualFold(known.id, wanted):
			return item, nil
		case slices.Contains(known.names, wanted):
			exact = append(exact, item)
		case slices.ContainsFunc(known.names, func(name string) bool { return strings.EqualFold(name, wanted) }):
			folded = append(folded, item)
		}
	}

	matches := exact
	if len(matches) == 0 {
		matches = folded
	}

	switch len(matches) {
	case 0:
		return nil, nil //nolint:nilnil // the caller says what is missing, and where to look
	case 1:
		return matches[0], nil
	}

	lines := make([]string, 0, len(matches))
	for _, match := range matches {
		known := describe(match)
		lines = append(lines, "  "+known.id+"  "+strings.Join(slices.Compact(known.names), ", "))
	}

	return nil, &clierrors.CLIError{
		Message:   strconv.Itoa(len(matches)) + " " + kind + "s are named " + wanted + ":\n" + strings.Join(lines, "\n"),
		Hint:      "Give the ID of the one you mean",
		Code:      clierrors.ExitUsage,
		ErrorCode: "ERR-NAME-AMBIGUOUS",
	}
}
