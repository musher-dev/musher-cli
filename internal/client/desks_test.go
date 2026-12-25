package client_test

import (
	"net/http"
	"testing"

	"github.com/musher-dev/musher-cli/internal/client"
)

const workRecordJSON = `{
	"id": "work-1", "deskId": "desk-1", "kindOfWorkName": null, "agentId": null,
	"holder": {"kind": "MEMBER", "id": "user-1"},
	"title": "Keep filters", "links": [{"label": "Where it lives", "address": "https://example.com/12"}],
	"checks": [{"id": "check-1", "sentence": "Filters stay", "status": "OPEN", "howChecked": null, "evidenceLink": null, "droppedBecause": null}], "phase": "IN_PROGRESS",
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
		"charter": {"mission": "Ship planned changes", "successCriteria": ["Fewer reopened bugs"],
			"never": "Merge their own work", "owns": ""},
		"channels": [{"system": "Slack", "name": "#product", "link": "https://example.com/c", "usedFor": "Questions"}],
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

	if desk.Channels[0].Name != "#product" || desk.Charter.Never != "Merge their own work" ||
		desk.Charter.SuccessCriteria[0] != "Fewer reopened bugs" {
		t.Errorf("desk = %+v", desk)
	}
}

func TestStaffDeskNamesNobodyElse(t *testing.T) {
	t.Parallel()

	api, seen := recordingMock(t, http.StatusCreated,
		`{"id": "staffing-1", "deskId": "desk-1", "phase": "ACTIVE", "trust": "PROPOSE"}`)

	staffing, err := api.StaffDesk(t.Context(), "org-1", "desk-1", "")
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

func TestStaffDeskSaysWhatItIsDoneThrough(t *testing.T) {
	t.Parallel()

	api, seen := recordingMock(t, http.StatusCreated, `{"id": "staffing-1", "doneThrough": "Claude Code"}`)

	staffing, err := api.StaffDesk(t.Context(), "org-1", "desk-1", "Claude Code")
	if err != nil || staffing.DoneThrough != "Claude Code" {
		t.Fatalf("StaffDesk() = %+v, %v", staffing, err)
	}

	if seen.body != `{"trust":"PROPOSE","doneThrough":"Claude Code"}` {
		t.Errorf("body = %s", seen.body)
	}
}

func TestOwnStaffings(t *testing.T) {
	t.Parallel()

	api, seen := recordingMock(t, http.StatusOK,
		`{"data": [{"id": "staffing-1", "deskId": "desk-1", "phase": "ACTIVE"}], "meta": {"hasMore": false}}`)

	page, err := api.ListOwnStaffings(t.Context(), "org-1", 100, "")
	if err != nil {
		t.Fatalf("ListOwnStaffings() error = %v", err)
	}

	if seen.path != "/v1/organizations/org-1/desk-staffings/mine" || seen.query != "limit=100&phase=ACTIVE" {
		t.Errorf("request = %s?%s", seen.path, seen.query)
	}

	if len(page.Data) != 1 || page.Data[0].DeskID != "desk-1" {
		t.Errorf("page = %+v", page)
	}

	if _, err := api.EndStaffing(t.Context(), "org-1", "desk-1", "staffing-1"); err != nil {
		t.Fatalf("EndStaffing() error = %v", err)
	}

	if seen.method != http.MethodPost || seen.path != "/v1/organizations/org-1/desks/desk-1/staffings/staffing-1:end" {
		t.Errorf("request = %s %s", seen.method, seen.path)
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
		Title: "Keep filters", WorkLink: "https://example.com/12",
	})
	if err != nil {
		t.Fatalf("TakeWork() error = %v", err)
	}

	want := `{"title":"Keep filters","workLink":"https://example.com/12"}`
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

func TestWorkChecks(t *testing.T) {
	t.Parallel()

	const work = "/v1/organizations/org-1/desks/desk-1/work/work-1"

	tests := []struct {
		name, method, path, body string
		call                     func(*client.Client) (*client.WorkRecord, error)
	}{
		{"get", http.MethodGet, work, "", func(api *client.Client) (*client.WorkRecord, error) {
			return api.GetWork(t.Context(), "org-1", "desk-1", "work-1")
		}},
		{"add", http.MethodPost, work + "/checks", `{"sentence":"Filters stay"}`, func(api *client.Client) (*client.WorkRecord, error) {
			return api.AddWorkCheck(t.Context(), "org-1", "desk-1", "work-1", "Filters stay")
		}},
		{"meet", http.MethodPost, work + "/checks/check-1:meet", `{"howChecked":"Tried it"}`, func(api *client.Client) (*client.WorkRecord, error) {
			return api.MeetWorkCheck(t.Context(), "org-1", "desk-1", "work-1", "check-1", client.MeetWorkCheckInput{HowChecked: "Tried it"})
		}},
		{"drop", http.MethodPost, work + "/checks/check-1:drop", `{"reason":"Cut"}`, func(api *client.Client) (*client.WorkRecord, error) {
			return api.DropWorkCheck(t.Context(), "org-1", "desk-1", "work-1", "check-1", "Cut")
		}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			api, seen := recordingMock(t, http.StatusOK, workRecordJSON)

			record, err := test.call(api)
			if err != nil {
				t.Fatal(err)
			}

			if seen.method != test.method || seen.path != test.path || seen.body != test.body {
				t.Errorf("request = %s %s %s", seen.method, seen.path, seen.body)
			}

			if len(record.Checks) != 1 || record.Checks[0].Status != client.CheckOpen || len(record.Links) != 1 {
				t.Errorf("record = %+v", record)
			}
		})
	}
}

func TestWorkRecordFromBeforeChecks(t *testing.T) {
	t.Parallel()

	api, _ := recordingMock(t, http.StatusOK, `{"id": "work-1", "workLink": "https://example.com/12", "phase": "IN_PROGRESS"}`)

	record, err := api.GetWork(t.Context(), "org-1", "desk-1", "work-1")
	if err != nil {
		t.Fatal(err)
	}

	if len(record.Links) != 1 || record.Links[0].Address != "https://example.com/12" || record.Checks != nil {
		t.Errorf("record = %+v", record)
	}
}
