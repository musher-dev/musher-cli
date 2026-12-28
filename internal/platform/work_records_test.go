package platform_test

import (
	"context"
	"slices"
	"testing"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/platform"
)

// olderPlatform has the desk work routes and no worklists: each of those is a 404.
type olderPlatform struct {
	fakeWorklist

	record client.WorkRecord
	phase  string
	taken  client.TakeWorkRecordInput
	ended  *client.EndWorkRecordInput
	// endErr is what ending answers.
	endErr error
}

func older() *olderPlatform {
	return &olderPlatform{
		fail: notFound(),
		record: client.WorkRecord{
			ID: workID(1), Title: testTitle, WorkLink: testLink, Phase: "IN_PROGRESS", Holder: &me,
		},
	}
}

func (f *olderPlatform) ListWorkRecords(
	_ context.Context, _, _, phase string, _ int, _ string,
) (*client.Page[client.WorkRecord], error) {
	f.phase = phase

	return &client.Page[client.WorkRecord]{Data: []client.WorkRecord{f.record}}, nil
}

func (f *olderPlatform) TakeWorkRecord(
	_ context.Context, _, _ string, input client.TakeWorkRecordInput,
) (*client.WorkRecord, error) {
	f.taken = input

	return &f.record, nil
}

func (f *olderPlatform) EndWorkRecord(
	_ context.Context, _, _, _ string, input *client.EndWorkRecordInput,
) (*client.WorkRecord, error) {
	f.ended = input

	return &f.record, f.endErr
}

func TestDeskWorkOnAPlatformBeforeWorklists(t *testing.T) {
	t.Parallel()

	api := older()
	service := platform.New(api, platform.Scope{})

	page, err := service.ListWork(t.Context(), platform.ListWorkInput{Desk: testDeskID, Phase: platform.WorkUnfinished})
	if err != nil || len(page.Data) != 1 || api.phase != "UNFINISHED" {
		t.Fatalf("ListWork() = %+v, %v, phase %q", page, err, api.phase)
	}

	if record := page.Data[0]; record.ID != workID(1) || record.WorkLink != testLink || record.ResultLinks == nil {
		t.Errorf("record = %+v", record)
	}

	page, err = service.ListWork(t.Context(), platform.ListWorkInput{Desk: testDeskID, Phase: client.WorkBacklog})
	if err != nil || len(page.Data) != 0 {
		t.Errorf("ListWork(BACKLOG) = %+v, %v, want none", page, err)
	}

	record, err := service.TakeWork(t.Context(), testDeskID, platform.TakeWorkInput{Title: testTitle, WorkLink: testLink})
	if err != nil || record.ID != workID(1) || api.taken != (client.TakeWorkRecordInput{Title: testTitle, WorkLink: testLink}) {
		t.Errorf("TakeWork() = %+v, %v, taken %+v", record, err, api.taken)
	}

	input := &platform.EndWorkInput{
		EndsAs: platform.WorkUnfinished, UnfinishedReason: platform.UnfinishedBlocked,
		Summary: "No access", ResultLinks: []string{testLink},
	}
	if _, err = service.EndWork(t.Context(), testDeskID, workID(1), input); err != nil {
		t.Fatal(err)
	}

	if got := api.ended; got.EndsAs != "UNFINISHED" || got.UnfinishedReason != "BLOCKED" || got.Summary != "No access" ||
		!slices.Equal(got.ResultLinks, input.ResultLinks) {
		t.Errorf("ended = %+v", got)
	}

	if len(api.writes) > 0 {
		t.Errorf("writes = %v, want none on the worklist", api.writes)
	}
}

func TestDeskWorkRefusalsBeforeWorklists(t *testing.T) {
	t.Parallel()

	api := older()
	api.endErr = notFound()
	service := platform.New(api, platform.Scope{})

	_, err := service.EndWork(t.Context(), testDeskID, workID(1), &platform.EndWorkInput{EndsAs: platform.WorkDone})
	wantMessage(t, err, clierrors.ExitNotFound, "No work with the id")

	api.endErr = conflict(client.SlugImmutableState)
	_, err = service.EndWork(t.Context(), testDeskID, workID(1), &platform.EndWorkInput{EndsAs: platform.WorkDone})
	wantMessage(t, err, clierrors.ExitConflict, "Could not end the work")

	_, err = service.GetWork(t.Context(), testDeskID, workID(1))
	wantMessage(t, err, clierrors.ExitNotFound, "does not have worklists yet")
}
