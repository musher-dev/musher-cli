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

const (
	testDeskID = "01a2910d-84a0-7600-86ec-9db963a0661f"
	testWorkID = "01a2910d-84a0-7600-86ec-9db963a06620"
)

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

	desk client.Desk
	// items is the desk's worklist.
	items  []client.WorkItem
	limit  int
	phase  string
	closed client.CloseWorkItemInput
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

func (f *fakeDesks) ListWorkItems(
	_ context.Context, _, _, phase string, limit int, _ string,
) (*client.Page[client.WorkItem], error) {
	f.phase, f.limit = phase, limit

	page := &client.Page[client.WorkItem]{Data: f.items}
	if limit == 1 {
		page.Meta = client.PageMeta{HasMore: true, NextCursor: "next"}
	}

	return page, nil
}

func (f *fakeDesks) GetWorkItem(context.Context, string, string, string) (*client.WorkItem, error) {
	return &f.items[0], nil
}

func (f *fakeDesks) AddWorkItem(
	_ context.Context, _, _, _ string, input client.AddWorkItemInput,
) (*client.WorkItem, error) {
	f.items = []client.WorkItem{{
		ID: testWorkID, Ref: "w-7k3f", Title: input.Title, Links: input.Links, Phase: client.WorkBacklog,
	}}

	return &f.items[0], nil
}

func (f *fakeDesks) TakeWorkItem(context.Context, string, string, string) (*client.WorkItem, error) {
	f.items[0].Phase = client.WorkInProgress

	return &f.items[0], nil
}

func (f *fakeDesks) SetWorkItemLinks(
	_ context.Context, _, _, _ string, links []client.WorkItemLink,
) (*client.WorkItem, error) {
	f.items[0].Links = links

	return &f.items[0], nil
}

func (f *fakeDesks) CloseWorkItem(
	_ context.Context, _, _, _ string, input client.CloseWorkItemInput,
) (*client.WorkItem, error) {
	f.closed = input
	f.items[0].Phase, f.items[0].Outcome, f.items[0].Result = client.WorkClosed, input.Outcome, input.Result

	return &f.items[0], nil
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
	api := &fakeDesks{}

	stdout, _, err := runAgainst(t, api, "desk", "work", "take", "--desk", "support",
		"--title", "Keep filters", "--link", "https://example.com/12")
	if err != nil || stdout != testWorkID+"\n" {
		t.Errorf("stdout = %q, err = %v", stdout, err)
	}

	if item := api.items[0]; item.Title != "Keep filters" || item.Links[0].Link != "https://example.com/12" {
		t.Errorf("item = %+v", item)
	}
}

// inProgress is a desk with one item, which the caller holds.
func inProgress() *fakeDesks {
	return &fakeDesks{items: []client.WorkItem{{
		ID: testWorkID, Ref: "w-7k3f", Title: "Keep filters", Phase: client.WorkInProgress,
		Links:     []client.WorkItemLink{{Link: "https://example.com/12", Label: "Where the work lives"}},
		StartedAt: client.APITime{Time: time.Now().Add(-2 * time.Hour)},
	}}}
}

func TestDeskWorkList(t *testing.T) {
	api := inProgress()

	stdout, stderr, err := runAgainst(t, api, "desk", "work", "list", "--desk", "support", "--phase", "in-progress", "--limit", "1")
	if err != nil || api.phase != client.WorkInProgress || api.limit != 1 {
		t.Fatalf("phase = %q, limit = %d, err = %v", api.phase, api.limit, err)
	}

	wantAll(t, stdout, testWorkID, "w-7k3f", "in progress", "2h", "Keep filters")
	wantAll(t, stderr, "there are more", "--cursor next")
}

// The Musher development container's desk command reads these fields of --json.
func TestDeskWorkListKeepsTheFieldsScriptsRead(t *testing.T) {
	stdout, _, err := runAgainst(t, inProgress(), "desk", "work", "list", "--desk", "support",
		"--phase", "in-progress", "--all", "--json")
	if err != nil {
		t.Fatal(err)
	}

	wantAll(t, stdout, `{"data":[{"id":"`+testWorkID+`"`, `"title":"Keep filters"`, `"workLink":"https://example.com/12"`,
		`"phase":"IN_PROGRESS"`, `"resultLinks":[]`, `"takenAt":"2`, `"meta":{"hasMore":false`)
}

func TestDeskWorkGet(t *testing.T) {
	api := inProgress()
	item := &api.items[0]
	item.Summary, item.Standing, item.Notes = "Filters stay", "In review", "Ask \x1b[31mDesign"
	item.Checks = []client.WorkItemCheck{
		{ID: "c-1", Sentence: "Filters stay after a reload", State: client.CheckOpen},
		{ID: "c-2", Sentence: "A test covers it", State: client.CheckMet, Evidence: "Ran it"},
	}
	item.Blocks = []client.WorkItemBlock{{Reason: "INPUT", Note: "Which tabs?", Link: "https://example.com/q"}}

	stdout, _, err := runAgainst(t, api, "desk", "work", "get", "w-7k3f", "--desk", "support")
	if err != nil {
		t.Fatal(err)
	}

	wantAll(t, stdout, "w-7k3f, in progress\nKeep filters", "What will be different\n  Filters stay", "In review",
		"- open: Filters stay after a reload", "- met: A test covers it\n    Ran it", "- Which tabs? https://example.com/q",
		"- Where the work lives: https://example.com/12")

	if strings.Contains(stdout, "\x1b") {
		t.Errorf("stdout = %q, want nothing that steers a terminal", stdout)
	}

	stdout, _, err = runAgainst(t, api, "desk", "work", "get", "w-7k3f", "--desk", "support", "--json")
	if err != nil {
		t.Fatal(err)
	}

	wantAll(t, stdout, `"ref":"w-7k3f"`, `"state":"OPEN"`)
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
		{name: "done", flags: endFlags{done: true, summary: "Shipped"}, endsAs: platform.WorkDone},
		{name: "unfinished", flags: endFlags{unfinished: "handed-back"}, endsAs: platform.WorkUnfinished, reason: "HANDED_BACK"},
		{name: "neither", wantErrFor: "Say how the work ended"},
		{name: "both", flags: endFlags{done: true, unfinished: "blocked"}, wantErrFor: "Say how the work ended"},
		{name: "unknown reason", flags: endFlags{unfinished: "bored"}, wantErrFor: "does not take bored"},
		{name: "http result", flags: endFlags{done: true, links: []string{"http://example.com"}}, wantErrFor: "has to be an https URL"},
		{name: "long summary", flags: endFlags{done: true, summary: strings.Repeat("é", 2001)}, wantErrFor: "1 characters too long"},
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
	api := inProgress()

	_, stderr, err := runAgainst(t, api, "desk", "work", "end", testWorkID, "--desk", "support",
		"--unfinished", "handed-back", "--summary", "Growth has it", "--result", "https://example.com/14")
	if err != nil || api.closed != (client.CloseWorkItemInput{Outcome: client.OutcomeHandedOff, Result: "Growth has it"}) {
		t.Fatalf("closed = %+v, err = %v", api.closed, err)
	}

	if links := api.items[0].Links; len(links) != 2 || links[1].Link != "https://example.com/14" {
		t.Errorf("links = %+v", links)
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
		{"desk", "work", "take", "--desk", "support", "--title", "Keep filters"},
		{"desk", "work", "list", "--desk", "support", "--limit", "0"},
		{"desk", "work", "take", "--desk", "support", "--title", "Keep filters", "--link", "http://example.com/12"},
		{"desk", "work", "get", "w-7k3f"},
		{"desk", "work", "end", "--desk", "support", "--done"},
		{"desk", "work", "end", "work-1", "--done"},
		{"desk", "work", "end", "work-1", "--desk", "support"},
	} {
		_, _, err := executeCmd(t, args...)
		wantExit(t, err, clierrors.ExitUsage, "")
	}
}
