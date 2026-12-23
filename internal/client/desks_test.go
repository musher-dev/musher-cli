package client_test

import (
	"net/http"
	"testing"

	"github.com/musher-dev/musher-cli/internal/client"
)

const workRecordJSON = `{
	"id": "work-1", "deskId": "desk-1", "workKey": "bug-fix", "kindOfWorkName": "Bug fix",
	"title": "Keep filters", "workLink": "https://example.com/12", "phase": "IN_PROGRESS",
	"unfinishedReason": null, "summary": null, "resultLinks": [],
	"takenAt": "2026-12-23T10:00:00Z", "endedAt": null
}`

func TestListDesks(t *testing.T) {
	t.Parallel()

	api, seen := recordingMock(t, http.StatusOK, `{"data": [
		{"id": "desk-1", "name": "Product engineering", "handle": "product-engineering",
		 "purpose": "Planned changes", "phase": "OPEN", "readiness": {"ready": true, "missing": []}}
	], "meta": {"hasMore": true, "nextCursor": "next"}}`)

	page, err := api.ListDesks(t.Context(), "org-1", 100, "cur")
	if err != nil {
		t.Fatalf("ListDesks() error = %v", err)
	}

	if seen.path != "/v1/organizations/org-1/desks" || seen.query != "cursor=cur&limit=100" {
		t.Errorf("request = %s?%s", seen.path, seen.query)
	}

	if len(page.Data) != 1 || !page.Data[0].Readiness.Ready || page.Meta.NextCursor != "next" {
		t.Errorf("page = %+v", page)
	}
}

func TestGetDesk(t *testing.T) {
	t.Parallel()

	api, seen := recordingMock(t, http.StatusOK, `{
		"id": "desk-1", "handle": "product-engineering", "phase": "OPEN",
		"charter": {"mission": "Ship planned changes", "never": ["Merge its own work"]},
		"kindsOfWork": [{"workKey": "bug-fix", "name": "Bug fix",
			"intake": {"system": "GitHub", "occurrence": "issue labelled", "onlyWhen": null},
			"result": {"deliverable": "A pull request", "doneWhen": "Merged"}}],
		"accessRequirements": [{"system": "GitHub", "resource": "acme/app", "needs": ["contents:write"],
			"asksFirst": [], "reason": null}]
	}`)

	desk, err := api.GetDesk(t.Context(), "org-1", "desk-1")
	if err != nil {
		t.Fatalf("GetDesk() error = %v", err)
	}

	if seen.path != "/v1/organizations/org-1/desks/desk-1" {
		t.Errorf("path = %q", seen.path)
	}

	if desk.KindsOfWork[0].Result.DoneWhen != "Merged" || desk.Charter.Never[0] != "Merge its own work" {
		t.Errorf("desk = %+v", desk)
	}
}

func TestStaffDeskNamesNobodyElse(t *testing.T) {
	t.Parallel()

	api, seen := recordingMock(t, http.StatusCreated,
		`{"id": "staffing-1", "deskId": "desk-1", "phase": "ACTIVE", "trust": "PROPOSE"}`)

	staffing, err := api.StaffDesk(t.Context(), "org-1", "desk-1")
	if err != nil {
		t.Fatalf("StaffDesk() error = %v", err)
	}

	if seen.method != http.MethodPost || seen.path != "/v1/organizations/org-1/desks/desk-1/staffings" {
		t.Errorf("request = %s %s", seen.method, seen.path)
	}

	if seen.body != `{"trust":"PROPOSE"}` {
		t.Errorf("body = %s, want the caller left to be the one who staffs it", seen.body)
	}

	if staffing.ID != "staffing-1" {
		t.Errorf("staffing = %+v", staffing)
	}
}

func TestListWork(t *testing.T) {
	t.Parallel()

	api, seen := recordingMock(t, http.StatusOK,
		`{"data": [`+workRecordJSON+`], "meta": {"hasMore": false}}`)

	page, err := api.ListWork(t.Context(), "org-1", "desk-1", client.WorkInProgress, 20, "")
	if err != nil {
		t.Fatalf("ListWork() error = %v", err)
	}

	if seen.path != "/v1/organizations/org-1/desks/desk-1/work" || seen.query != "limit=20&phase=IN_PROGRESS" {
		t.Errorf("request = %s?%s", seen.path, seen.query)
	}

	if len(page.Data) != 1 || page.Data[0].TakenAt.IsZero() || !page.Data[0].EndedAt.IsZero() {
		t.Errorf("page = %+v", page)
	}
}

func TestTakeAndEndWork(t *testing.T) {
	t.Parallel()

	api, seen := recordingMock(t, http.StatusCreated, workRecordJSON)

	record, err := api.TakeWork(t.Context(), "org-1", "desk-1", client.TakeWorkInput{
		WorkKey: "bug-fix", Title: "Keep filters", WorkLink: "https://example.com/12",
	})
	if err != nil {
		t.Fatalf("TakeWork() error = %v", err)
	}

	want := `{"workKey":"bug-fix","title":"Keep filters","workLink":"https://example.com/12"}`
	if seen.body != want {
		t.Errorf("take body = %s", seen.body)
	}

	if _, err := api.EndWork(t.Context(), "org-1", "desk-1", record.ID, &client.EndWorkInput{
		EndsAs: client.WorkUnfinished, UnfinishedReason: "BLOCKED",
	}); err != nil {
		t.Fatalf("EndWork() error = %v", err)
	}

	if seen.path != "/v1/organizations/org-1/desks/desk-1/work/work-1:end" {
		t.Errorf("end path = %q", seen.path)
	}

	if seen.body != `{"endsAs":"UNFINISHED","unfinishedReason":"BLOCKED"}` {
		t.Errorf("end body = %s", seen.body)
	}
}
