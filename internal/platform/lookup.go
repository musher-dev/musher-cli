package platform

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// named is how a resource can be asked for.
type named struct {
	id    string
	names []string
	// where tells two of the same name apart, such as the deployment they are of.
	where string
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

		line := "  " + known.id + "  " + strings.Join(slices.Compact(known.names), ", ")
		if known.where != "" {
			line += "  of " + known.where
		}

		lines = append(lines, line)
	}

	return nil, &clierrors.CLIError{
		Message:   strconv.Itoa(len(matches)) + " " + kind + "s are named " + wanted + ":\n" + strings.Join(lines, "\n"),
		Hint:      "Give the ID of the one you mean",
		Code:      clierrors.ExitUsage,
		ErrorCode: "ERR-NAME-AMBIGUOUS",
	}
}

// resource is how one kind of thing is found.
type resource[T any] struct {
	// kind is the word for one, such as variable.
	kind string
	// in is the deployment to look in. Nil looks in the whole organization.
	in *DeploymentTarget
	// read reads one by its ID.
	read func(ctx context.Context, orgID, id string) (*T, error)
	// owner is the ID of the organization it is in, or empty when read asks for one
	// of the organization only.
	owner func(*T) string
	// list reads those that can have the name wanted. This is the place for an
	// exact-name filter of the API. Nil is for what only an ID can find.
	list     func(ctx context.Context, orgID, wanted string) ([]T, error)
	describe func(*T) named
	// hint says where to look for what there is.
	hint string
}

// find finds one thing by its ID or a name.
func find[T any](ctx context.Context, s *Service, wanted string, kind *resource[T]) (*T, error) {
	organization, err := s.Organization(ctx)
	if err != nil {
		return nil, err
	}

	if kind.in == nil && IsID(wanted) {
		item, readErr := kind.read(ctx, organization.ID, wanted)
		if readErr == nil && (kind.owner(item) == "" || kind.owner(item) == organization.ID) {
			return item, nil
		}

		if readErr != nil && !IsNotFound(readErr) {
			return nil, Failure("Could not read the "+kind.kind, readErr)
		}
		// It can still be a name that reads like an ID.
	}

	if kind.list != nil {
		items, listErr := kind.list(ctx, organization.ID, wanted)
		if listErr != nil {
			return nil, Failure("Could not look the "+kind.kind+" up", listErr)
		}

		if item, lookupErr := lookup(kind.kind, wanted, items, kind.describe); lookupErr != nil || item != nil {
			return item, lookupErr
		}
	}

	where := " in the organization " + organization.Label()
	if kind.in != nil {
		where = " in the deployment " + kind.in.Name()
	}

	return nil, &clierrors.CLIError{
		Message: "No " + kind.kind + " named " + wanted + where,
		Hint:    kind.hint,
		Code:    clierrors.ExitNotFound,
	}
}

// all reads every page of a list.
func all[T any](ctx context.Context, fetch client.PageFetcher[T]) ([]T, error) {
	page, err := client.Collect(ctx, 0, "", fetch)
	if err != nil {
		return nil, err //nolint:wrapcheck // the caller says what failed
	}

	return page.Data, nil
}

// refuse is the failure of a change that cannot happen now.
func refuse(message, hint string) error {
	return &clierrors.CLIError{Message: message, Hint: hint, Code: clierrors.ExitConflict}
}
