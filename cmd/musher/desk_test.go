package main

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/platform"
)

const testDeskID = "01a2910d-84a0-7600-86ec-9db963a0661f"

// runAgainst runs a whole command line against a scripted API, without what the
// root sets up for a real one.
func runAgainst(t *testing.T, api platform.API, args ...string) (stdout, stderr string, err error) {
	t.Helper()

	out, stdoutBuf, stderrBuf := testWriter(false, slices.Contains(args, "--json"))

	root := newRootCmd()
	root.PersistentPreRunE, root.PersistentPostRunE = nil, nil
	root.SilenceErrors, root.SilenceUsage = true, true
	root.SetArgs(args)

	service := platform.New(api, platform.Scope{})
	err = root.ExecuteContext(context.WithValue(out.WithContext(t.Context()), serviceKey{}, service))

	return stdoutBuf.String(), stderrBuf.String(), err
}

// fakeDesks is an organization with one desk, which the caller staffs already.
type fakeDesks struct {
	platform.API

	desk    client.Desk
	record  client.WorkRecord
	limit   int
	phase   string
	taken   client.TakeWorkInput
	ended   *client.EndWorkInput
	met     client.MeetWorkCheckInput
	dropped string
}

func (*fakeDesks) ListOrganizations(context.Context) ([]client.Organization, error) {
	return []client.Organization{{ID: "org-1", Handle: "acme"}}, nil
}

func (f *fakeDesks) ListDesks(context.Context, string, int, string) (*client.Page[client.DeskSummary], error) {
	return &client.Page[client.DeskSummary]{Data: []client.DeskSummary{
		{ID: testDeskID, Handle: "support", Name: "Support", Phase: "OPEN", Purpose: "Answer tickets"},
	}}, nil
}

func (f *fakeDesks) GetDesk(context.Context, string, string) (*client.Desk, error) {
	return &f.desk, nil
}

func (*fakeDesks) StaffDesk(context.Context, string, string, string) (*client.Staffing, error) {
	return nil, &client.HTTPStatusError{Status: 409, Problem: &client.Problem{
		Type: "https://example.com/errors/" + client.SlugResourceConflict, Status: 409,
	}}
}

func (*fakeDesks) ListOwnStaffings(context.Context, string, int, string) (*client.Page[client.Staffing], error) {
	return &client.Page[client.Staffing]{Data: []client.Staffing{{ID: "staffing-1", DeskID: testDeskID}}}, nil
}

func (*fakeDesks) EndStaffing(context.Context, string, string, string) (*client.Staffing, error) {
	return &client.Staffing{ID: "staffing-1", Phase: "ENDED"}, nil
}

func (f *fakeDesks) ListWork(
	_ context.Context, _, _, phase string, limit int, _ string,
) (*client.Page[client.WorkRecord], error) {
	f.phase, f.limit = phase, limit

	return &client.Page[client.WorkRecord]{
		Data: []client.WorkRecord{f.record}, Meta: client.PageMeta{HasMore: true, NextCursor: "next"},
	}, nil
}

func (f *fakeDesks) TakeWork(
	_ context.Context, _, _ string, input client.TakeWorkInput,
) (*client.WorkRecord, error) {
	f.taken = input

	return &f.record, nil
}

func (f *fakeDesks) EndWork(
	_ context.Context, _, _, _ string, input *client.EndWorkInput,
) (*client.WorkRecord, error) {
	f.ended = input

	return &f.record, nil
}

// wantAll checks that a text has every part.
func wantAll(t *testing.T, text string, parts ...string) {
	t.Helper()

	for _, part := range parts {
		if !strings.Contains(text, part) {
			t.Errorf("text = %q, want %q", text, part)
		}
	}
}

func TestDeskGet(t *testing.T) {
	stdout, _, err := runAgainst(t, &fakeDesks{desk: client.Desk{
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
			Reason: "Open pull requests",
		}, {
			System: "Help desk", Resource: "Support inbox", Reason: "Read and answer messages",
		}},
	}}, "desk", "get", "support")
	if err != nil {
		t.Fatal(err)
	}

	wantAll(t, stdout,
		"Product engineering (product-engineering), ready to staff", "Ship planned changes",
		"Going well when\n  - Fewer reopened bugs", "Staff never\n  Merge their own work\n  Skip review",
		"- Slack, #product: Questions", "https://example.com/desks/1",
		"- GitHub, acme/app\n    what staff do there: Open pull requests\n    needs: contents:write\n    asks first: releases\n",
		"- Help desk, Support inbox\n    what staff do there: Read and answer messages\n\nIn the Console")
}

func TestDeskListIsAnEnvelope(t *testing.T) {
	stdout, _, err := runAgainst(t, &fakeDesks{}, "desk", "list", "--json")
	if err != nil {
		t.Fatal(err)
	}

	wantAll(t, stdout, `{"data":[{"id":"`+testDeskID+`"`, `"meta":{"hasMore":false`)

	stdout, _, err = runAgainst(t, &fakeDesks{}, "desk", "list")
	if err != nil {
		t.Fatal(err)
	}

	wantAll(t, stdout, "HANDLE", "setting up", "Answer tickets")
}

func TestDeskStaffAndLeave(t *testing.T) {
	stdout, stderr, err := runAgainst(t, &fakeDesks{}, "desk", "staff", "support")
	if err != nil || stdout != "" {
		t.Fatalf("stdout = %q, err = %v", stdout, err)
	}

	wantAll(t, stderr, "You staff support already")

	stdout, _, err = runAgainst(t, &fakeDesks{}, "desk", "staff", "support", "--json")
	if err != nil {
		t.Fatal(err)
	}

	wantAll(t, stdout, `{"id":"staffing-1","deskId":"`+testDeskID+`"`)

	_, stderr, err = runAgainst(t, &fakeDesks{}, "desk", "staff", "support", "--through", "Claude Code")
	if err != nil {
		t.Fatal(err)
	}

	wantAll(t, stderr, "You staff support already", "--through was not changed", "musher desk leave support")

	_, stderr, err = runAgainst(t, &fakeDesks{}, "desk", "leave", "support")
	if err != nil {
		t.Fatal(err)
	}

	wantAll(t, stderr, "You no longer staff support")

	_, _, err = runAgainst(t, &fakeDesks{}, "desk", "leave", "nowhere")
	wantExit(t, err, clierrors.ExitNotFound, "No desk with")
}

func TestDeskWorkTakePrintsOnlyTheID(t *testing.T) {
	api := &fakeDesks{record: client.WorkRecord{ID: "work-1", Title: "Keep filters"}}

	stdout, _, err := runAgainst(t, api, "desk", "work", "take", "--desk", "support",
		"--title", "Keep filters", "--link", "https://example.com/12")
	if err != nil || stdout != "work-1\n" {
		t.Errorf("stdout = %q, err = %v", stdout, err)
	}

	if api.taken != (client.TakeWorkInput{Title: "Keep filters", WorkLink: "https://example.com/12"}) {
		t.Errorf("taken = %+v", api.taken)
	}
}

func TestDeskWorkList(t *testing.T) {
	api := &fakeDesks{record: client.WorkRecord{
		ID: "work-1", Title: "Keep filters", Phase: client.WorkInProgress,
		TakenAt: client.APITime{Time: time.Now().Add(-2 * time.Hour)},
	}}

	stdout, stderr, err := runAgainst(t, api, "desk", "work", "list", "--desk", "support", "--phase", "in-progress", "--limit", "1")
	if err != nil || api.phase != client.WorkInProgress || api.limit != 1 {
		t.Fatalf("phase = %q, limit = %d, err = %v", api.phase, api.limit, err)
	}

	wantAll(t, stdout, "work-1", "in progress", "2h", "Keep filters")
	wantAll(t, stderr, "there are more", "--cursor next")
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

func TestDeskWorkEnd(t *testing.T) {
	api := &fakeDesks{record: client.WorkRecord{
		Title: "Keep filters", Phase: client.WorkUnfinished, UnfinishedReason: "HANDED_BACK",
	}}

	_, stderr, err := runAgainst(t, api, "desk", "work", "end", "work-1", "--desk", "support", "--unfinished", "handed-back")
	if err != nil || api.ended == nil || api.ended.UnfinishedReason != "HANDED_BACK" {
		t.Fatalf("ended = %+v, err = %v", api.ended, err)
	}

	wantAll(t, stderr, "Ended Keep filters: unfinished, handed back")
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
		{"desk", "work", "take", "--desk", "support", "--link", "https://example.com/12"},
		{"desk", "work", "get", "work-1"},
		{"desk", "work-check", "add", "--desk", "support", "--work", "work-1"},
		{"desk", "work-check", "add", "--desk", "support", "--sentence", "Tests pass"},
		{"desk", "work-check", "meet", "check-1", "--desk", "support", "--work", "work-1"},
		{"desk", "work-check", "meet", "--desk", "support", "--work", "work-1", "--how", "ran"},
		{"desk", "work-check", "drop", "check-1", "--desk", "support", "--work", "work-1"},
		{"desk", "work", "list", "--desk", "support", "--limit", "0"},
		{"desk", "work", "end", "--desk", "support", "--done"},
		{"desk", "work", "end", "work-1", "--done"},
		{"desk", "work", "end", "work-1", "--desk", "support"},
	} {
		_, _, err := executeCmd(t, args...)
		wantExit(t, err, clierrors.ExitUsage, "")
	}
}

func (f *fakeDesks) GetWork(context.Context, string, string, string) (*client.WorkRecord, error) {
	return &f.record, nil
}

func (f *fakeDesks) AddWorkCheck(context.Context, string, string, string, string) (*client.WorkRecord, error) {
	return &f.record, nil
}

func (f *fakeDesks) MeetWorkCheck(
	_ context.Context, _, _, _, _ string, input client.MeetWorkCheckInput,
) (*client.WorkRecord, error) {
	f.met = input

	return &f.record, nil
}

func (f *fakeDesks) DropWorkCheck(_ context.Context, _, _, _, _, reason string) (*client.WorkRecord, error) {
	f.dropped = reason

	return &f.record, nil
}

func TestDeskWorkChecks(t *testing.T) {
	api := &fakeDesks{record: client.WorkRecord{
		ID: "work-1", Title: "Keep filters", Phase: client.WorkInProgress,
		Links:  []client.WorkLink{{Label: "Where it lives", Address: "https://example.com/12"}},
		Checks: []client.WorkCheck{{ID: "check-1", Sentence: "Filters stay", Status: client.CheckMet, HowChecked: "Tried it"}},
	}}
	at := []string{"--desk", "support", "--work", "work-1"}

	stdout, _, err := runAgainst(t, api, append([]string{"desk", "work-check", "add", "--sentence", "Filters stay"}, at...)...)
	if err != nil || stdout != "check-1\n" {
		t.Errorf("stdout = %q, err = %v", stdout, err)
	}

	_, stderr, err := runAgainst(t, api, append([]string{"desk", "work-check", "meet", "check-1", "--evidence", "https://example.com/14"}, at...)...)
	if err != nil || api.met.EvidenceLink != "https://example.com/14" {
		t.Errorf("met = %+v, err = %v", api.met, err)
	}

	wantAll(t, stderr, "Met the check: Filters stay")

	_, stderr, err = runAgainst(t, api, append([]string{"desk", "work-check", "drop", "check-1", "--because", "Cut"}, at...)...)
	if err != nil || api.dropped != "Cut" {
		t.Errorf("dropped = %q, err = %v", api.dropped, err)
	}

	wantAll(t, stderr, "Dropped the check: Filters stay")

	stdout, _, err = runAgainst(t, api, "desk", "work", "get", "work-1", "--desk", "support")
	if err != nil {
		t.Fatal(err)
	}

	wantAll(t, stdout, "Keep filters, in progress", "Where it lives: https://example.com/12",
		"- met: Filters stay\n    id: check-1\n    how it was checked: Tried it")

	api.record.Checks = []client.WorkCheck{}

	stdout, _, err = runAgainst(t, api, "desk", "work", "get", "work-1", "--desk", "support")
	if err != nil {
		t.Fatal(err)
	}

	wantAll(t, stdout, "cannot end as done without one")
}
