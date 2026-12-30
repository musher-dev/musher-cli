package deskwork_test

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/musher-dev/musher-cli/internal/deskwork"
	"github.com/musher-dev/musher-cli/internal/deskwork/sqlitestore"
)

const copied = "support"

var (
	keeper  = deskwork.Caller{Name: "d2", Role: deskwork.RoleCoordinator}
	address = deskwork.Address{API: "https://api.example", Organization: "org-1", Desk: "desk-1"}
	midday  = time.Date(2026, 3, 2, 12, 0, 0, 0, time.UTC)
)

// copyTest is a worklist and what a sync would do with it.
type copyTest struct {
	*testing.T

	service *deskwork.Service
	now     time.Time
}

func newCopyTest(t *testing.T) *copyTest {
	t.Helper()

	store, err := sqlitestore.Open(t.Context(), filepath.Join(t.TempDir(), "worklists.db"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = store.Close() })

	test := &copyTest{T: t, now: midday}
	test.service = deskwork.New(store, deskwork.Mint{Now: func() time.Time {
		test.now = test.now.Add(time.Minute)

		return test.now
	}})

	return test
}

func (c *copyTest) do(actions ...deskwork.Action) *deskwork.Item {
	c.Helper()

	result, err := c.service.Apply(c.Context(), copied, keeper, actions...)
	if err != nil {
		c.Fatal(err)
	}

	return result.Item
}

func (c *copyTest) refused(code deskwork.Code, action deskwork.Action) {
	c.Helper()

	if _, err := c.service.Apply(c.Context(), copied, keeper, action); deskwork.CodeOf(err) != code {
		c.Errorf("%s = %v, want %s", action.Name(), err, code)
	}
}

func (c *copyTest) connect() *deskwork.Copy {
	c.Helper()

	known, err := c.service.Connect(c.Context(), copied, address)
	if err != nil {
		c.Fatal(err)
	}

	return known
}

// claim connects the list, and settles the answer to its first claim.
func (c *copyTest) claim(changes ...deskwork.Item) {
	c.Helper()
	c.settle(&deskwork.Answer{ListID: c.connect().ListID, Writer: 1, Changes: changes})
}

func (c *copyTest) settle(answer *deskwork.Answer) {
	c.Helper()

	if answer.Writer == 0 {
		answer.Writer = 1
	}

	if err := c.service.Settle(c.Context(), copied, answer); err != nil {
		c.Fatal(err)
	}
}

func (c *copyTest) unsent() *deskwork.Outgoing {
	c.Helper()

	outgoing, err := c.service.Unsent(c.Context(), copied)
	if err != nil {
		c.Fatal(err)
	}

	return outgoing
}

// accept settles a send of all there is, with every item applied. Musher's
// generation of each is the one here and 100.
func (c *copyTest) accept() {
	c.Helper()

	outgoing := c.unsent()
	answer := &deskwork.Answer{Applied: last(outgoing)}

	for i := range outgoing.Items {
		item := &outgoing.Items[i].Item
		answer.Results = append(answer.Results, deskwork.ItemAnswer{
			ItemID: item.ID, ID: item.ID, Ref: item.Ref, Generation: item.Generation + 100,
		})
	}

	c.settle(answer)
}

func last(outgoing *deskwork.Outgoing) *deskwork.Mark {
	if len(outgoing.Lines) == 0 {
		return outgoing.Copy.Applied
	}

	line := &outgoing.Lines[len(outgoing.Lines)-1]

	return &deskwork.Mark{Sequence: line.Sequence, OperationID: line.ID}
}

func (c *copyTest) get(ref string) *deskwork.Record {
	c.Helper()

	record, err := c.service.Get(c.Context(), copied, ref)
	if err != nil {
		c.Fatal(err)
	}

	return record
}

// sends compares the lines and items that are to be sent.
func (c *copyTest) sends(lines, items string) {
	c.Helper()

	outgoing := c.unsent()

	var gotLines, gotItems []string

	for i := range outgoing.Lines {
		gotLines = append(gotLines, strings.TrimSpace(outgoing.Lines[i].Ref+" "+outgoing.Lines[i].Action))
	}

	for i := range outgoing.Items {
		gotItems = append(gotItems, outgoing.Items[i].Item.Ref)
	}

	if got := strings.Join(gotLines, ", "); got != lines {
		c.Errorf("the lines to send are %q, not %q", got, lines)
	}

	if got := strings.Join(gotItems, " "); got != items {
		c.Errorf("the items to send are %q, not %q", got, items)
	}
}

// theirs is an open item as Musher has it.
func theirs(last, ref, title string, generation int) deskwork.Item {
	return deskwork.Item{
		ID: "0195f2a0-0000-7000-8000-00000000000" + last, Ref: ref, Title: title, Phase: deskwork.PhaseBacklog,
		AddedBy: deskwork.Actor{Name: "other", Role: deskwork.RoleCoordinator},
		AddedAt: midday.Add(-time.Hour), UpdatedAt: midday.Add(-time.Hour), Generation: generation,
	}
}

// closedThere is an item as Musher closed it.
func closedThere(item *deskwork.Item, generation int, at time.Time) *deskwork.Item {
	closed := *item
	closed.Phase, closed.Outcome, closed.ClosedAt = deskwork.PhaseClosed, deskwork.OutcomeNotPlanned, &at
	closed.Blocks, closed.Generation, closed.UpdatedAt = nil, generation, at

	return &closed
}

func TestConnectMintsOneList(t *testing.T) {
	t.Parallel()

	test := newCopyTest(t)

	first := test.connect()
	if first.ListID == "" || test.connect().ListID != first.ListID {
		t.Errorf("connecting again gave another list than %q", first.ListID)
	}

	elsewhere := address
	elsewhere.Organization = "org-2"

	// Nobody has agreed to a claim yet, so another desk can still be asked.
	other, err := test.service.Connect(t.Context(), copied, elsewhere)
	if err != nil || other.ListID == first.ListID {
		t.Errorf("Connect() to another desk = %+v, %v", other, err)
	}

	if again := test.connect(); again.ListID != first.ListID {
		t.Errorf("the first desk has the list %q now, not %q", again.ListID, first.ListID)
	}

	if _, err := test.service.Unsent(t.Context(), copied); deskwork.CodeOf(err) != deskwork.CodeConflict {
		t.Errorf("Unsent() before a claim = %v", err)
	}

	test.claim()

	if _, err := test.service.Connect(t.Context(), copied, elsewhere); deskwork.CodeOf(err) != deskwork.CodeConflict {
		t.Errorf("Connect() to another desk after a claim = %v", err)
	}

	// As a second sync does that was claiming at the other desk meanwhile.
	late := &deskwork.Answer{ListID: other.ListID, Writer: 1}
	if err := test.service.Settle(t.Context(), copied, late); deskwork.CodeOf(err) != deskwork.CodeConflict {
		t.Errorf("Settle() of another desk's claim = %v", err)
	}
}

func TestFirstClaimLeavesClosedWorkHere(t *testing.T) {
	t.Parallel()

	test := newCopyTest(t)
	open := test.do(&deskwork.Add{Title: "Open"}).Ref
	done := test.do(&deskwork.Add{Title: "Closed", Notes: "Only here"}).Ref
	test.do(&deskwork.Close{Ref: done, Outcome: deskwork.OutcomeNotPlanned})

	if _, err := test.service.Apply(t.Context(), copied, keeper, &deskwork.SetLimit{Limit: 2}); err != nil {
		t.Fatal(err)
	}

	test.claim()
	test.sends(open+" add", open)

	if limit := test.unsent().Limit; limit != 2 {
		t.Errorf("the limit is %d", limit)
	}

	// Both, once something is done to them after the claim.
	test.do(&deskwork.Close{Ref: open, Outcome: deskwork.OutcomeNotPlanned})
	test.do(&deskwork.Reopen{Ref: done})
	test.sends(open+" add, "+open+" close, "+done+" reopen", open+" "+done)
}

func TestUnsentStartsAfterWhatWasApplied(t *testing.T) {
	t.Parallel()

	test := newCopyTest(t)
	one := test.do(&deskwork.Add{Title: "One"}).Ref
	test.claim()

	// The list's own name and another desk of the file take places in the same count.
	if _, err := test.service.Apply(t.Context(), "sales", keeper, &deskwork.Add{Title: "Theirs"}); err != nil {
		t.Fatal(err)
	}

	two := test.do(&deskwork.Add{Title: "Two"}).Ref

	if lines := test.unsent().Lines; len(lines) != 2 || lines[1].Sequence != lines[0].Sequence+3 {
		t.Errorf("the lines are %+v", lines)
	}

	test.accept()
	test.sends("", "")

	test.do(&deskwork.Move{Ref: two, To: deskwork.PositionTop})
	test.sends(two+" move", two)

	outgoing := test.unsent()
	if want := []string{test.get(two).Item.ID, test.get(one).Item.ID}; !slices.Equal(outgoing.Order, want) {
		t.Errorf("the order is %v, not %v", outgoing.Order, want)
	}

	if outgoing.Copy.Writer != 1 || outgoing.Copy.SyncedAt.IsZero() {
		t.Errorf("the copy is %+v", outgoing.Copy)
	}
}

func TestAnswerAboutALineThatIsNotHereIsRefused(t *testing.T) {
	t.Parallel()

	test := newCopyTest(t)
	test.do(&deskwork.Add{Title: "One"})
	test.claim()

	mark := last(test.unsent())
	mark.OperationID = "0195f2a0-0000-7000-8000-000000000009"

	err := test.service.Settle(t.Context(), copied, &deskwork.Answer{Writer: 1, Applied: mark})
	if deskwork.CodeOf(err) != deskwork.CodeConflict {
		t.Errorf("Settle() = %v", err)
	}

	if test.unsent().Copy.Applied != nil {
		t.Error("a refused answer was kept")
	}
}

func TestHistoryLeavesOutTheTextsOfAnEdit(t *testing.T) {
	t.Parallel()

	test := newCopyTest(t)
	source := &deskwork.Source{System: "github", ExternalID: "acme/shop#1"}
	item := test.do(&deskwork.Add{Title: "One", Summary: "Early", Source: source, Checks: []deskwork.NewCheck{{ID: "c-1", Sentence: "Works."}}})
	other := test.do(&deskwork.Add{Title: "Two"}).Ref
	ref, notes := item.Ref, "secret plan"

	test.do(&deskwork.Describe{Ref: ref, Generation: &item.Generation, Notes: &notes})
	test.do(&deskwork.MeetCheck{Ref: ref, CheckID: "c-1", Evidence: "Saw it."})
	test.do(&deskwork.AddBlock{Ref: ref, BlockID: "b-1", Reason: deskwork.BlockDependency, Note: "Two first", Item: other})
	test.do(&deskwork.Move{Ref: ref, After: other})
	test.do(&deskwork.Add{Title: "Ignored", Source: &deskwork.Source{System: "github", ExternalID: "acme/shop#1", Title: "New"}})
	test.do(&deskwork.Close{Ref: ref, Outcome: deskwork.OutcomeCompleted, Result: "It works."})
	test.claimOpenAgain(ref)

	want := []string{
		`{"fields":["checks","source","summary","title"]}`,
		`{"fields":["title"]}`,
		`{"fields":["notes"]}`,
		`{"checkId":"c-1","evidence":"Saw it."}`,
		`{"blockId":"b-1","item":"` + other + `","note":"Two first","reason":"DEPENDENCY"}`,
		`{"after":"` + other + `"}`,
		`{"fields":["source"]}`,
		`{"outcome":"COMPLETED","result":"It works."}`,
		`{}`,
	}

	outgoing := test.unsent()

	var got []string
	for i := range outgoing.Lines {
		got = append(got, string(outgoing.Lines[i].Arguments))
	}

	if !slices.Equal(got, want) {
		t.Errorf("the arguments are\n%s\nnot\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	if early := string(test.get(ref).History[1].Arguments); !strings.Contains(early, notes) {
		t.Errorf("the log here lost the text: %s", early)
	}
}

// claimOpenAgain reopens an item and claims, so that all its lines are to be sent.
func (c *copyTest) claimOpenAgain(ref string) {
	c.Helper()
	c.do(&deskwork.Reopen{Ref: ref})
	c.claim()
}

func TestImportIsNeverSent(t *testing.T) {
	t.Parallel()

	test := newCopyTest(t)
	mine := test.do(&deskwork.Add{Title: "Mine"}).Ref

	blocked := theirs("1", "w-aaaa", "Blocked", 4)
	blocked.Blocks = []deskwork.Block{
		{ID: "b-1", Reason: deskwork.BlockDependency, Note: "The next one", Item: "w-bbbb", Since: midday},
		{ID: "b-2", Reason: deskwork.BlockDependency, Note: "Not here", Item: "w-zzzz", Since: midday},
	}

	test.claim(blocked, theirs("2", "w-bbbb", "Next", 1), *closedThere(new(theirs("3", "w-cccc", "Over", 1)), 2, midday))
	test.sends(mine+" add", mine)

	record := test.get("w-aaaa")
	if got := record.Item; got.Generation != 4 || got.AddedBy.Name != "other" || got.Blocks[0].Item != "w-bbbb" ||
		got.Blocks[1].Item != "" || got.Blocks[1].Reason != deskwork.BlockExternal {
		t.Errorf("the imported item is %+v", got)
	}

	if history := record.History; len(history) != 1 || history[0].Action != "import" || history[0].Actor.Role != deskwork.RoleHost {
		t.Errorf("its history is %+v", history)
	}

	if test.get("w-cccc").Item.IsOpen() {
		t.Error("work that Musher closed came in open")
	}

	// The agent's own change of it is sent, and Musher's version of it is not.
	test.do(&deskwork.Take{Ref: "w-aaaa"})
	test.sends(mine+" add, w-aaaa take", mine+" w-aaaa")

	// Musher's own name is no session's.
	musher := deskwork.Caller{Name: "Musher", Role: deskwork.RoleHost}
	if _, err := test.service.Apply(t.Context(), copied, musher, &deskwork.Add{Title: "x"}); deskwork.CodeOf(err) != deskwork.CodeInvalid {
		t.Errorf("a session may be Musher: %v", err)
	}
}

func TestClosedOnMusherIsFrozenUntilReopened(t *testing.T) {
	t.Parallel()

	test := newCopyTest(t)
	item := test.do(&deskwork.Add{Title: "One"})
	ref := item.Ref

	test.claim()
	test.accept()

	title := "Edited while away"
	test.do(&deskwork.Describe{Ref: ref, Generation: &item.Generation, Title: &title})

	closed := closedThere(item, 150, test.now)
	closed.Result = "Closed with the desk."
	test.settle(&deskwork.Answer{Applied: last(test.unsent()), Results: []deskwork.ItemAnswer{
		{ItemID: item.ID, Refused: deskwork.ReasonClosed, Current: closed},
	}})

	record := test.get(ref)
	if record.Item.IsOpen() || record.Item.Title != "One" || record.Item.Result != closed.Result {
		t.Errorf("the item is %+v", record.Item)
	}

	if mark := record.NotApplied; mark == nil || mark.Reason != deskwork.ReasonClosed || mark.Musher.Result != closed.Result {
		t.Errorf("its mark is %+v", mark)
	}

	test.sends("", "")
	test.refused(deskwork.CodeWrongPhase, &deskwork.Describe{Ref: ref, Standing: &title})

	test.do(&deskwork.Reopen{Ref: ref})
	test.sends(ref+" reopen", ref)

	if got := test.unsent().Items[0].Reopens; got != 150 {
		t.Errorf("it reopens generation %d", got)
	}

	// The record of how it had ended outlives the reopening.
	history := test.get(ref).History

	var kept struct {
		Reason deskwork.Reason
		Item   deskwork.Item
	}
	if err := json.Unmarshal(history[len(history)-2].Arguments, &kept); err != nil {
		t.Fatal(err)
	}

	if kept.Reason != deskwork.ReasonClosed || kept.Item.Result != closed.Result || !kept.Item.ClosedAt.Equal(*closed.ClosedAt) {
		t.Errorf("the record keeps %+v", kept)
	}

	test.accept()

	if test.get(ref).NotApplied != nil {
		t.Error("the mark outlived a change that was applied")
	}
}

func TestMusherChangeMeetsOneThatWasNotSent(t *testing.T) {
	t.Parallel()

	test := newCopyTest(t)
	open := test.do(&deskwork.Add{Title: "Stays open"})
	done := test.do(&deskwork.Add{Title: "Is closed there"})
	quiet := test.do(&deskwork.Add{Title: "Nobody touched it"})
	test.claim()
	test.accept()

	standing := "Going on"
	test.do(&deskwork.Describe{Ref: open.Ref, Standing: &standing}, &deskwork.Describe{Ref: done.Ref, Standing: &standing})

	changedOpen, changedQuiet := *open, *quiet
	changedOpen.Title, changedOpen.Generation = "Musher's", 150
	changedQuiet.Title, changedQuiet.Generation = "Musher's", 150

	changes := []deskwork.Item{changedOpen, *closedThere(done, 150, test.now), changedQuiet}
	answer := &deskwork.Answer{Applied: test.unsent().Copy.Applied, Changes: changes}
	test.settle(answer)

	if item := test.get(open.Ref).Item; item.Title != "Stays open" || item.Standing != standing {
		t.Errorf("Musher's version replaced the agent's: %+v", item)
	}

	if record := test.get(done.Ref); record.Item.IsOpen() || record.NotApplied == nil || record.NotApplied.Reason != deskwork.ReasonClosed {
		t.Errorf("the closed item is %+v with mark %+v", record.Item, record.NotApplied)
	}

	if item := test.get(quiet.Ref).Item; item.Title != "Musher's" {
		t.Errorf("the quiet item is %+v", item)
	}

	test.sends(open.Ref+" describe", open.Ref)

	// Told again, it changes nothing that an agent did since.
	test.do(&deskwork.Reopen{Ref: done.Ref})

	title, generation := "Edited", test.get(quiet.Ref).Item.Generation
	test.do(&deskwork.Describe{Ref: quiet.Ref, Generation: &generation, Title: &title})
	test.settle(answer)

	if !test.get(done.Ref).Item.IsOpen() || test.get(quiet.Ref).Item.Title != title {
		t.Error("an old change of Musher's was taken in twice")
	}
}

func TestClosedOutsideOurOrder(t *testing.T) {
	t.Parallel()

	test := newCopyTest(t)
	first := test.do(&deskwork.Add{Title: "First"}).Ref
	test.do(&deskwork.Close{Ref: first, Outcome: deskwork.OutcomeNotPlanned})

	between := test.now.Add(500 * time.Millisecond)

	second := test.do(&deskwork.Add{Title: "Second"}).Ref
	test.do(&deskwork.Close{Ref: second, Outcome: deskwork.OutcomeNotPlanned})
	test.claim(*closedThere(new(theirs("1", "w-aaaa", "Between", 1)), 2, between))

	list, err := test.service.List(t.Context(), copied, 0)
	if err != nil {
		t.Fatal(err)
	}

	if got := []string{list.Items[0].Ref, list.Items[1].Ref, list.Items[2].Ref}; !slices.Equal(got, []string{second, "w-aaaa", first}) {
		t.Errorf("the closed items are %v", got)
	}
}

func TestNamesThatDifferFromMushers(t *testing.T) {
	t.Parallel()

	test := newCopyTest(t)
	source := &deskwork.Source{System: "github", ExternalID: "acme/shop#1"}
	same := test.do(&deskwork.Add{Ref: "w-same", Title: "Agent's", Source: source})
	other := test.do(&deskwork.Add{Ref: "w-aaaa", Title: "Another item with a ref of Musher's"})
	test.do(&deskwork.AddBlock{Ref: other.Ref, BlockID: "b-1", Reason: deskwork.BlockDependency, Note: "First", Item: same.Ref})
	test.do(&deskwork.Move{Ref: other.Ref, Before: same.Ref})

	// The source is one item on both sides, and w-aaaa is two different ones.
	item := theirs("1", "w-aaaa", "Musher's", 7)
	item.Source = source
	third := theirs("2", "w-cccc", "Waits", 1)
	third.Blocks = []deskwork.Block{{ID: "b-1", Reason: deskwork.BlockDependency, Note: "First", Item: "w-aaaa", Since: midday}}

	test.claim(item, third)

	if got := test.get(same.Ref).Item; got.ID != same.ID || got.Title != "Agent's" {
		t.Errorf("the agent's item is %+v", got)
	}

	if got := test.get("w-cccc").Item.Blocks[0].Item; got != same.Ref {
		t.Errorf("Musher's block names %s here, not %s", got, same.Ref)
	}

	outgoing := test.unsent()
	if len(outgoing.Items) != 2 || len(outgoing.Lines) != 4 {
		t.Fatalf("%d items and %d lines", len(outgoing.Items), len(outgoing.Lines))
	}

	sentSame, sentOther := outgoing.Items[0].Item, outgoing.Items[1].Item
	if sentSame.ID != item.ID || sentSame.Ref != "w-aaaa" || sentSame.Title != "Agent's" {
		t.Errorf("the shared item is sent as %+v", sentSame)
	}

	if sentOther.ID != other.ID || sentOther.Ref == "w-aaaa" || sentOther.Blocks[0].Item != "w-aaaa" {
		t.Errorf("the other item is sent as %+v", sentOther)
	}

	if moved := outgoing.Lines[3]; moved.ItemID != other.ID || moved.Ref != sentOther.Ref || string(moved.Arguments) != `{"before":"w-aaaa"}` {
		t.Errorf("the move is sent as %+v, %s", moved, moved.Arguments)
	}

	if !slices.Equal(outgoing.Order, []string{other.ID, item.ID, third.ID}) {
		t.Errorf("the order is %v", outgoing.Order)
	}

	// An answer names items as they were sent.
	test.accept()
	test.sends("", "")

	// A ref that was taken on Musher without anybody here knowing.
	fresh := test.do(&deskwork.Add{Ref: "w-dddd", Title: "Fresh"})
	test.settle(&deskwork.Answer{Applied: last(test.unsent()), Results: []deskwork.ItemAnswer{
		{ItemID: fresh.ID, ID: fresh.ID, Ref: "w-eeee", Generation: 1},
	}})

	if test.do(&deskwork.Take{Ref: "w-dddd"}).ID != fresh.ID || test.get("w-dddd").NotApplied != nil {
		t.Error("the item lost its ref here, or is marked")
	}

	if sent := test.unsent().Items[0].Item; sent.Ref != "w-eeee" || sent.ID != fresh.ID {
		t.Errorf("it is sent as %s", sent.Ref)
	}
}

func TestMusherItemGetsAnotherRefHere(t *testing.T) {
	t.Parallel()

	test := newCopyTest(t)
	mine := test.do(&deskwork.Add{Ref: "w-aaaa", Title: "Mine"})
	item := theirs("1", "w-aaaa", "Musher's", 1)
	test.claim(item)

	list, err := test.service.List(t.Context(), copied, 0)
	if err != nil {
		t.Fatal(err)
	}

	if len(list.Items) != 2 || list.Items[0].ID != mine.ID || list.Items[1].ID != item.ID || list.Items[1].Ref == "w-aaaa" {
		t.Fatalf("the list is %+v", list.Items)
	}

	test.do(&deskwork.Take{Ref: list.Items[1].Ref})

	outgoing := test.unsent()
	if got := outgoing.Items[1].Item; got.Ref != "w-aaaa" || outgoing.Items[0].Item.Ref == "w-aaaa" {
		t.Errorf("they are sent as %s and %s", outgoing.Items[0].Item.Ref, got.Ref)
	}
}

func TestHeldBySomebodyElseIsMarkedAndStays(t *testing.T) {
	t.Parallel()

	test := newCopyTest(t)
	item := test.do(&deskwork.Add{Title: "One"})

	test.claim()

	held := *item
	held.Phase, held.Holder, held.StartedAt, held.Generation = deskwork.PhaseInProgress, &deskwork.Party{Name: "dagger"}, new(midday), 5

	mark := last(test.unsent())
	test.settle(&deskwork.Answer{Applied: mark, Results: []deskwork.ItemAnswer{
		{ItemID: item.ID, Refused: deskwork.ReasonHeldByAnother, Current: &held},
	}})

	record := test.get(item.Ref)
	if record.Item.Phase != deskwork.PhaseBacklog || record.NotApplied == nil || record.NotApplied.Musher.Holder.Name != "dagger" {
		t.Errorf("the item is %+v with mark %+v", record.Item, record.NotApplied)
	}

	// The same answer that applied it in the end says nothing about later changes.
	test.settle(&deskwork.Answer{Applied: mark, Results: []deskwork.ItemAnswer{
		{ItemID: item.ID, ID: item.ID, Ref: item.Ref, Generation: 6},
	}})

	if test.get(item.Ref).NotApplied == nil {
		t.Error("the mark went without a later change")
	}
}

func TestChangedThereKeepsTheAgentsEdit(t *testing.T) {
	t.Parallel()

	test := newCopyTest(t)
	item := test.do(&deskwork.Add{Title: "One"})

	test.claim()
	test.accept()

	standing := "The agent's"
	test.do(&deskwork.Describe{Ref: item.Ref, Standing: &standing})

	// Musher names its version in the result, and again as a change of its own.
	changed := *item
	changed.Title, changed.Generation = "Musher's", 150
	test.settle(&deskwork.Answer{
		Applied: last(test.unsent()), Changes: []deskwork.Item{changed},
		Results: []deskwork.ItemAnswer{{ItemID: item.ID, Refused: deskwork.ReasonChangedThere, Current: &changed}},
	})
	test.sends("", "")

	// It changes there again, before the agent did anything here.
	changed.Title, changed.Generation = "Musher's second", 151
	test.settle(&deskwork.Answer{Applied: test.unsent().Copy.Applied, Changes: []deskwork.Item{changed}})

	record := test.get(item.Ref)
	if record.Item.Title != "One" || record.Item.Standing != standing {
		t.Errorf("the agent's edit is gone: %+v", record.Item)
	}

	if mark := record.NotApplied; mark == nil || mark.Reason != deskwork.ReasonChangedThere || mark.Musher.Title != changed.Title {
		t.Errorf("its mark is %+v", mark)
	}

	test.do(&deskwork.Take{Ref: item.Ref})

	if outgoing := test.unsent(); len(outgoing.Items) != 1 || outgoing.Items[0].Item.Standing != standing {
		t.Errorf("the edit does not go with the next change: %+v", outgoing.Items)
	}

	test.accept()

	if test.get(item.Ref).NotApplied != nil {
		t.Error("the mark outlived a change that was applied")
	}
}

// TestReopeningIsNamedAfterItsLineWasSent has a send that was cut between the
// line of a reopening and the item.
func TestReopeningIsNamedAfterItsLineWasSent(t *testing.T) {
	t.Parallel()

	test := newCopyTest(t)
	item := test.do(&deskwork.Add{Title: "One"})

	test.claim()
	test.do(&deskwork.Close{Ref: item.Ref, Outcome: deskwork.OutcomeNotPlanned})

	// The agent reopens it while the answer to the closing is on its way.
	sent := last(test.unsent())
	test.do(&deskwork.Reopen{Ref: item.Ref})
	test.settle(&deskwork.Answer{Applied: sent, Results: []deskwork.ItemAnswer{
		{ItemID: item.ID, ID: item.ID, Ref: item.Ref, Generation: 9},
	}})

	reopening := last(test.unsent())

	test.do(&deskwork.Close{Ref: item.Ref, Outcome: deskwork.OutcomeHandedOff})
	test.settle(&deskwork.Answer{Applied: reopening})
	test.sends(item.Ref+" close", item.Ref)

	if got := test.unsent().Items[0].Reopens; got != 9 {
		t.Errorf("it reopens generation %d, not 9", got)
	}

	test.accept()
	test.do(&deskwork.Reopen{Ref: item.Ref})
	test.accept()
	test.do(&deskwork.Take{Ref: item.Ref})

	if got := test.unsent().Items[0].Reopens; got != 0 {
		t.Errorf("an open item reopens generation %d", got)
	}
}

// TestClosedHereAndOpenOnMusher closes work on Musher that was closed here before the
// first claim, whichever way it is found to be the same.
func TestClosedHereAndOpenOnMusher(t *testing.T) {
	t.Parallel()

	source := &deskwork.Source{System: "github", ExternalID: "acme/shop#1"}

	for name, change := range map[string]func(open, mine *deskwork.Item){
		"by source": func(open, _ *deskwork.Item) { open.Source = source },
		"by id":     func(open, mine *deskwork.Item) { open.ID, open.Ref = mine.ID, mine.Ref },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			test := newCopyTest(t)
			item := test.do(&deskwork.Add{Title: "Ours", Source: source, Checks: []deskwork.NewCheck{{ID: "c-1", Sentence: "It holds"}}})
			test.do(&deskwork.MeetCheck{Ref: item.Ref, CheckID: "c-1", Evidence: "Seen"})
			test.do(&deskwork.Close{Ref: item.Ref, Outcome: deskwork.OutcomeCompleted, Result: "Done here."})

			other := test.do(&deskwork.Add{Title: "Not on Musher"})
			test.do(&deskwork.Close{Ref: other.Ref, Outcome: deskwork.OutcomeNotPlanned})

			open := theirs("1", "w-aaaa", "Musher's", 3)
			change(&open, item)
			test.claim(open)

			if got := test.get(item.Ref).Item; got.IsOpen() || got.Title != "Ours" || got.Result != "Done here." {
				t.Errorf("the item is %+v", got)
			}

			test.sends(open.Ref+" add, "+open.Ref+" meet-check, "+open.Ref+" close", open.Ref)

			outgoing := test.unsent()
			if sent := &outgoing.Items[0]; sent.Item.ID != open.ID || sent.Reopens != 0 || sent.Item.Result != "Done here." {
				t.Errorf("sent %+v", sent)
			}

			for index, said := range map[int]string{1: "Seen", 2: "Done here."} {
				if line := string(outgoing.Lines[index].Arguments); !strings.Contains(line, said) {
					t.Errorf("line %d does not say %q: %s", index, said, line)
				}
			}

			// Somebody else can have it in progress there. It stays closed here, and says so.
			held := open
			held.Phase, held.Holder, held.StartedAt = deskwork.PhaseInProgress, &deskwork.Party{Name: "other"}, &midday
			test.settle(&deskwork.Answer{Applied: last(outgoing), Results: []deskwork.ItemAnswer{
				{ItemID: open.ID, Refused: deskwork.ReasonHeldByAnother, Current: &held},
			}})

			if got := test.get(item.Ref); got.Item.IsOpen() || got.NotApplied == nil || got.NotApplied.Reason != deskwork.ReasonHeldByAnother {
				t.Errorf("the item is %+v, not applied: %+v", got.Item, got.NotApplied)
			}

			test.sends("", "")

			// A later claim brings the same version, which opens nothing here.
			test.settle(&deskwork.Answer{Writer: 2, Applied: last(outgoing), Changes: []deskwork.Item{held}})

			if test.get(item.Ref).Item.IsOpen() {
				t.Error("a later claim opened the item here")
			}
		})
	}
}

func TestSettleRefusesWhatItCannotKeep(t *testing.T) {
	t.Parallel()

	test := newCopyTest(t)
	settle := func(answer *deskwork.Answer) deskwork.Code {
		answer.Writer = 1

		return deskwork.CodeOf(test.service.Settle(t.Context(), copied, answer))
	}

	if code := settle(&deskwork.Answer{}); code != deskwork.CodeConflict {
		t.Errorf("a list that is not connected: %s", code)
	}

	test.claim()

	nobody := theirs("1", "w-aaaa", "In progress for nobody", 1)
	nobody.Phase = deskwork.PhaseInProgress

	if code := settle(&deskwork.Answer{Changes: []deskwork.Item{nobody}}); code != deskwork.CodeInvalid {
		t.Errorf("an item in progress without a holder: %s", code)
	}

	unknown := deskwork.ItemAnswer{ItemID: nobody.ID, ID: nobody.ID, Ref: nobody.Ref, Generation: 1}
	if code := settle(&deskwork.Answer{Results: []deskwork.ItemAnswer{unknown}}); code != deskwork.CodeInvalid {
		t.Errorf("an answer about an unknown item: %s", code)
	}
}
