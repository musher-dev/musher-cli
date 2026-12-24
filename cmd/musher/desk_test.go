package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

const testDeskID = "01a2910d-84a0-7600-86ec-9db963a0661f"

// fakeDesks is a scripted deskAPI.
type fakeDesks struct {
	pages  map[string]*client.Page[client.DeskSummary]
	desk   *client.Desk
	work   *client.Page[client.WorkRecord]
	record *client.WorkRecord
	mine   map[string]*client.Page[client.Staffing]
	err    error

	asked []string
	taken client.TakeWorkInput
	ended *client.EndWorkInput
}

func (f *fakeDesks) ListDesks(
	_ context.Context, _ string, _ int, cursor string,
) (*client.Page[client.DeskSummary], error) {
	f.asked = append(f.asked, "list "+cursor)

	if f.pages == nil {
		return nil, f.err
	}

	return f.pages[cursor], nil
}

func (f *fakeDesks) GetDesk(_ context.Context, _, deskID string) (*client.Desk, error) {
	f.asked = append(f.asked, "get "+deskID)

	return f.desk, f.err
}

func (f *fakeDesks) StaffDesk(_ context.Context, _, deskID string) (*client.Staffing, error) {
	f.asked = append(f.asked, "staff "+deskID)
	if f.err != nil {
		return nil, f.err
	}

	return &client.Staffing{ID: "staffing-1", DeskID: deskID}, nil
}

func (f *fakeDesks) ListOwnStaffings(
	_ context.Context, _ string, _ int, cursor string,
) (*client.Page[client.Staffing], error) {
	if page := f.mine[cursor]; page != nil {
		return page, nil
	}

	return &client.Page[client.Staffing]{}, nil
}

func (f *fakeDesks) EndStaffing(_ context.Context, _, deskID, staffingID string) (*client.Staffing, error) {
	f.asked = append(f.asked, "leave "+deskID+" "+staffingID)

	return &client.Staffing{ID: staffingID, DeskID: deskID}, nil
}

func (f *fakeDesks) ListWork(
	_ context.Context, _, deskID, phase string, _ int, _ string,
) (*client.Page[client.WorkRecord], error) {
	f.asked = append(f.asked, "work "+deskID+" "+phase)

	return f.work, f.err
}

func (f *fakeDesks) TakeWork(
	_ context.Context, _, _ string, input client.TakeWorkInput,
) (*client.WorkRecord, error) {
	f.taken = input

	return f.record, f.err
}

func (f *fakeDesks) EndWork(
	_ context.Context, _, _, _ string, input *client.EndWorkInput,
) (*client.WorkRecord, error) {
	f.ended = input

	return f.record, f.err
}

// twoPages is a listing whose second page holds the desk most tests want.
func twoPages() map[string]*client.Page[client.DeskSummary] {
	return map[string]*client.Page[client.DeskSummary]{
		"": {
			Data: []client.DeskSummary{{ID: "other", Handle: "support", Name: "Support", Phase: "OPEN"}},
			Meta: client.PageMeta{HasMore: true, NextCursor: "two"},
		},
		"two": {Data: []client.DeskSummary{{
			ID: testDeskID, Handle: "product-engineering", Name: "Product engineering",
			Phase: "OPEN", Readiness: client.DeskReadiness{Ready: true},
		}}},
	}
}

func notFound() error {
	return &client.HTTPStatusError{Operation: "desk", Status: statusNotFound}
}

func TestResolveDeskID(t *testing.T) {
	t.Parallel()

	byID := &fakeDesks{}
	if got, err := resolveDeskID(t.Context(), byID, "org-1", testDeskID); err != nil || got != testDeskID {
		t.Errorf("resolveDeskID(id) = %q, %v", got, err)
	}

	if len(byID.asked) != 0 {
		t.Errorf("asked %v, want no listing for an id", byID.asked)
	}

	byHandle := &fakeDesks{pages: twoPages()}
	if got, err := resolveDeskID(t.Context(), byHandle, "org-1", "Product-Engineering"); err != nil || got != testDeskID {
		t.Errorf("resolveDeskID(handle) = %q, %v, want the desk on the second page", got, err)
	}

	_, err := resolveDeskID(t.Context(), byHandle, "org-1", "nowhere")
	wantExit(t, err, clierrors.ExitGeneral, "No desk with the handle or id nowhere")
}

func TestListDesks(t *testing.T) {
	t.Parallel()

	out, stdout, _ := testWriter(true, false)
	if err := listDesks(t.Context(), &fakeDesks{pages: twoPages()}, "org-1", out); err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{"HANDLE", "support", "setting up", "product-engineering", "ready to staff"} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("stdout = %q, want %q", stdout.String(), want)
		}
	}
}

func TestListDesksWithDesksOff(t *testing.T) {
	t.Parallel()

	out, _, _ := testWriter(true, false)
	err := listDesks(t.Context(), &fakeDesks{err: notFound()}, "org-1", out)
	wantExit(t, err, clierrors.ExitGeneral, "no desks to show")
}

func TestGetDesk(t *testing.T) {
	t.Parallel()

	out, stdout, _ := testWriter(true, false)
	api := &fakeDesks{desk: &client.Desk{
		Name: "Product engineering", Handle: "product-engineering", Phase: "OPEN",
		Readiness: client.DeskReadiness{Ready: true}, Purpose: "Planned changes",
		Charter: client.DeskCharter{
			Mission: "Ship planned changes", SuccessCriteria: []string{"Fewer reopened bugs"},
			Never: "Merge their own work\nSkip review",
		},
		Channels: []client.DeskChannel{{
			System: "Slack", Name: "#product", Link: "https://example.com/c", UsedFor: "Questions",
		}},
		ConsoleURL: "https://example.com/desks/1",
		AccessRequirements: []client.AccessRequirement{{
			System: "GitHub", Resource: "acme/app", Needs: []string{"contents:write"}, AsksFirst: []string{"releases"},
		}},
	}}

	if err := getDesk(t.Context(), api, "org-1", testDeskID, out); err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{
		"Product engineering (product-engineering), ready to staff", "Ship planned changes",
		"Going well when\n  - Fewer reopened bugs", "Staff never\n  Merge their own work\n  Skip review",
		"- Slack, #product: Questions", "https://example.com/desks/1",
		"- GitHub, acme/app: contents:write", "asks first: releases",
	} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("stdout = %q, want %q", stdout.String(), want)
		}
	}
}

func TestStaffDesk(t *testing.T) {
	t.Parallel()

	out, stdout, stderr := testWriter(true, false)
	api := &fakeDesks{pages: twoPages()}

	if err := staffDesk(t.Context(), api, "org-1", "product-engineering", out); err != nil {
		t.Fatal(err)
	}

	if last := api.asked[len(api.asked)-1]; last != "staff "+testDeskID {
		t.Errorf("last call = %q", last)
	}

	if stdout.Len() != 0 || !strings.Contains(stderr.String(), "You staff product-engineering") {
		t.Errorf("stdout = %q, stderr = %q", stdout.String(), stderr.String())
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

func TestStaffDeskTwiceChangesNothing(t *testing.T) {
	t.Parallel()

	conflict := &client.HTTPStatusError{
		Status: 409, Problem: &client.Problem{Type: "https://example.com/errors/resource-conflict"},
	}

	out, _, stderr := testWriter(true, false)
	api := &fakeDesks{err: conflict, mine: secondPageStaffing()}

	if err := staffDesk(t.Context(), api, "org-1", testDeskID, out); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(stderr.String(), "already") {
		t.Errorf("stderr = %q", stderr.String())
	}
}

func TestStaffDeskReportsAnyOtherFailure(t *testing.T) {
	t.Parallel()

	out, _, _ := testWriter(true, false)
	closed := &client.HTTPStatusError{
		Status: 409, Problem: &client.Problem{Type: "https://example.com/errors/immutable-state"},
	}
	err := staffDesk(t.Context(), &fakeDesks{err: closed}, "org-1", testDeskID, out)
	wantExit(t, err, clierrors.ExitConflict, "Could not staff the desk")
}

// unreadyDesk refuses to be staffed, and says what it lacks when it is read.
type unreadyDesk struct{ fakeDesks }

func (*unreadyDesk) StaffDesk(context.Context, string, string) (*client.Staffing, error) {
	return nil, &client.HTTPStatusError{
		Status: 409, Problem: &client.Problem{Type: "/errors/desk-not-ready"},
	}
}

func TestStaffDeskSaysWhatADeskLacks(t *testing.T) {
	t.Parallel()

	out, _, _ := testWriter(true, false)
	api := &unreadyDesk{fakeDesks{desk: &client.Desk{
		ConsoleURL: "https://example.com/desks/1",
		Readiness:  client.DeskReadiness{Missing: []string{"MISSION", "ACCESS_REQUIREMENTS", "NEW_THING"}},
	}}}

	err := staffDesk(t.Context(), api, "org-1", testDeskID, out)
	wantExit(t, err, clierrors.ExitConflict,
		"it does not say why the work matters, and a person has yet to confirm what its staff must be able to reach, "+
			"and it lacks new thing")

	var cliErr *clierrors.CLIError
	if !clierrors.As(err, &cliErr) || !strings.Contains(cliErr.Hint, "https://example.com/desks/1") {
		t.Errorf("err = %+v, want the desk's own page in the hint", cliErr)
	}

	// It still refuses plainly when the desk cannot be read.
	unread := &unreadyDesk{fakeDesks{err: notFound()}}
	wantExit(t, staffDesk(t.Context(), unread, "org-1", testDeskID, out), clierrors.ExitConflict, "is not ready to staff")
}

func TestLeaveDesk(t *testing.T) {
	t.Parallel()

	out, _, stderr := testWriter(true, false)
	api := &fakeDesks{mine: secondPageStaffing()}

	if err := leaveDesk(t.Context(), api, "org-1", testDeskID, out); err != nil {
		t.Fatal(err)
	}

	if last := api.asked[len(api.asked)-1]; last != "leave "+testDeskID+" staffing-1" {
		t.Errorf("last call = %q", last)
	}

	if !strings.Contains(stderr.String(), "You no longer staff") {
		t.Errorf("stderr = %q", stderr.String())
	}

	wantExit(t, leaveDesk(t.Context(), &fakeDesks{}, "org-1", testDeskID, out),
		clierrors.ExitGeneral, "You do not staff the desk")
}

func TestTakeWorkPrintsOnlyTheID(t *testing.T) {
	t.Parallel()

	out, stdout, _ := testWriter(true, false)
	api := &fakeDesks{record: &client.WorkRecord{ID: "work-1", Title: "Keep filters"}}
	input := client.TakeWorkInput{Title: "Keep filters", WorkLink: "https://example.com/12"}

	if err := takeWork(t.Context(), api, "org-1", testDeskID, input, out); err != nil {
		t.Fatal(err)
	}

	if stdout.String() != "work-1\n" || api.taken != input {
		t.Errorf("stdout = %q, taken = %+v", stdout.String(), api.taken)
	}
}

func TestTakeWorkAtADeskYouDoNotStaff(t *testing.T) {
	t.Parallel()

	out, _, _ := testWriter(true, false)
	err := takeWork(t.Context(), &fakeDesks{err: notFound()}, "org-1", testDeskID, client.TakeWorkInput{}, out)
	wantExit(t, err, clierrors.ExitGeneral, "You do not staff the desk")
}

func TestEndFlags(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		flags      endFlags
		endsAs     string
		reason     string
		wantErrFor string
	}{
		{name: "done", flags: endFlags{done: true, summary: "Shipped"}, endsAs: client.WorkDone},
		{name: "unfinished", flags: endFlags{unfinished: "handed-back"}, endsAs: client.WorkUnfinished, reason: "HANDED_BACK"},
		{name: "neither", wantErrFor: "Say how the work ended"},
		{name: "both", flags: endFlags{done: true, unfinished: "blocked"}, wantErrFor: "Say how the work ended"},
		{name: "unknown reason", flags: endFlags{unfinished: "bored"}, wantErrFor: "does not take bored"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			input, err := test.flags.input()
			if test.wantErrFor != "" {
				wantExit(t, err, clierrors.ExitUsage, test.wantErrFor)

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if input.EndsAs != test.endsAs || input.UnfinishedReason != test.reason || input.Summary != test.flags.summary {
				t.Errorf("input = %+v", input)
			}
		})
	}
}

func TestEndWork(t *testing.T) {
	t.Parallel()

	out, _, stderr := testWriter(true, false)
	api := &fakeDesks{record: &client.WorkRecord{Title: "Keep filters", Phase: "UNFINISHED", UnfinishedReason: "HANDED_BACK"}}
	input := &client.EndWorkInput{EndsAs: client.WorkUnfinished, UnfinishedReason: "HANDED_BACK"}

	if err := endWork(t.Context(), api, "org-1", testDeskID, "work-1", input, out); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(stderr.String(), "Ended Keep filters: unfinished, handed back") || api.ended != input {
		t.Errorf("stderr = %q", stderr.String())
	}

	api.err = notFound()
	wantExit(t, endWork(t.Context(), api, "org-1", testDeskID, "work-1", input, out),
		clierrors.ExitGeneral, "You took no work")
}

func TestListWorkTable(t *testing.T) {
	t.Parallel()

	out, stdout, stderr := testWriter(true, false)
	api := &fakeDesks{work: &client.Page[client.WorkRecord]{
		Data: []client.WorkRecord{{
			ID: "work-1", Title: "Keep filters", Phase: client.WorkInProgress,
			TakenAt: client.APITime{Time: time.Now().Add(-2 * time.Hour)},
		}},
		Meta: client.PageMeta{HasMore: true},
	}}

	if err := listWork(t.Context(), api, "org-1", testDeskID, client.WorkInProgress, 20, out); err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{"work-1", "in progress", "2h", "Keep filters"} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("stdout = %q, want %q", stdout.String(), want)
		}
	}

	if !strings.Contains(stderr.String(), "There is more") {
		t.Errorf("stderr = %q", stderr.String())
	}
}

func TestDeskCommandsRefuseABadCommandLine(t *testing.T) {
	t.Setenv("MUSHER_API_KEY", "")
	t.Setenv("MUSHER_API_URL", "http://127.0.0.1:1")

	for _, args := range [][]string{
		{"desk", "get"},
		{"desk", "staff", "one", "two"},
		{"desk", "leave"},
		{"desk", "work", "list"},
		{"desk", "work", "list", "support"},
		{"desk", "work", "list", "--desk", "support", "--phase", "someday"},
		{"desk", "work", "take", "--title", "Keep filters", "--link", "https://example.com/12"},
		{"desk", "work", "take", "--desk", "support", "--title", "Keep filters"},
		{"desk", "work", "end", "--desk", "support", "--done"},
		{"desk", "work", "end", "work-1", "--done"},
		{"desk", "work", "end", "work-1", "--desk", "support"},
	} {
		_, _, err := executeCmd(t, args...)
		wantExit(t, err, clierrors.ExitUsage, "")
	}
}
