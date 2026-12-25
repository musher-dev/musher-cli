package platform_test

import (
	"context"
	"slices"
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

	desks  map[string]*client.Page[client.DeskSummary]
	mine   map[string]*client.Page[client.Staffing]
	desk   *client.Desk
	work   *client.Page[client.WorkRecord]
	record *client.WorkRecord
	// err fails every route but the lists of desks and of staffings, and staffErr
	// only the staffing itself.
	err, staffErr error
	// read and readErr answer a read of one piece of work.
	read    *client.WorkRecord
	readErr error

	asked []string
	taken client.TakeWorkInput
	ended *client.EndWorkInput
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

	return &client.Page[client.Staffing]{}, nil
}

func (f *fakeDesks) EndStaffing(_ context.Context, _, deskID, staffingID string) (*client.Staffing, error) {
	f.asked = append(f.asked, "leave "+deskID+" "+staffingID)

	return &client.Staffing{ID: staffingID, DeskID: deskID}, f.err
}

func (f *fakeDesks) ListWork(
	_ context.Context, _, deskID, phase string, _ int, cursor string,
) (*client.Page[client.WorkRecord], error) {
	f.asked = append(f.asked, strings.Join([]string{"work", deskID, phase, cursor}, " "))

	return f.work, f.err
}

func (f *fakeDesks) TakeWork(_ context.Context, _, _ string, input client.TakeWorkInput) (*client.WorkRecord, error) {
	f.taken = input

	return f.record, f.err
}

func (f *fakeDesks) EndWork(_ context.Context, _, _, _ string, input *client.EndWorkInput) (*client.WorkRecord, error) {
	f.ended = input

	return f.record, f.err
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

func TestDeskWork(t *testing.T) {
	t.Parallel()

	record := &client.WorkRecord{ID: "work-1", Title: "Keep filters"}
	api := &fakeDesks{record: record, work: &client.Page[client.WorkRecord]{Data: []client.WorkRecord{*record}}}
	service := desksOf(api)

	page, err := service.ListWork(t.Context(), platform.ListWorkInput{
		Limit: 5, Cursor: "next", Desk: testDeskID, Phase: client.WorkInProgress,
	})
	if err != nil || len(page.Data) != 1 || !slices.Equal(api.asked, []string{"work " + testDeskID + " IN_PROGRESS next"}) {
		t.Errorf("ListWork() = %+v, %v, asked %v", page, err, api.asked)
	}

	input := client.TakeWorkInput{Title: "Keep filters", WorkLink: "https://example.com/12"}
	if got, takeErr := service.TakeWork(t.Context(), testDeskID, input); takeErr != nil || got != record || api.taken != input {
		t.Errorf("TakeWork() = %+v, %v, taken %+v", got, takeErr, api.taken)
	}

	end := &client.EndWorkInput{EndsAs: client.WorkDone}
	if got, endErr := service.EndWork(t.Context(), testDeskID, "work-1", end); endErr != nil || got != record || api.ended != end {
		t.Errorf("EndWork() = %+v, %v", got, endErr)
	}

	api.err = notFound()

	_, err = service.ListWork(t.Context(), platform.ListWorkInput{Desk: testDeskID})
	wantMessage(t, err, clierrors.ExitNotFound, "No desk with")

	_, err = service.TakeWork(t.Context(), testDeskID, input)
	wantMessage(t, err, clierrors.ExitNotFound, "You do not staff the desk")

	_, err = service.EndWork(t.Context(), testDeskID, "work-1", end)
	wantMessage(t, err, clierrors.ExitNotFound, "You took no work with the id work-1")

	api.err = &client.HTTPStatusError{Status: 403}

	_, err = service.TakeWork(t.Context(), testDeskID, input)
	wantMessage(t, err, clierrors.ExitPermission, "Could not take the work")

	_, err = service.EndWork(t.Context(), testDeskID, "work-1", end)
	wantMessage(t, err, clierrors.ExitPermission, "Could not end the work")
}

func (f *fakeDesks) GetWork(context.Context, string, string, string) (*client.WorkRecord, error) {
	return f.read, f.readErr
}

func (f *fakeDesks) AddWorkCheck(_ context.Context, _, _, workID, sentence string) (*client.WorkRecord, error) {
	f.asked = append(f.asked, "add "+workID+" "+sentence)

	return f.record, f.err
}

func (f *fakeDesks) MeetWorkCheck(
	_ context.Context, _, _, workID, checkID string, input client.MeetWorkCheckInput,
) (*client.WorkRecord, error) {
	f.asked = append(f.asked, "meet "+workID+" "+checkID+" "+input.HowChecked)

	return f.record, f.err
}

func (f *fakeDesks) DropWorkCheck(_ context.Context, _, _, workID, checkID, reason string) (*client.WorkRecord, error) {
	f.asked = append(f.asked, "drop "+workID+" "+checkID+" "+reason)

	return f.record, f.err
}

func TestEndWorkSaysWhatStandsInTheWayOfDone(t *testing.T) {
	t.Parallel()

	refused := conflict(client.SlugResourceConflict)
	open := client.WorkCheck{ID: "check-2", Sentence: "Tests pass", Status: client.CheckOpen}
	met := client.WorkCheck{ID: "check-1", Sentence: "Filters stay", Status: client.CheckMet}

	tests := []struct {
		name    string
		api     *fakeDesks
		endsAs  string
		message string
	}{
		{"none", &fakeDesks{err: refused, read: &client.WorkRecord{}}, client.WorkDone, "has no check"},
		{
			"open", &fakeDesks{err: refused, read: &client.WorkRecord{Checks: []client.WorkCheck{met, open}}},
			client.WorkDone, "open checks: Tests pass (check-2)",
		},
		{
			"held by someone else", &fakeDesks{err: refused, read: &client.WorkRecord{Checks: []client.WorkCheck{met}}},
			client.WorkDone, "Could not end the work",
		},
		{"unreadable", &fakeDesks{err: refused, readErr: notFound()}, client.WorkDone, "Could not end the work"},
		{"unfinished", &fakeDesks{err: refused}, client.WorkUnfinished, "Could not end the work"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			_, err := desksOf(test.api).EndWork(t.Context(), testDeskID, "work-1", &client.EndWorkInput{EndsAs: test.endsAs})
			wantMessage(t, err, clierrors.ExitConflict, test.message)
		})
	}
}

func TestWorkChecks(t *testing.T) {
	t.Parallel()

	first, last := client.WorkCheck{ID: "check-1"}, client.WorkCheck{ID: "check-2"}
	api := &fakeDesks{record: &client.WorkRecord{Checks: []client.WorkCheck{first, last}}}
	service := desksOf(api)
	target := platform.WorkCheckTarget{Desk: testDeskID, Work: "work-1", Check: "check-1"}

	added, err := service.AddWorkCheck(t.Context(), target, "Tests pass")
	if err != nil || added.ID != "check-2" || api.last() != "add work-1 Tests pass" {
		t.Errorf("AddWorkCheck() = %+v, %v, asked %v", added, err, api.asked)
	}

	met, err := service.MeetWorkCheck(t.Context(), target, client.MeetWorkCheckInput{HowChecked: "ran"})
	if err != nil || met.ID != "check-1" || api.last() != "meet work-1 check-1 ran" {
		t.Errorf("MeetWorkCheck() = %+v, %v, asked %v", met, err, api.asked)
	}

	dropped, err := service.DropWorkCheck(t.Context(), target, "cut")
	if err != nil || dropped.ID != "check-1" || api.last() != "drop work-1 check-1 cut" {
		t.Errorf("DropWorkCheck() = %+v, %v, asked %v", dropped, err, api.asked)
	}

	api.err, api.readErr = notFound(), notFound()

	_, err = service.AddWorkCheck(t.Context(), target, "Tests pass")
	wantMessage(t, err, clierrors.ExitNotFound, "No work with the id work-1")

	_, err = service.GetWork(t.Context(), testDeskID, "work-1")
	wantMessage(t, err, clierrors.ExitNotFound, "No work with the id work-1")

	_, err = service.MeetWorkCheck(t.Context(), target, client.MeetWorkCheckInput{HowChecked: "ran"})
	wantMessage(t, err, clierrors.ExitNotFound, "No check with the id check-1")

	_, err = service.DropWorkCheck(t.Context(), target, "cut")
	wantMessage(t, err, clierrors.ExitNotFound, "No check with the id check-1")
}

func TestAddWorkCheckOnAPlatformFromBeforeChecks(t *testing.T) {
	t.Parallel()

	api := &fakeDesks{err: notFound(), read: &client.WorkRecord{ID: "work-1"}}

	_, err := desksOf(api).AddWorkCheck(t.Context(), platform.WorkCheckTarget{Desk: testDeskID, Work: "work-1"}, "Tests pass")
	wantMessage(t, err, clierrors.ExitNotFound, "does not keep checks on work yet")
}
