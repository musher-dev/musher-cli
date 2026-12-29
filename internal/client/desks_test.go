package client_test

import (
	"net/http"
	"testing"
)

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
		`{"data": [{"id": "staffing-1", "deskId": "desk-1", "agentId": "agent-1", "phase": "ACTIVE"}], "meta": {"hasMore": false}}`)

	page, err := api.ListOwnStaffings(t.Context(), "org-1", 100, "")
	if err != nil {
		t.Fatalf("ListOwnStaffings() error = %v", err)
	}

	if seen.path != "/v1/organizations/org-1/desk-staffings/mine" || seen.query != "limit=100&phase=ACTIVE" {
		t.Errorf("request = %s?%s", seen.path, seen.query)
	}

	if len(page.Data) != 1 || page.Data[0].DeskID != "desk-1" || page.Data[0].AgentID != "agent-1" {
		t.Errorf("page = %+v", page)
	}

	if _, err := api.EndStaffing(t.Context(), "org-1", "desk-1", "staffing-1"); err != nil {
		t.Fatalf("EndStaffing() error = %v", err)
	}

	if seen.method != http.MethodPost || seen.path != "/v1/organizations/org-1/desks/desk-1/staffings/staffing-1:end" {
		t.Errorf("request = %s %s", seen.method, seen.path)
	}
}

func TestReadHeldDesk(t *testing.T) {
	t.Parallel()

	api, seen := recordingMock(t, http.StatusOK,
		`{"deskId": "desk-1", "handle": "platform", "name": "Platform", "purpose": "Keeps CI working.", "charter": "## Never\n\nMerge."}`)

	desk, err := api.ReadHeldDesk(t.Context(), "org-1", "desk-1")
	if err != nil || desk.Handle != "platform" || desk.Name != "Platform" || desk.Charter != "## Never\n\nMerge." {
		t.Errorf("desk = %+v, %v", desk, err)
	}

	if seen.method != http.MethodGet || seen.path != "/v1/organizations/org-1/desks/desk-1/document" {
		t.Errorf("request = %s %s", seen.method, seen.path)
	}
}
