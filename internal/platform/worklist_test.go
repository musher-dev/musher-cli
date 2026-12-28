package platform_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/platform"
)

const (
	testTitle = "Keep filters"
	testLink  = "https://example.com/12"
)

// me and other are two who staff the desk.
var (
	me    = client.DeskHolder{Kind: "AGENT", ID: "agent-1"}
	other = client.DeskHolder{Kind: "MEMBER", ID: "user-2"}
)

// fakeWorklist keeps a worklist by the platform's rules, as far as these tests
// need them.
type fakeWorklist struct {
	fakeDesks

	items []client.WorkItem
	// byKey is what the platform remembers of the keys it has seen.
	byKey map[string]client.WorkItem
	// pageSize cuts the list into pages.
	pageSize int
	// lose fails the next call of a name after it has done its work.
	lose map[string]bool
	// fail is what every call answers.
	fail error
	// refuse is what the next call of a name answers, and it changes nothing.
	refuse map[string]error
	// lists counts the pages that were read.
	lists int
	// writes are the calls that change something.
	writes []string
}

func refused(refusal string) error {
	return &client.HTTPStatusError{Status: 409, Problem: &client.Problem{
		Type: "https://example.com/errors/work-item-refused", Status: 409,
		Extensions: map[string]json.RawMessage{"refusal": json.RawMessage(`"` + refusal + `"`)},
	}}
}

func (f *fakeWorklist) done(name string, item *client.WorkItem) (*client.WorkItem, error) {
	f.writes = append(f.writes, name)

	if f.lose[name] {
		f.lose[name] = false

		return nil, &client.RequestError{Operation: name, Cause: context.DeadlineExceeded}
	}

	answer := *item

	return &answer, nil
}

func (f *fakeWorklist) find(ref string) *client.WorkItem {
	for index := range f.items {
		if f.items[index].Ref == ref {
			return &f.items[index]
		}
	}

	return nil
}

func (f *fakeWorklist) ListWorkItems(
	_ context.Context, _, _, phase string, limit int, cursor string,
) (*client.Page[client.WorkItem], error) {
	f.lists++

	if f.fail != nil {
		return nil, f.fail
	}

	var kept []client.WorkItem

	for _, closed := range []bool{false, true} {
		for index := range f.items {
			item := f.items[index]
			if (item.Phase == client.WorkClosed) == closed && (phase == "" || phase == item.Phase) {
				kept = append(kept, item)
			}
		}
	}

	start := 0
	if cursor != "" {
		_, _ = fmt.Sscan(cursor, &start)
	}

	if f.pageSize > 0 {
		limit = min(limit, f.pageSize)
	}

	end := min(start+limit, len(kept))
	page := &client.Page[client.WorkItem]{Data: kept[start:end]}

	if end < len(kept) {
		page.Meta = client.PageMeta{HasMore: true, NextCursor: strconv.Itoa(end)}
	}

	return page, nil
}

func (f *fakeWorklist) GetWorkItem(_ context.Context, _, _, ref string) (*client.WorkItem, error) {
	item := f.find(ref)
	if f.fail != nil || item == nil {
		return nil, notFound()
	}

	answer := *item

	return &answer, nil
}

func (f *fakeWorklist) AddWorkItem(
	_ context.Context, _, _, key string, input client.AddWorkItemInput,
) (*client.WorkItem, error) {
	if key == "" {
		return nil, &client.HTTPStatusError{Status: 422}
	}

	if kept, ok := f.byKey[key]; ok {
		return &kept, nil
	}

	number := len(f.items) + 1
	item := client.WorkItem{
		ID: workID(number), Ref: fmt.Sprintf("w-%04d", number), Title: input.Title, Links: input.Links, Phase: client.WorkBacklog,
	}
	f.items = append(f.items, item)

	if f.byKey == nil {
		f.byKey = map[string]client.WorkItem{}
	}

	f.byKey[key] = item

	return f.done("add", &item)
}

func (f *fakeWorklist) TakeWorkItem(_ context.Context, _, _, ref string) (*client.WorkItem, error) {
	item := f.find(ref)

	if err := f.refuse["take"]; err != nil {
		delete(f.refuse, "take")

		return nil, err
	}

	switch {
	case item.Phase == client.WorkClosed:
		return nil, refused(client.RefusalWrongPhase)
	case item.Phase == client.WorkInProgress && *item.Holder != me:
		return nil, refused(client.RefusalAlreadyTaken)
	}

	item.Phase, item.Holder = client.WorkInProgress, &me
	item.StartedAt = client.APITime{Time: time.Now()}

	return f.done("take", item)
}

func (f *fakeWorklist) SetWorkItemLinks(
	_ context.Context, _, _, ref string, links []client.WorkItemLink,
) (*client.WorkItem, error) {
	item := f.find(ref)
	item.Links = links

	return f.done("links", item)
}

func (f *fakeWorklist) CloseWorkItem(
	_ context.Context, _, _, ref string, input client.CloseWorkItemInput,
) (*client.WorkItem, error) {
	item := f.find(ref)

	switch {
	case item.Phase == client.WorkClosed:
		return nil, refused(client.RefusalWrongPhase)
	case item.Holder != nil && *item.Holder != me:
		return nil, refused(client.RefusalNotHolder)
	}

	item.Phase, item.Outcome, item.Result = client.WorkClosed, input.Outcome, input.Result
	item.ClosedAt = client.APITime{Time: time.Now()}

	return f.done("close", item)
}

func workID(number int) string { return fmt.Sprintf("01a2910d-84a0-7600-86ec-%012d", number) }

func held(number int, holder *client.DeskHolder) client.WorkItem {
	item := client.WorkItem{
		ID: workID(number), Ref: fmt.Sprintf("w-%04d", number), Title: testTitle, Phase: client.WorkBacklog,
		Links: []client.WorkItemLink{{Link: testLink}},
	}

	if holder != nil {
		item.Phase, item.Holder = client.WorkInProgress, holder
		item.StartedAt = client.APITime{Time: time.Now()}
	}

	return item
}

func onList(api *fakeWorklist) *platform.Service { return platform.New(api, platform.Scope{}) }

func take(t *testing.T, api *fakeWorklist) (*platform.WorkRecord, error) {
	t.Helper()

	//nolint:wrapcheck // the test reads the error itself
	return onList(api).TakeWork(t.Context(), testDeskID, platform.TakeWorkInput{Title: testTitle + " ", WorkLink: testLink})
}

func TestTakeWorkAddsAndTakes(t *testing.T) {
	t.Parallel()

	api := &fakeWorklist{}

	record, err := take(t, api)
	if err != nil || record.ID != workID(1) || record.Phase != platform.WorkInProgress || record.WorkLink != testLink {
		t.Fatalf("TakeWork() = %+v, %v", record, err)
	}

	if !slices.Equal(api.writes, []string{"add", "take"}) {
		t.Errorf("writes = %v", api.writes)
	}
}

func TestTakeWorkAgainTakesNothingTwice(t *testing.T) {
	t.Parallel()

	for _, lost := range []string{"", "add", "take"} {
		api := &fakeWorklist{lose: map[string]bool{lost: true}}

		_, err := take(t, api)
		if (err != nil) != (lost != "") {
			t.Fatalf("lost %q: err = %v", lost, err)
		}

		if err != nil {
			if cliErr := wantMessage(t, err, clierrors.ExitTimeout, "answer was lost"); !strings.Contains(cliErr.Hint, "again") {
				t.Errorf("hint = %q", cliErr.Hint)
			}
		}

		record, err := take(t, api)
		if err != nil || record.ID != workID(1) || len(api.items) != 1 {
			t.Errorf("lost %q: second take = %+v, %v, with %d items", lost, record, err, len(api.items))
		}
	}
}

func TestTakeWorkKeepsItsKeyUntilTheWorkEnds(t *testing.T) {
	t.Parallel()

	// Two runs at once both see an empty list. The same key makes them one.
	first, second := &fakeWorklist{}, &fakeWorklist{}

	for _, api := range []*fakeWorklist{first, second} {
		if _, err := take(t, api); err != nil {
			t.Fatal(err)
		}
	}

	if key := onlyKey(first); key == "" || key != onlyKey(second) {
		t.Errorf("keys = %v and %v, want the same", first.byKey, second.byKey)
	}

	// Once it has ended, the same title and link are new work.
	if _, err := onList(first).EndWork(t.Context(), testDeskID, workID(1), &platform.EndWorkInput{EndsAs: platform.WorkDone}); err != nil {
		t.Fatal(err)
	}

	record, err := take(t, first)
	if err != nil || record.ID != workID(2) || len(first.byKey) != 2 {
		t.Errorf("take after the end = %+v, %v, keys %v", record, err, first.byKey)
	}
}

func onlyKey(api *fakeWorklist) string {
	for key := range api.byKey {
		return key
	}

	return ""
}

func TestTakeWorkThatIsOnTheList(t *testing.T) {
	t.Parallel()

	// Somebody put it there, on the second page.
	waiting := held(2, nil)
	first := held(1, &other)
	first.Title = "Something else"
	api := &fakeWorklist{items: []client.WorkItem{first, waiting}, pageSize: 1}

	record, err := take(t, api)
	if err != nil || record.ID != waiting.ID || !slices.Equal(api.writes, []string{"take"}) {
		t.Errorf("TakeWork() = %+v, %v, writes %v", record, err, api.writes)
	}

	// It is the work when its source is what the link opens, too.
	sourced := held(1, nil)
	sourced.Links, sourced.Source = nil, &client.WorkItemSource{System: "github", ExternalID: "acme/app#12", Link: testLink}

	record, err = take(t, &fakeWorklist{items: []client.WorkItem{sourced}})
	if err != nil || record.ID != sourced.ID || record.WorkLink != testLink {
		t.Errorf("TakeWork() of a sourced item = %+v, %v", record, err)
	}

	api = &fakeWorklist{items: []client.WorkItem{held(1, &other)}}
	_, err = take(t, api)
	wantMessage(t, err, clierrors.ExitConflict, "Someone else at")

	if len(api.items) != 1 {
		t.Errorf("items = %+v, want none added beside the one somebody holds", api.items)
	}
}

func TestTakeWorkWithoutStaffingTheDesk(t *testing.T) {
	t.Parallel()

	_, err := onList(&fakeWorklist{fail: &client.HTTPStatusError{Status: 403}}).TakeWork(
		t.Context(), testDeskID, platform.TakeWorkInput{Title: testTitle, WorkLink: testLink})
	wantMessage(t, err, clierrors.ExitPermission, "nothing was taken")

	_, err = platform.New(&readOnlyWorklist{}, platform.Scope{}).TakeWork(
		t.Context(), testDeskID, platform.TakeWorkInput{Title: testTitle, WorkLink: testLink})
	wantMessage(t, err, clierrors.ExitNotFound, "You do not staff the desk")
}

// readOnlyWorklist belongs to a desk the caller may read and does not staff.
type readOnlyWorklist struct{ fakeWorklist }

func (*readOnlyWorklist) AddWorkItem(
	context.Context, string, string, string, client.AddWorkItemInput,
) (*client.WorkItem, error) {
	return nil, notFound()
}

func TestEndWorkOutcomes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name            string
		input           platform.EndWorkInput
		checks          []client.WorkItemCheck
		outcome, result string
		phase, reason   string
		summary         string
	}{
		{
			name: "done", input: platform.EndWorkInput{EndsAs: platform.WorkDone, Summary: " Shipped "},
			outcome: "COMPLETED", result: "Shipped", phase: "DONE", summary: "Shipped",
		},
		{
			name: "done without a summary", input: platform.EndWorkInput{EndsAs: platform.WorkDone},
			outcome: "COMPLETED", result: "Done. No summary was given.", phase: "DONE", summary: "Done. No summary was given.",
		},
		{
			name: "done with a met check", input: platform.EndWorkInput{EndsAs: platform.WorkDone},
			checks: []client.WorkItemCheck{{State: client.CheckMet}}, outcome: "COMPLETED", phase: "DONE",
		},
		{
			name:    "blocked",
			input:   platform.EndWorkInput{EndsAs: platform.WorkUnfinished, UnfinishedReason: "BLOCKED", Summary: "No access"},
			outcome: "NOT_PLANNED", result: "Ended blocked. No access", phase: "UNFINISHED", reason: "BLOCKED", summary: "No access",
		},
		{
			name:    "blocked without a summary",
			input:   platform.EndWorkInput{EndsAs: platform.WorkUnfinished, UnfinishedReason: "BLOCKED"},
			outcome: "NOT_PLANNED", result: "Ended blocked.", phase: "UNFINISHED", reason: "BLOCKED",
		},
		{
			name:    "handed back",
			input:   platform.EndWorkInput{EndsAs: platform.WorkUnfinished, UnfinishedReason: "HANDED_BACK"},
			outcome: "HANDED_OFF", phase: "UNFINISHED", reason: "HANDED_BACK",
		},
		{
			name:    "dropped",
			input:   platform.EndWorkInput{EndsAs: platform.WorkUnfinished, UnfinishedReason: "DROPPED"},
			outcome: "NOT_PLANNED", phase: "UNFINISHED", reason: "DROPPED",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			item := held(1, &me)
			item.Checks = test.checks
			api := &fakeWorklist{items: []client.WorkItem{item}}

			// The second time answers the first one's record.
			for range 2 {
				record, err := onList(api).EndWork(t.Context(), testDeskID, item.ID, &test.input)
				if err != nil {
					t.Fatal(err)
				}

				if record.Phase != test.phase || record.UnfinishedReason != test.reason || record.Summary != test.summary {
					t.Errorf("record = %+v", record)
				}
			}

			if got := api.items[0]; got.Outcome != test.outcome || got.Result != test.result {
				t.Errorf("item = %+v", got)
			}

			if !slices.Equal(api.writes, []string{"close"}) {
				t.Errorf("writes = %v", api.writes)
			}
		})
	}
}

func TestEndWorkKeepsItsResultLinks(t *testing.T) {
	t.Parallel()

	api := &fakeWorklist{items: []client.WorkItem{held(1, &me)}, lose: map[string]bool{"close": true}}
	input := &platform.EndWorkInput{
		EndsAs: platform.WorkDone, Summary: "Shipped", ResultLinks: []string{"https://example.com/14", testLink},
	}

	_, err := onList(api).EndWork(t.Context(), testDeskID, "w-0001", input)
	wantMessage(t, err, clierrors.ExitTimeout, "Could not end the work")

	record, err := onList(api).EndWork(t.Context(), testDeskID, "w-0001", input)
	if err != nil || record.WorkLink != testLink || !slices.Equal(record.ResultLinks, []string{"https://example.com/14"}) {
		t.Errorf("EndWork() = %+v, %v", record, err)
	}

	if !slices.Equal(api.writes, []string{"take", "links", "close"}) {
		t.Errorf("writes = %v", api.writes)
	}

	input.ResultLinks = nil
	for index := range 20 {
		input.ResultLinks = append(input.ResultLinks, fmt.Sprintf("https://example.com/r/%d", index))
	}

	_, err = onList(&fakeWorklist{items: []client.WorkItem{held(1, &me)}}).EndWork(t.Context(), testDeskID, "w-0001", input)
	wantMessage(t, err, clierrors.ExitUsage, "21 links")
}

func TestEndWorkRefusals(t *testing.T) {
	t.Parallel()

	closed := held(1, &me)
	closed.Phase, closed.Outcome, closed.Result = client.WorkClosed, client.OutcomeCompleted, "Shipped"

	checked := held(1, &me)
	checked.Checks = []client.WorkItemCheck{{Sentence: "Filters stay", State: client.CheckOpen}}

	done := platform.EndWorkInput{EndsAs: platform.WorkDone, ResultLinks: []string{"https://example.com/14"}}

	tests := []struct {
		name    string
		item    client.WorkItem
		input   platform.EndWorkInput
		work    string
		code    int
		message string
	}{
		{"somebody else's, with links", held(1, &other), done, workID(1), clierrors.ExitConflict, "You do not hold the work"},
		{
			"somebody else's", held(1, &other),
			platform.EndWorkInput{EndsAs: platform.WorkDone},
			workID(1),
			clierrors.ExitConflict, "You do not hold the work",
		},
		{"nobody's", held(1, nil), done, workID(1), clierrors.ExitConflict, "Nobody holds this work"},
		{"ended another way", closed, done, workID(1), clierrors.ExitConflict, "already ended"},
		{"open checks", checked, done, workID(1), clierrors.ExitConflict, "open checks: Filters stay"},
		{"no such id", held(1, &me), done, workID(9), clierrors.ExitNotFound, "No work with the id"},
		{"no such ref", held(1, &me), done, "w-9999", clierrors.ExitNotFound, "No work with the id"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			api := &fakeWorklist{items: []client.WorkItem{test.item}}

			_, err := onList(api).EndWork(t.Context(), testDeskID, test.work, &test.input)
			wantMessage(t, err, test.code, test.message)

			if len(api.writes) > 0 {
				t.Errorf("writes = %v, want nothing written before a refusal", api.writes)
			}
		})
	}
}

func TestListWork(t *testing.T) {
	t.Parallel()

	done, dropped := held(2, &me), held(3, &me)
	done.Phase, done.Outcome = client.WorkClosed, client.OutcomeCompleted
	dropped.Phase, dropped.Outcome = client.WorkClosed, client.OutcomeNotPlanned

	// Nobody ever took this one.
	untaken := held(5, nil)
	untaken.Phase, untaken.Outcome = client.WorkClosed, client.OutcomeNotPlanned

	// Somebody took this one and gave it back.
	returned := held(6, nil)
	returned.Phase, returned.StartedAt = client.WorkReady, client.APITime{Time: time.Now()}

	api := &fakeWorklist{items: []client.WorkItem{held(4, nil), returned, done, untaken, dropped, held(1, &me)}}

	tests := map[string][]string{
		"":                      {workID(1), workID(2), workID(3)},
		platform.WorkInProgress: {workID(1)},
		client.WorkBacklog:      {workID(4)},
		client.WorkReady:        {workID(6)},
		platform.WorkDone:       {workID(2)},
		platform.WorkUnfinished: {workID(3)},
	}

	for phase, want := range tests {
		page, err := onList(api).ListWork(t.Context(), platform.ListWorkInput{Desk: testDeskID, Phase: phase})
		if err != nil {
			t.Fatal(err)
		}

		var ids []string
		for index := range page.Data {
			ids = append(ids, page.Data[index].ID)
		}

		if !slices.Equal(ids, want) {
			t.Errorf("phase %q = %v, want %v", phase, ids, want)
		}
	}

	// A limit counts what is listed, not what was read to find it.
	page, err := onList(api).ListWork(t.Context(), platform.ListWorkInput{
		Limit: 1, Desk: testDeskID, Phase: platform.WorkUnfinished,
	})
	if err != nil || len(page.Data) != 1 || page.Data[0].ID != workID(3) {
		t.Errorf("page = %+v, %v", page, err)
	}
}

// Few requests find a few records among many others, and going on from the cursor
// skips none.
func TestListWorkReadsWholePages(t *testing.T) {
	t.Parallel()

	api := &fakeWorklist{}

	var want []string

	for number := range 300 {
		item := held(number, &me)
		item.Phase, item.Outcome = client.WorkClosed, client.OutcomeCompleted

		if number%60 == 59 {
			item.Outcome = client.OutcomeNotPlanned
			want = append(want, item.ID)
		}

		api.items = append(api.items, item)
	}

	for limit, most := range map[int]int{1: 2, 2: 3, 50: 3} {
		var ids []string

		input := platform.ListWorkInput{Limit: limit, Desk: testDeskID, Phase: platform.WorkUnfinished}

		for {
			api.lists = 0

			page, err := onList(api).ListWork(t.Context(), input)
			if err != nil {
				t.Fatal(err)
			}

			if len(page.Data) > limit || api.lists > most {
				t.Errorf("limit %d: %d records in %d requests, want at most %d", limit, len(page.Data), api.lists, most)
			}

			for index := range page.Data {
				ids = append(ids, page.Data[index].ID)
			}

			if !page.Meta.HasMore {
				break
			}

			input.Cursor = page.Meta.NextCursor
		}

		if !slices.Equal(ids, want) {
			t.Errorf("limit %d: ids = %v, want %v", limit, ids, want)
		}
	}
}

func TestWorkRecordTellsTheWorkLinkFromResults(t *testing.T) {
	t.Parallel()

	const result = "https://example.com/14"

	// A teammate added it without a link.
	bare := held(1, &me)
	bare.Links = nil

	record, err := onList(&fakeWorklist{items: []client.WorkItem{bare}}).EndWork(t.Context(), testDeskID, "w-0001",
		&platform.EndWorkInput{EndsAs: platform.WorkDone, ResultLinks: []string{result}})
	if err != nil || record.WorkLink != "" || !slices.Equal(record.ResultLinks, []string{result}) {
		t.Errorf("EndWork() = %+v, %v", record, err)
	}

	// platform-api copied it, and its work link was not https.
	copied := held(1, &me)
	copied.Links = []client.WorkItemLink{{Link: result}}
	copied.Notes = "Kind of work: Fix\nLink: http://example.com/12\nLink: http://example.com/13"

	record = platform.WorkRecordOf(&copied)
	if record.WorkLink != "http://example.com/12" || !slices.Equal(record.ResultLinks, []string{result}) {
		t.Errorf("copied record = %+v", record)
	}
}

func TestTakeWorkSaysTheItemIsOnTheList(t *testing.T) {
	t.Parallel()

	api := &fakeWorklist{refuse: map[string]error{"take": &client.HTTPStatusError{Status: 503}}}

	_, err := take(t, api)
	if cliErr := wantCode(t, err, (&client.HTTPStatusError{Status: 503}).ExitCode()); !strings.Contains(cliErr.Message, "on the worklist as w-0001") ||
		!strings.Contains(cliErr.Hint, "safe to run the same command again") {
		t.Errorf("error = %+v", cliErr)
	}

	record, err := take(t, api)
	if err != nil || record.ID != workID(1) || len(api.items) != 1 {
		t.Errorf("second take = %+v, %v, with %d items", record, err, len(api.items))
	}

	// The platform still answers the first key with an item that has ended since.
	api = &fakeWorklist{refuse: map[string]error{"take": refused(client.RefusalWrongPhase)}}
	_, err = take(t, api)
	wantMessage(t, err, clierrors.ExitConflict, "has already ended")
}

func TestEndWorkNobodyHoldsSaysHowToTakeIt(t *testing.T) {
	t.Parallel()

	bare := held(1, nil)
	bare.Links = nil

	for hint, item := range map[string]client.WorkItem{"Take it first": held(1, nil), "no https link": bare} {
		_, err := onList(&fakeWorklist{items: []client.WorkItem{item}}).EndWork(
			t.Context(), testDeskID, "w-0001", &platform.EndWorkInput{EndsAs: platform.WorkDone})
		if cliErr := wantCode(t, err, clierrors.ExitConflict); !strings.Contains(cliErr.Hint, hint) {
			t.Errorf("hint = %q, want %q", cliErr.Hint, hint)
		}
	}
}

func TestWorklistNotFoundSaysWhy(t *testing.T) {
	t.Parallel()

	list := func(api *fakeWorklist) error {
		api.fail = notFound()
		_, err := onList(api).ListWork(t.Context(), platform.ListWorkInput{Desk: testDeskID})

		return err //nolint:wrapcheck // the test reads the error itself
	}

	wantMessage(t, list(&fakeWorklist{err: notFound()}), clierrors.ExitNotFound, "no desks to show")
	wantMessage(t, list(&fakeWorklist{err: notFound(), desks: twoPages()}), clierrors.ExitNotFound, "No desk with")

	api := &fakeWorklist{fail: notFound(), err: notFound()}
	_, err := onList(api).GetWork(t.Context(), testDeskID, "w-0001")
	wantMessage(t, err, clierrors.ExitNotFound, "no desks to show")
}
