package client_test

import (
	"net/http"
	"testing"

	"github.com/musher-dev/musher-cli/internal/client"
)

const workRecordJSON = `{
	"id": "work-1", "deskId": "desk-1", "workKey": null, "kindOfWorkName": null, "agentId": null,
	"holder": {"kind": "MEMBER", "id": "user-1"},
	"title": "Keep filters", "workLink": "https://example.com/12", "phase": "IN_PROGRESS",
	"unfinishedReason": null, "summary": null, "resultLinks": [],
	"takenAt": "2026-12-23T10:00:00Z", "endedAt": null
}`

func TestListWorkRecords(t *testing.T) {
	t.Parallel()

	api, seen := recordingMock(t, http.StatusOK, `{"data": [`+workRecordJSON+`], "meta": {"hasMore": false}}`)

	page, err := api.ListWorkRecords(t.Context(), "org-1", "desk-1", client.WorkInProgress, 20, "")
	if err != nil {
		t.Fatalf("ListWorkRecords() error = %v", err)
	}

	if seen.path != "/v1/organizations/org-1/desks/desk-1/work" || seen.query != "limit=20&phase=IN_PROGRESS" {
		t.Errorf("request = %s?%s", seen.path, seen.query)
	}

	if len(page.Data) != 1 || page.Data[0].TakenAt.IsZero() || !page.Data[0].EndedAt.IsZero() {
		t.Errorf("page = %+v", page)
	}
}

func TestTakeAndEndWorkRecord(t *testing.T) {
	t.Parallel()

	api, seen := recordingMock(t, http.StatusCreated, workRecordJSON)

	record, err := api.TakeWorkRecord(t.Context(), "org-1", "desk-1", client.TakeWorkRecordInput{
		Title: "Keep filters", WorkLink: "https://example.com/12",
	})
	if err != nil {
		t.Fatalf("TakeWorkRecord() error = %v", err)
	}

	if seen.body != `{"title":"Keep filters","workLink":"https://example.com/12"}` {
		t.Errorf("take body = %s", seen.body)
	}

	if _, err := api.EndWorkRecord(t.Context(), "org-1", "desk-1", record.ID, &client.EndWorkRecordInput{
		EndsAs: "UNFINISHED", UnfinishedReason: "BLOCKED",
	}); err != nil {
		t.Fatalf("EndWorkRecord() error = %v", err)
	}

	if seen.path != "/v1/organizations/org-1/desks/desk-1/work/work-1:end" ||
		seen.body != `{"endsAs":"UNFINISHED","unfinishedReason":"BLOCKED"}` {
		t.Errorf("end = %s %s", seen.path, seen.body)
	}
}
