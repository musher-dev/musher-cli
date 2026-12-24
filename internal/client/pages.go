package client

import (
	"context"
	"iter"

	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
)

// MaxPageSize is the largest page a list route serves.
const MaxPageSize = 100

// PageFetcher reads one page of a list: at most limit items, from cursor on.
type PageFetcher[T any] func(ctx context.Context, limit int, cursor string) (*Page[T], error)

// Pages walks a list page by page from cursor, "" being its start. It stops
// after limit items, or at the end of the list when limit is 0 or less.
//
// A server that sends a cursor twice would be read forever, so that is an error:
// the caller would otherwise take part of a list for the whole of it.
func Pages[T any](ctx context.Context, limit int, cursor string, fetch PageFetcher[T]) iter.Seq2[*Page[T], error] {
	return func(yield func(*Page[T], error) bool) {
		seen := map[string]bool{cursor: true}

		for remaining := limit; ; {
			size := MaxPageSize
			if limit > 0 {
				size = min(size, remaining)
			}

			page, err := fetch(ctx, size, cursor)
			if err != nil {
				yield(nil, err)

				return
			}

			if page == nil {
				return
			}

			remaining -= len(page.Data)

			if !yield(page, nil) || !page.Meta.HasMore || page.Meta.NextCursor == "" || (limit > 0 && remaining <= 0) {
				return
			}

			cursor = page.Meta.NextCursor
			if seen[cursor] {
				yield(nil, repoerrors.Errorf("the server sent the same page cursor twice"))

				return
			}

			seen[cursor] = true
		}
	}
}

// Collect reads a list into one page: up to limit items from cursor, or the
// rest of the list when limit is 0 or less. Its Meta says whether more is left
// and where to go on from.
func Collect[T any](ctx context.Context, limit int, cursor string, fetch PageFetcher[T]) (*Page[T], error) {
	all := &Page[T]{Data: []T{}}

	for page, err := range Pages(ctx, limit, cursor, fetch) {
		if err != nil {
			return nil, err
		}

		all.Data = append(all.Data, page.Data...)
		all.Meta = page.Meta
	}

	return all, nil
}
