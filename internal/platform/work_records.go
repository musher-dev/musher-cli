package platform

import (
	"context"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// How `musher desk work` works on a platform-api before 52.0.0, which keeps work
// records and has no worklists. The CLI that can use worklists has to be out before
// production has them. Remove this file, and internal/client/work_records.go, once
// production runs 52.0.0 or later.

// errBeforeWorklists is why a worklist could not be read: the platform is older. Only
// reading finds it, so nothing was written yet when a use case goes on here.
var errBeforeWorklists = clierrors.Newf("the platform has no worklists")

func recordOf(kept *client.WorkRecord) *WorkRecord {
	record := &WorkRecord{
		ID: kept.ID, DeskID: kept.DeskID, Title: kept.Title, WorkLink: kept.WorkLink,
		Phase: kept.Phase, UnfinishedReason: kept.UnfinishedReason, Summary: kept.Summary,
		ResultLinks: kept.ResultLinks, Checks: []client.WorkItemCheck{}, Holder: kept.Holder,
		TakenAt: kept.TakenAt, EndedAt: kept.EndedAt,
	}

	if record.ResultLinks == nil {
		record.ResultLinks = []string{}
	}

	return record
}

func (s *Service) listRecords(
	ctx context.Context, place deskPlace, input ListWorkInput,
) (*client.Page[WorkRecord], error) {
	if input.Phase == client.WorkBacklog || input.Phase == client.WorkReady {
		// Work was recorded only once somebody took it.
		return &client.Page[WorkRecord]{}, nil
	}

	kept, err := client.Collect(ctx, input.Limit, input.Cursor,
		func(ctx context.Context, limit int, cursor string) (*client.Page[client.WorkRecord], error) {
			return s.api.ListWorkRecords(ctx, place.orgID, place.id, input.Phase, limit, cursor)
		})
	if err != nil {
		return nil, deskFailure("Could not list the desk's work", place.wanted, err)
	}

	page := &client.Page[WorkRecord]{Meta: kept.Meta}
	for index := range kept.Data {
		page.Data = append(page.Data, *recordOf(&kept.Data[index]))
	}

	return page, nil
}

func (s *Service) takeRecord(ctx context.Context, place deskPlace, input TakeWorkInput) (*WorkRecord, error) {
	kept, err := s.api.TakeWorkRecord(ctx, place.orgID, place.id, client.TakeWorkRecordInput{
		Title: input.Title, WorkLink: input.WorkLink,
	})
	if err != nil {
		return nil, takeFailure(place, err)
	}

	return recordOf(kept), nil
}

func (s *Service) endRecord(
	ctx context.Context, place deskPlace, work string, input *EndWorkInput,
) (*WorkRecord, error) {
	kept, err := s.api.EndWorkRecord(ctx, place.orgID, place.id, work, &client.EndWorkRecordInput{
		EndsAs: input.EndsAs, UnfinishedReason: input.UnfinishedReason,
		Summary: input.Summary, ResultLinks: input.ResultLinks,
	})

	switch {
	case err == nil:
		return recordOf(kept), nil
	case IsNotFound(err):
		return nil, noSuchWork(place, work)
	default:
		return nil, Failure("Could not end the work", err)
	}
}
