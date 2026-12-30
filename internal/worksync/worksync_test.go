package worksync_test

import (
	"context"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/deskwork"
	"github.com/musher-dev/musher-cli/internal/deskwork/sqlitestore"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/platform"
	"github.com/musher-dev/musher-cli/internal/testutil/desktest"
	"github.com/musher-dev/musher-cli/internal/worksync"
)

var keeper = deskwork.Caller{Name: desktest.Handle, Role: deskwork.RoleCoordinator}

// machine has a worklist, and an agent who works on it and syncs it.
type machine struct {
	*testing.T

	musher *desktest.Platform
	list   *deskwork.Service
	agent  string
	// said are the lines the sync said, and told what it asked consent for.
	said, told []string
	takeOver   int
	// alone says that nobody can answer.
	alone bool
	sync  *worksync.Syncer
}

func newMachine(t *testing.T, musher *desktest.Platform) *machine {
	t.Helper()

	store, err := sqlitestore.Open(t.Context(), filepath.Join(t.TempDir(), "worklists.db"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = store.Close() })

	return &machine{T: t, musher: musher, list: deskwork.New(store, deskwork.Mint{}), agent: desktest.Agent}
}

// desk is platform.DeskCopy as the command gives it to a sync.
type desk struct{ *platform.DeskCopy }

func (d desk) Place(context.Context) (worksync.Place, error) {
	place := worksync.Place{Handle: d.Handle}
	place.API, place.Organization, place.Desk = desktest.URL, d.OrganizationID, d.DeskID

	return place, nil
}

// start makes a sync, as a new process does.
func (m *machine) start() *worksync.Syncer {
	m.Helper()

	copied, err := platform.New(m.musher.Client(m.agent), platform.Scope{}).DeskCopy(m.Context(), desktest.Handle)
	if err != nil {
		m.Fatal(err)
	}

	m.sync = worksync.New(m.list, desk{copied}, worksync.Options{
		TakeOver: m.takeOver, MayAsk: !m.alone,
		Consent: func(told string) error {
			m.told = append(m.told, told)
			if m.alone {
				return clierrors.New(clierrors.ExitConfirmation, "nobody to ask")
			}

			return nil
		},
		Say: func(line string) { m.said = append(m.said, line) },
	})

	return m.sync
}

func (m *machine) once() *worksync.Outcome {
	m.Helper()

	if m.sync == nil {
		m.start()
	}

	outcome, err := m.sync.Once(m.Context())
	if err != nil {
		m.Fatal(err)
	}

	return outcome
}

// fails syncs once, and wants it to end with an exit code and to say some texts.
func (m *machine) fails(code int, texts ...string) {
	m.Helper()

	if m.sync == nil {
		m.start()
	}

	_, err := m.sync.Once(m.Context())

	var failure *clierrors.CLIError
	if !clierrors.As(err, &failure) || failure.Code != code {
		m.Fatalf("it ended with %v, want exit code %d", err, code)
	}

	for _, text := range texts {
		if said := failure.Message + "\n" + failure.Hint; !strings.Contains(said, text) {
			m.Errorf("it said %q, without %q", said, text)
		}
	}
}

func (m *machine) do(actions ...deskwork.Action) *deskwork.Item {
	m.Helper()

	result, err := m.list.Apply(m.Context(), desktest.Handle, keeper, actions...)
	if err != nil {
		m.Fatal(err)
	}

	return result.Item
}

func (m *machine) add(title string) *deskwork.Item {
	m.Helper()

	return m.do(&deskwork.Add{Title: title})
}

func (m *machine) get(ref string) *deskwork.Record {
	m.Helper()

	record, err := m.list.Get(m.Context(), desktest.Handle, ref)
	if err != nil {
		m.Fatal(err)
	}

	return record
}

func (m *machine) unsent() int {
	m.Helper()

	state, err := m.list.CopyState(m.Context(), desktest.Handle)
	if err != nil {
		m.Fatal(err)
	}

	return state.Unsent
}

func (m *machine) wantSaid(text string) {
	m.Helper()

	if said := strings.Join(m.said, "\n"); !strings.Contains(said, text) {
		m.Errorf("it said %q, without %q", said, text)
	}
}

func (m *machine) wantOpen(titles ...string) {
	m.Helper()

	if got := m.musher.Open(); !slices.Equal(got, titles) {
		m.Errorf("Musher has %q open, want %q", got, titles)
	}
}

func closing(ref string) *deskwork.Close {
	return &deskwork.Close{Ref: ref, Outcome: deskwork.OutcomeCompleted, Result: "Done"}
}

func TestFirstClaimSendsWhatIsOpen(t *testing.T) {
	t.Parallel()

	musher := desktest.New(t)
	musher.Put(desktest.Other, desktest.Object{"id": "0195f2a0-0000-7000-8000-000000000001", "title": "Theirs", "phase": "IN_PROGRESS"})

	here := newMachine(t, musher)
	first := here.add("First")
	here.add("Second")
	here.do(closing(here.add("Closed before").Ref))
	here.do(&deskwork.Move{Ref: first.Ref, To: deskwork.PositionBottom})

	outcome := here.once()

	here.wantOpen("Second", "First", "Theirs")

	if outcome.Items != 2 || outcome.Lines != 3 || outcome.TakenIn != 1 || outcome.Refused != 0 {
		t.Errorf("the outcome is %+v", outcome)
	}

	if told := here.told[0]; !strings.Contains(told, "2 open items") || !strings.Contains(told, "Not sent: 1 item closed here") ||
		!strings.Contains(told, "nobody can change the worklist on Musher directly") ||
		!strings.Contains(told, "When Musher has agreed, and not before, the file") || !strings.Contains(told, "cannot be undone") {
		t.Errorf("it told %q", told)
	}

	// Somebody else's item is here, and never under a name of this agent's.
	if theirs := here.get("w-aaaa").Item; theirs.Holder == nil || theirs.Holder.Name != "agent "+desktest.Other {
		t.Errorf("the item somebody else has is held by %+v", theirs.Holder)
	}

	here.wantSaid("stay theirs: w-aaaa")

	// Nothing more to send, and the order is not sent for nothing.
	if outcome = here.once(); outcome.Lines != 0 || here.unsent() != 0 {
		t.Errorf("the second time it sent %+v, and %d lines are left", outcome, here.unsent())
	}

	if sends := musher.Sends(); sends[len(sends)-1]["order"] != nil {
		t.Error("the order was sent without a change")
	}
}

// TestClaimClosesWhatWasClosedHere is an item that was closed here before the first
// claim and that Musher still has open.
func TestClaimClosesWhatWasClosedHere(t *testing.T) {
	t.Parallel()

	source := &deskwork.Source{System: "github", ExternalID: "acme/shop#1"}
	wire := desktest.Object{"system": "github", "externalId": "acme/shop#1", "readAt": "2026-12-01T00:00:00Z"}
	another := "0195f2a0-0000-7000-8000-000000000001"

	for name, test := range map[string]struct {
		there    func(mine *deskwork.Item) desktest.Object
		holder   string
		isLost   bool
		isClosed bool
	}{
		"by source": {there: func(*deskwork.Item) desktest.Object {
			return desktest.Object{"id": another, "source": wire}
		}, holder: desktest.Agent, isClosed: true},
		"by id": {there: func(mine *deskwork.Item) desktest.Object {
			return desktest.Object{"id": mine.ID}
		}, holder: desktest.Agent, isClosed: true},
		"after a lost answer": {there: func(*deskwork.Item) desktest.Object {
			return desktest.Object{"id": another, "source": wire}
		}, holder: desktest.Agent, isLost: true, isClosed: true},
		"held by another": {there: func(*deskwork.Item) desktest.Object {
			return desktest.Object{"id": another, "source": wire, "phase": "IN_PROGRESS"}
		}, holder: desktest.Other},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			musher := desktest.New(t)
			here := newMachine(t, musher)
			item := here.do(&deskwork.Add{Title: "Ours", Source: source, Checks: []deskwork.NewCheck{{ID: "c-1", Sentence: "It holds"}}})
			here.do(&deskwork.MeetCheck{Ref: item.Ref, CheckID: "c-1", Evidence: "Seen"})
			here.do(closing(item.Ref))
			here.do(closing(here.add("Only here").Ref))
			musher.Put(test.holder, test.there(item))

			if test.isLost {
				musher.SetFault(func(operation string, count int) desktest.Fault {
					return desktest.Fault{IsLost: operation == desktest.Sync && count == 1}
				})

				here.start()

				if _, err := here.sync.Once(t.Context()); err == nil {
					t.Fatal("the answer was not lost")
				}
			}

			here.once()

			if told := here.told[0]; !strings.Contains(told, "closes them, unless somebody else has them in progress there: "+item.Ref) ||
				!strings.Contains(told, "Not sent: 1 item closed here") {
				t.Errorf("it told %q", told)
			}

			theirs, mine := musher.Item("w-aaaa"), here.get(item.Ref)

			if mine.Item.IsOpen() || mine.Item.Result != "Done" {
				t.Errorf("the item here is %+v", mine.Item)
			}

			if !test.isClosed {
				if theirs["phase"] != "IN_PROGRESS" || mine.NotApplied == nil || mine.NotApplied.Reason != deskwork.ReasonHeldByAnother {
					t.Errorf("Musher has %v, and the mark is %+v", theirs, mine.NotApplied)
				}

				here.wantSaid(item.Ref + " was not applied: somebody else has it in progress")

				return
			}

			checks, _ := theirs["checks"].([]any)
			if theirs["phase"] != "CLOSED" || theirs["result"] != "Done" || len(checks) != 1 || checks[0].(desktest.Object)["evidence"] != "Seen" {
				t.Errorf("Musher has %v", theirs)
			}

			if got := strings.Join(musher.Lines(), " "); got != "add meet-check close" {
				t.Errorf("Musher has the lines %q", got)
			}

			here.wantOpen()
		})
	}
}

// TestTwoDaysOffline works on while Musher cannot be reached.
func TestTwoDaysOffline(t *testing.T) {
	t.Parallel()

	musher := desktest.New(t)
	here := newMachine(t, musher)
	kept := here.add("Kept")
	gone := here.add("Closed meanwhile")
	here.once()

	musher.SetFault(func(string, int) desktest.Fault { return desktest.Fault{Status: 503} })

	here.do(&deskwork.Take{Ref: kept.Ref})
	here.do(closing(kept.Ref))
	here.do(&deskwork.Reopen{Ref: kept.Ref})
	here.do(&deskwork.Describe{Ref: gone.Ref, Standing: new("Going on")})
	here.add("New")
	here.fails(clierrors.ExitNetwork)

	if here.unsent() != 5 {
		t.Errorf("%d lines are left to send", here.unsent())
	}

	musher.SetFault(nil)
	musher.ChangeItself(gone.Ref, desktest.Object{"phase": "CLOSED", "outcome": "NOT_PLANNED"})

	if outcome := here.once(); outcome.Lines != 5 || outcome.Refused != 1 {
		t.Errorf("the outcome is %+v", outcome)
	}

	here.wantOpen("Kept", "New")
	here.wantSaid(gone.Ref + " was not applied: it is closed on Musher")

	if record := here.get(gone.Ref); record.Item.IsOpen() || record.NotApplied == nil {
		t.Errorf("the item Musher closed is %+v, with the mark %+v", record.Item, record.NotApplied)
	}

	// An agent can put it back, and then it is open on both sides.
	here.do(&deskwork.Reopen{Ref: gone.Ref})
	here.once()
	here.wantOpen("Kept", "New", "Closed meanwhile")

	if here.get(gone.Ref).NotApplied != nil {
		t.Error("the mark stayed after the reopening was applied")
	}
}

// TestLostAnswer learns what became of a send whose answer never came, also when the
// log has grown since or another process asks.
func TestLostAnswer(t *testing.T) {
	t.Parallel()

	for name, meanwhile := range map[string]func(here *machine){
		"the same again":  func(*machine) {},
		"the log grew":    func(here *machine) { here.add("Later") },
		"a new process":   func(here *machine) { here.start() },
		"a new claim":     func(here *machine) { here.musher.End(client.WriterStaffingEnded); here.start() },
		"new and it grew": func(here *machine) { here.add("Later"); here.start() },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			musher := desktest.New(t)
			here := newMachine(t, musher)
			here.once()

			refused := here.add(desktest.Invalid)
			here.add("Good")

			count := musher.Count(desktest.Sync)
			musher.SetFault(func(operation string, now int) desktest.Fault {
				return desktest.Fault{IsLost: operation == desktest.Sync && now == count+1}
			})

			here.fails(clierrors.ExitNetwork)
			meanwhile(here)
			here.once()

			if record := here.get(refused.Ref); record.NotApplied == nil || record.NotApplied.Reason != "INVALID" {
				t.Errorf("nothing says that the item was refused: %+v", record.NotApplied)
			}

			lines := musher.Lines()
			if want := here.unsent(); want != 0 || len(lines) != strings.Count(strings.Join(lines, ""), "add") {
				t.Errorf("%d lines are left, and Musher has %q", want, lines)
			}

			if adds := len(musher.Open()) + 1; len(lines) != adds {
				t.Errorf("Musher has %d lines for %d items", len(lines), adds)
			}
		})
	}
}

// TestRefusedItemStopsNoOther also is not sent again before somebody changes it.
func TestRefusedItemStopsNoOther(t *testing.T) {
	t.Parallel()

	musher := desktest.New(t)
	here := newMachine(t, musher)
	refused := here.add(desktest.Invalid)
	here.add("Good")

	if outcome := here.once(); outcome.Refused != 1 {
		t.Errorf("the outcome is %+v", outcome)
	}

	here.wantOpen("Good")
	here.wantSaid(refused.Ref + " was not applied: Musher said INVALID")

	sends := len(musher.Sends())

	here.once()

	if later := musher.Sends()[sends:]; len(later) != 1 || later[0]["workItems"] != nil {
		t.Errorf("without a change it sent %v", later)
	}

	here.do(&deskwork.Describe{Ref: refused.Ref, Title: new("Right"), Generation: &refused.Generation})
	here.once()
	here.wantOpen("Right", "Good")
}

// TestNamesThatDiffer: the same source and the same ref on both sides.
func TestNamesThatDiffer(t *testing.T) {
	t.Parallel()

	musher := desktest.New(t)
	here := newMachine(t, musher)
	ours := here.add("Ours")
	here.once()
	musher.End(client.WriterReleased)

	other := here.add("Same name")
	musher.Put(desktest.Agent, desktest.Object{
		"id": "0195f2a0-0000-7000-8000-000000000001", "title": "Written there", "ref": other.Ref,
	})
	musher.ChangeItself(ours.Ref, desktest.Object{"title": "Changed there"})

	here.start()
	here.once()

	if got := here.get(ours.Ref).Item.Title; got != "Changed there" {
		t.Errorf("the change made on Musher while nobody kept the list is here as %q", got)
	}

	here.wantOpen("Changed there", "Same name", "Written there")

	// Both go on under their own names.
	here.do(&deskwork.Describe{Ref: other.Ref, Title: new("Same name, changed"), Generation: &other.Generation})
	here.once()
	here.wantOpen("Changed there", "Same name, changed", "Written there")
}

func TestLimitsOfOneSend(t *testing.T) {
	t.Parallel()

	t.Run("lines and items", func(t *testing.T) {
		t.Parallel()

		musher := desktest.New(t)
		here := newMachine(t, musher)

		var titles []string

		for i := range 205 {
			titles = append(titles, "Item "+strconv.Itoa(i))
			item := here.add(titles[i])

			if i < 100 {
				here.do(&deskwork.Describe{Ref: item.Ref, Standing: new("a")})
				here.do(&deskwork.Describe{Ref: item.Ref, Standing: new("b")})
			}
		}

		if outcome := here.once(); outcome.Lines != 405 || outcome.Items != 205 || outcome.Refused != 0 {
			t.Errorf("the outcome is %+v", outcome)
		}

		here.wantOpen(titles...)

		for i, send := range musher.Sends() {
			if order := send["order"]; (order != nil) != (i == len(musher.Sends())-1) {
				t.Errorf("send %d of %d has the order %v", i+1, len(musher.Sends()), order != nil)
			}
		}
	})

	t.Run("bytes", func(t *testing.T) {
		t.Parallel()

		musher := desktest.New(t)
		here := newMachine(t, musher)

		// Each about 81 kB, and less than half of it if < were not escaped.
		for i := range 30 {
			here.do(&deskwork.Add{Title: "Item " + strconv.Itoa(i), Notes: strings.Repeat("\U0001F469", 19000)})
		}

		here.once()

		if open := musher.Open(); len(open) != 30 || len(musher.Sends()) < 3 {
			t.Errorf("Musher has %d items from %d sends", len(open), len(musher.Sends()))
		}
	})
}

// TestChangesInPages follows hasMoreChanges, in a claim and in a send.
func TestChangesInPages(t *testing.T) {
	t.Parallel()

	musher := desktest.New(t)
	musher.PageSize = 2
	here := newMachine(t, musher)

	var refs []string
	for i := range 5 {
		refs = append(refs, here.add("Item "+strconv.Itoa(i)).Ref)
	}

	here.once()

	for _, ref := range refs {
		musher.ChangeItself(ref, desktest.Object{"phase": "CLOSED", "outcome": "NOT_PLANNED"})
	}

	if outcome := here.once(); outcome.TakenIn != 5 {
		t.Errorf("the outcome is %+v", outcome)
	}

	for _, ref := range refs {
		if here.get(ref).Item.IsOpen() {
			t.Errorf("%s is still open here", ref)
		}
	}

	// A machine that starts anew gets them with the claim.
	next := newMachine(t, musher)
	next.takeOver = 1
	next.once()

	if next.get(refs[4]).Item.IsOpen() {
		t.Error("the last change was not read")
	}
}

func TestWriterEnded(t *testing.T) {
	t.Parallel()

	for because, says := range map[string][]string{
		client.WriterStaffingEnded: {"Your staffing of support has ended", "musher desk staff support", "1 change that Musher was not sent"},
		client.WriterDeskClosed:    {"The desk support was closed", "musher desk work list --desk support"},
		client.WriterReleased:      {"was released", "musher desk work sync --desk support --yes"},
	} {
		t.Run(because, func(t *testing.T) {
			t.Parallel()

			musher := desktest.New(t)
			here := newMachine(t, musher)
			here.once()
			musher.End(because)
			here.add("Not sent")

			// While it runs, and when it is started again with nobody to ask.
			here.fails(clierrors.ExitSuperseded, says...)
			here.alone = true
			here.start()
			here.fails(clierrors.ExitSuperseded, says...)

			if here.unsent() != 1 {
				t.Errorf("%d lines are left to send", here.unsent())
			}

			// Whoever agrees claims it again, and nothing is lost.
			here.alone = false
			here.start()
			here.once()
			here.wantOpen("Not sent")
		})
	}
}

// TestAnotherWriter refuses, is taken over from, and comes back.
func TestAnotherWriter(t *testing.T) {
	t.Parallel()

	musher := desktest.New(t)
	lost := newMachine(t, musher)
	shared := lost.add("Shared")
	lost.once()
	lost.add("Never sent")

	// The agent has a new machine. It may not take over by itself.
	next := newMachine(t, musher)
	next.fails(clierrors.ExitConflict, "kept by agent "+desktest.Agent+", writer 1", "--desk support --take-over 1'")

	if state, err := next.list.CopyState(t.Context(), desktest.Handle); err != nil || state.Copy != nil {
		t.Errorf("the refusal connected the list: %+v, %v", state, err)
	}

	next.takeOver = 7
	next.start()
	next.fails(clierrors.ExitConflict, "--take-over 1'")

	next.takeOver = 1
	next.start()
	next.once()

	if told := next.told[0]; !strings.Contains(told, "takes nothing more from agent "+desktest.Agent+", writer 1") {
		t.Errorf("it told %q", told)
	}

	next.do(closing(shared.Ref))
	next.once()

	// The first machine was not lost after all.
	lost.fails(clierrors.ExitSuperseded, "Another list has taken over", "writer 2", "--take-over 2'", "1 change")
	lost.start()
	lost.fails(clierrors.ExitSuperseded, "writer 2")

	lost.do(&deskwork.Describe{Ref: shared.Ref, Standing: new("Still at it")})
	lost.takeOver = 2
	lost.start()
	lost.once()

	lost.wantSaid(shared.Ref + " was not applied: it is closed on Musher")

	if lost.get(shared.Ref).Item.IsOpen() {
		t.Error("what the other machine closed is open on the one that came back")
	}

	lost.wantOpen("Never sent")
	next.fails(clierrors.ExitSuperseded, "--take-over 3'")
}

// TestClaimThatWasNotWrittenDown is a process that ended between the claim and the
// list, and a refusal of a claim that somebody else won.
func TestClaimThatWasNotWrittenDown(t *testing.T) {
	t.Parallel()

	musher := desktest.New(t)
	here := newMachine(t, musher)
	here.add("One")

	musher.SetFault(func(operation string, count int) desktest.Fault {
		return desktest.Fault{IsLost: operation == desktest.Claim && count == 1}
	})

	here.fails(clierrors.ExitNetwork)

	here.alone = true
	here.start()
	here.once()
	here.wantOpen("One")

	if here.told = here.told[1:]; len(here.told) != 0 {
		t.Error("it asked again about a claim it had made")
	}

	// Between the look and the claim, somebody else was faster.
	musher = desktest.New(t)
	slow := newMachine(t, musher)
	musher.SetFault(func(operation string, _ int) desktest.Fault {
		if operation != desktest.Claim {
			return desktest.Fault{}
		}

		return desktest.Fault{Before: func() { musher.ClaimAs(desktest.Other) }}
	})

	slow.fails(clierrors.ExitConflict, "agent "+desktest.Other)
}

func TestNobodyToAsk(t *testing.T) {
	t.Parallel()

	here := newMachine(t, desktest.New(t))
	here.alone = true
	here.add("One")
	here.fails(clierrors.ExitConfirmation)

	if here.musher.Count(desktest.Claim) != 0 {
		t.Error("it claimed without being told to")
	}

	if state, err := here.list.CopyState(t.Context(), desktest.Handle); err != nil || state.Copy != nil {
		t.Errorf("it connected the list: %+v, %v", state, err)
	}
}

// TestTwoAtOnce has two syncs of one list take turns in the middle of each other's.
func TestTwoAtOnce(t *testing.T) {
	t.Parallel()

	musher := desktest.New(t)
	here := newMachine(t, musher)
	here.once()

	twin := &machine{T: t, musher: musher, list: here.list, agent: here.agent}
	twin.once()

	here.add("One")

	isIn := false

	musher.SetFault(func(operation string, _ int) desktest.Fault {
		if operation != desktest.Sync || isIn {
			return desktest.Fault{}
		}

		return desktest.Fault{Before: func() {
			isIn = true

			here.add("Two")
			twin.once()
			here.add("Three")
		}}
	})

	here.once()
	here.once()
	here.wantOpen("One", "Two", "Three")

	if got := strings.Join(musher.Lines(), " "); got != "add add add" {
		t.Errorf("Musher has the lines %q", got)
	}
}

// TestCopiedFile is a list whose file was put back from a backup.
func TestCopiedFile(t *testing.T) {
	t.Parallel()

	musher := desktest.New(t)
	here := newMachine(t, musher)
	here.once()

	musher.SetFault(func(operation string, _ int) desktest.Fault {
		if operation != desktest.Sync {
			return desktest.Fault{}
		}

		return desktest.Fault{Before: func() { musher.ForgetLine() }}
	})

	here.add("One")
	here.fails(clierrors.ExitConflict, "the file was copied, or put back from a backup")
}

func TestRunStops(t *testing.T) {
	t.Parallel()

	ctx, stop := context.WithTimeout(t.Context(), 0)
	defer stop()

	here := newMachine(t, desktest.New(t))
	here.start()

	begun := time.Now()

	if err := here.sync.Run(ctx); err != nil || time.Since(begun) > 5*time.Second {
		t.Errorf("Run() = %v after %s", err, time.Since(begun))
	}
}
