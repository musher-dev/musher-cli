package platform_test

import (
	"context"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/platform"
)

const testDeskID = "01a2910d-84a0-7600-86ec-9db963a0661f"

// fakeDesks scripts the desk routes.
type fakeDesks struct {
	platform.API

	desks map[string]*client.Page[client.DeskSummary]
	mine  map[string]*client.Page[client.Staffing]
	desk  *client.Desk
	held  *client.HeldDesk
	// err fails every route but the lists of desks and of staffings, and staffErr
	// only the staffing itself.
	err, staffErr error
	// mineErr fails the list of staffings.
	mineErr error

	asked []string
}

func (f *fakeDesks) ListOrganizations(context.Context) ([]client.Organization, error) {
	return acme(), nil
}

func (f *fakeDesks) ListDesks(_ context.Context, _ string, _ int, cursor string) (*client.Page[client.DeskSummary], error) {
	f.asked = append(f.asked, "list "+cursor)

	if f.desks == nil {
		return nil, f.err
	}

	return f.desks[cursor], nil
}

func (f *fakeDesks) GetDesk(_ context.Context, _, deskID string) (*client.Desk, error) {
	f.asked = append(f.asked, "get "+deskID)

	return f.desk, f.err
}

func (f *fakeDesks) StaffDesk(_ context.Context, _, deskID, doneThrough string) (*client.Staffing, error) {
	f.asked = append(f.asked, "staff "+deskID)
	if f.staffErr != nil {
		return nil, f.staffErr
	}

	return &client.Staffing{ID: "staffing-1", DeskID: deskID, DoneThrough: doneThrough}, f.err
}

func (f *fakeDesks) ListOwnStaffings(_ context.Context, _ string, _ int, cursor string) (*client.Page[client.Staffing], error) {
	if page := f.mine[cursor]; page != nil {
		return page, nil
	}

	return &client.Page[client.Staffing]{}, f.mineErr
}

func (f *fakeDesks) ReadHeldDesk(_ context.Context, _, deskID string) (*client.HeldDesk, error) {
	f.asked = append(f.asked, "read "+deskID)

	return f.held, f.err
}

func (f *fakeDesks) EndStaffing(_ context.Context, _, deskID, staffingID string) (*client.Staffing, error) {
	f.asked = append(f.asked, "leave "+deskID+" "+staffingID)

	return &client.Staffing{ID: staffingID, DeskID: deskID}, f.err
}

// ListWorkRecords is gone from a platform that has worklists.
func (*fakeDesks) ListWorkRecords(
	context.Context, string, string, string, int, string,
) (*client.Page[client.WorkRecord], error) {
	return nil, notFound()
}

// last is the newest request.
func (f *fakeDesks) last() string { return f.asked[len(f.asked)-1] }

func desksOf(api *fakeDesks) *platform.Service { return platform.New(api, platform.Scope{}) }

// twoPages is a listing whose second page holds the desk most tests want.
func twoPages() map[string]*client.Page[client.DeskSummary] {
	return map[string]*client.Page[client.DeskSummary]{
		"": {
			Data: []client.DeskSummary{{ID: "other", Handle: "support", Name: "Support"}},
			Meta: client.PageMeta{HasMore: true, NextCursor: "two"},
		},
		"two": {Data: []client.DeskSummary{
			{ID: testDeskID, Handle: "product-engineering", Name: "Product engineering"},
			{ID: "twin-1", Handle: "twin-a", Name: "Twin"},
			{ID: "twin-2", Handle: "twin-b", Name: "Twin"},
		}},
	}
}

// secondPageStaffing is what the caller staffs, the wanted desk on page two.
func secondPageStaffing() map[string]*client.Page[client.Staffing] {
	return map[string]*client.Page[client.Staffing]{
		"": {
			Data: []client.Staffing{{ID: "staffing-0", DeskID: "other"}},
			Meta: client.PageMeta{HasMore: true, NextCursor: "two"},
		},
		"two": {Data: []client.Staffing{{ID: "staffing-1", DeskID: testDeskID}}},
	}
}

func notFound() error { return &client.HTTPStatusError{Operation: "desk", Status: 404} }

func conflict(slug string) error {
	return &client.HTTPStatusError{Status: 409, Problem: &client.Problem{Type: "https://example.com/errors/" + slug, Status: 409}}
}

func wantMessage(t *testing.T, err error, code int, message string) *clierrors.CLIError {
	t.Helper()

	cliErr := wantCode(t, err, code)
	if !strings.Contains(cliErr.Message, message) {
		t.Errorf("message = %q, want %q", cliErr.Message, message)
	}

	return cliErr
}

func TestListDesks(t *testing.T) {
	t.Parallel()

	page, err := desksOf(&fakeDesks{desks: twoPages()}).ListDesks(t.Context(), platform.PageInput{})
	if err != nil || len(page.Data) != 4 {
		t.Fatalf("ListDesks() = %+v, %v, want both pages", page, err)
	}

	page, err = desksOf(&fakeDesks{desks: twoPages()}).ListDesks(t.Context(), platform.PageInput{Limit: 1})
	if err != nil || len(page.Data) != 1 || page.Meta.NextCursor != "two" {
		t.Errorf("ListDesks(1) = %+v, %v, want where to go on", page, err)
	}

	_, err = desksOf(&fakeDesks{err: notFound()}).ListDesks(t.Context(), platform.PageInput{})
	wantMessage(t, err, clierrors.ExitNotFound, "no desks to show")

	_, err = desksOf(&fakeDesks{err: &client.HTTPStatusError{Status: 403}}).ListDesks(t.Context(), platform.PageInput{})
	wantMessage(t, err, clierrors.ExitPermission, "Could not list desks")
}

func TestGetDeskByAnyName(t *testing.T) {
	t.Parallel()

	for _, wanted := range []string{testDeskID, "Product-Engineering", "Product engineering", " product-engineering "} {
		api := &fakeDesks{desks: twoPages(), desk: &client.Desk{ID: testDeskID}}

		if _, err := desksOf(api).GetDesk(t.Context(), wanted); err != nil || api.last() != "get "+testDeskID {
			t.Errorf("GetDesk(%q) asked %v, %v", wanted, api.asked, err)
		}

		if wanted == testDeskID && len(api.asked) != 1 {
			t.Errorf("asked %v, want no listing for an id", api.asked)
		}
	}

	api := &fakeDesks{desks: twoPages()}

	_, err := desksOf(api).GetDesk(t.Context(), "nowhere")
	wantMessage(t, err, clierrors.ExitNotFound, "No desk with the handle, name or id nowhere")

	_, err = desksOf(api).GetDesk(t.Context(), "Twin")
	wantMessage(t, err, clierrors.ExitUsage, "twin-2")

	_, err = desksOf(&fakeDesks{err: notFound()}).GetDesk(t.Context(), testDeskID)
	wantMessage(t, err, clierrors.ExitNotFound, "No desk with")
}

func TestStaffDesk(t *testing.T) {
	t.Parallel()

	api := &fakeDesks{desks: twoPages()}

	done, err := desksOf(api).StaffDesk(t.Context(), "product-engineering", " Claude Code ")
	if err != nil || done.Already || done.DoneThrough != "Claude Code" || api.last() != "staff "+testDeskID {
		t.Errorf("StaffDesk() = %+v, %v, asked %v", done, err, api.asked)
	}

	again := &fakeDesks{staffErr: conflict(client.SlugResourceConflict), mine: secondPageStaffing()}

	done, err = desksOf(again).StaffDesk(t.Context(), testDeskID, "")
	if err != nil || !done.Already || done.ID != "staffing-1" {
		t.Errorf("StaffDesk() twice = %+v, %v, want the staffing that stands", done, err)
	}

	_, err = desksOf(&fakeDesks{staffErr: conflict(client.SlugImmutableState)}).StaffDesk(t.Context(), testDeskID, "")
	wantMessage(t, err, clierrors.ExitConflict, "Could not staff the desk")

	_, err = desksOf(&fakeDesks{staffErr: notFound()}).StaffDesk(t.Context(), testDeskID, "")
	wantMessage(t, err, clierrors.ExitNotFound, "No desk with")
}

func TestStaffDeskSaysWhatADeskLacks(t *testing.T) {
	t.Parallel()

	api := &fakeDesks{staffErr: conflict(client.SlugDeskNotReady), desk: &client.Desk{
		ConsoleURL: "https://example.com/desks/1",
		Readiness:  client.DeskReadiness{Missing: []string{"MISSION", "ACCESS_REQUIREMENTS", "NEW_THING"}},
	}}

	_, err := desksOf(api).StaffDesk(t.Context(), testDeskID, "")
	cliErr := wantMessage(t, err, clierrors.ExitConflict,
		"it does not say why the work matters, and a person has yet to confirm what its staff must be able to reach, "+
			"and it lacks new thing")

	if !strings.Contains(cliErr.Hint, "https://example.com/desks/1") {
		t.Errorf("hint = %q, want the desk's own page", cliErr.Hint)
	}

	// It still refuses plainly when the desk cannot be read.
	unread := &fakeDesks{staffErr: conflict(client.SlugDeskNotReady), err: notFound()}
	_, err = desksOf(unread).StaffDesk(t.Context(), testDeskID, "")
	wantMessage(t, err, clierrors.ExitConflict, "is not ready to staff")
}

func TestLeaveDesk(t *testing.T) {
	t.Parallel()

	api := &fakeDesks{mine: secondPageStaffing()}

	if _, err := desksOf(api).LeaveDesk(t.Context(), testDeskID); err != nil || api.last() != "leave "+testDeskID+" staffing-1" {
		t.Errorf("asked %v, %v", api.asked, err)
	}

	_, err := desksOf(&fakeDesks{}).LeaveDesk(t.Context(), testDeskID)
	wantMessage(t, err, clierrors.ExitNotFound, "You do not staff the desk")
}

// TestAgentsDesks reads every page, and only the desks that an agent staffs.
func TestAgentsDesks(t *testing.T) {
	t.Parallel()

	mine := secondPageStaffing()
	mine["two"].Data[0].AgentID = "agent-1"

	api := &fakeDesks{mine: mine, held: &client.HeldDesk{Handle: "support"}}

	desks, err := desksOf(api).AgentsDesks(t.Context())
	if err != nil || len(desks) != 1 || desks[0].Handle != "support" || strings.Join(api.asked, " ") != "read "+testDeskID {
		t.Errorf("got %+v, %v, asked %q", desks, err, api.asked)
	}

	// Where desks are off there are none, and one that cannot be read is trouble.
	if desks, err = desksOf(&fakeDesks{mineErr: notFound()}).AgentsDesks(t.Context()); err != nil || desks != nil {
		t.Errorf("with desks turned off: %+v, %v", desks, err)
	}

	for name, api := range map[string]*fakeDesks{
		"the staffings": {mineErr: &client.HTTPStatusError{Status: 403}},
		"the desk":      {mine: mine, err: notFound()},
	} {
		if _, err := desksOf(api).AgentsDesks(t.Context()); err == nil || !strings.Contains(err.Error(), "Could not read which desk the agent staffs") {
			t.Errorf("%s: %v", name, err)
		}
	}
}
