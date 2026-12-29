package platform

import (
	"context"
	"slices"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// SelectWork lists the work of a whole worklist that is not read from the platform, as
// ListWork does. The cursor is the ID of the last piece of work that was listed.
func SelectWork(items []client.WorkItem, input *ListWorkInput) (*client.Page[WorkRecord], error) {
	start := 0

	if input.Cursor != "" {
		start = 1 + slices.IndexFunc(items, func(item client.WorkItem) bool { return item.ID == input.Cursor })
		if start == 0 {
			return nil, clierrors.UsageFailure("--cursor "+input.Cursor+" is of another list",
				"This one is read from this machine. Start again without --cursor")
		}
	}

	page := &client.Page[WorkRecord]{}

	for index := start; index < len(items); index++ {
		record := WorkRecordOf(&items[index])
		if !input.selects(record) {
			continue
		}

		if input.Limit > 0 && len(page.Data) == input.Limit {
			page.Meta = client.PageMeta{HasMore: true, NextCursor: page.Data[len(page.Data)-1].ID}

			break
		}

		page.Data = append(page.Data, *record)
	}

	return page, nil
}

// NoSuchWork is the error for work that a desk does not have.
func NoSuchWork(desk, work string) error { return noSuchWork(deskPlace{wanted: desk}, work) }

// WorkWriter is who keeps a desk's worklist on a machine of theirs, or nil when it is
// changed on Musher. It says how old the copy there is, and is worth no failure.
func (s *Service) WorkWriter(ctx context.Context, wanted string) *client.DeskWriter {
	place, err := s.desk(ctx, wanted)
	if err != nil {
		return nil
	}

	page, err := s.api.ListCopiedWork(ctx, place.orgID, place.id, 1, "")
	if err != nil {
		return nil
	}

	return page.Writer
}
