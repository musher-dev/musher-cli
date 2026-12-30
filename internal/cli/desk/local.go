package desk

import (
	"context"
	"fmt"
	"time"

	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/deskwork"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/platform"
	"github.com/musher-dev/musher-cli/internal/wording"
	"github.com/musher-dev/musher-cli/internal/worksync"
)

// recentlyClosed is how many closed items of a desk --local lists unless told otherwise.
const recentlyClosed = 10

// listAnswer is a list of work, from wherever it was read.
type listAnswer interface {
	records() *client.Page[platform.WorkRecord]
	// show writes it for a person, or answers false to have it as a table. say then says
	// where it was read.
	show(out *output.Writer) bool
	say(out *output.Writer)
}

// localList is what to list of this machine's work.
type localList struct {
	platform.ListWorkInput

	// onlyRecent leaves out all but the latest closed items of each desk, and no open one.
	onlyRecent bool
}

// newLocalList is what the command line asks for. Closed work that is asked for, by its
// phase or as what comes after a cursor, is listed as long as any list.
func newLocalList(flags *listFlags, page platform.PageInput) *localList {
	list := &localList{PageInput: page, Desk: flags.desk, Phase: flags.phase, Untaken: true}

	if page.Limit > 0 && !flags.set.Changed("limit") && page.Cursor == "" && !platform.IsEnded(flags.phase) {
		list.Limit, list.onlyRecent = 0, true
	}

	return list
}

// closed is how many closed items of a desk the list can need, or 0 for all of them.
func (l *localList) closed() int {
	switch {
	case l.onlyRecent:
		return recentlyClosed
	case l.Cursor != "", platform.IsEnded(l.Phase):
		return 0 // which ones it needs is known only after they are read
	default:
		return l.Limit
	}
}

// localRecord is a record with the rest of what this machine's list has of it. The
// record's own summary is what came of the work, so the item's has another name.
type localRecord struct {
	platform.WorkRecord

	Desk        string                 `json:"desk"`
	ItemSummary string                 `json:"itemSummary,omitempty"`
	Standing    string                 `json:"standing,omitempty"`
	Notes       string                 `json:"notes,omitempty"`
	Links       []client.WorkItemLink  `json:"links"`
	Blocks      []client.WorkItemBlock `json:"blocks"`
	Source      *client.WorkItemSource `json:"source,omitempty"`
	HeldBy      string                 `json:"heldBy,omitempty"`
	Delegate    string                 `json:"delegate,omitempty"`
	AddedAs     string                 `json:"addedAs"`
	AddedByName string                 `json:"addedByName"`
	AddedAt     client.APITime         `json:"addedAt,omitzero"`
	ShapedAt    client.APITime         `json:"shapedAt,omitzero"`
	UpdatedAt   client.APITime         `json:"updatedAt,omitzero"`
	Generation  int                    `json:"generation"`
}

func localRecordOf(desk string, record *platform.WorkRecord, item *worksync.KeptItem) localRecord {
	return localRecord{
		WorkRecord: *record, Desk: desk, ItemSummary: item.Summary, Standing: item.Standing, Notes: item.Notes,
		Links: item.Links, Blocks: item.Blocks, Source: item.Source, HeldBy: item.HeldBy, Delegate: item.Delegate,
		AddedAs: item.AddedAs, AddedByName: item.AddedByName, AddedAt: item.AddedAt, ShapedAt: item.ShapedAt,
		UpdatedAt: item.UpdatedAt, Generation: item.Generation,
	}
}

// localDesk is a worklist of this machine, whatever was listed of it.
type localDesk struct {
	Desk   string `json:"desk"`
	Limit  int    `json:"limit,omitempty"`
	Open   int    `json:"open"`
	Closed int    `json:"closed"`
	// LastSyncedAt and UnsentChanges are absent when the list was never claimed.
	LastSyncedAt  client.APITime `json:"lastSyncedAt,omitzero"`
	UnsentChanges *int           `json:"unsentChanges,omitempty"`
}

// localWork is the answer of `desk work list --local`: that of a list without it, and more.
type localWork struct {
	client.Page[localRecord]

	Worklist   readFrom     `json:"worklist"`
	NotApplied []notApplied `json:"notApplied,omitempty"`
	Worklists  []localDesk  `json:"worklists"`

	asked    *localList
	page     *client.Page[platform.WorkRecord]
	listings []deskwork.Listing
	items    []localItem
	isListed map[string]bool
}

// localItem is an item of a worklist of this machine, as Musher answers one.
type localItem struct {
	worksync.KeptItem

	desk string
}

func (l *localWork) records() *client.Page[platform.WorkRecord] { return l.page }

// withLocal opens this machine's worklists: that of the desk, or all when it is empty.
func withLocal(ctx context.Context, desk string, use func(lists []worksync.Kept) error) error {
	service, closeFile, err := openWorklists(ctx, false)
	if err != nil {
		return err
	}
	defer closeFile()

	var lists []worksync.Kept

	if service != nil {
		if lists, err = worksync.LocalLists(ctx, service); err != nil {
			return err //nolint:wrapcheck // it says what failed
		}
	}

	if desk == "" {
		return use(lists)
	}

	for i := range lists {
		if lists[i].Names(desk) {
			return use(lists[i : i+1])
		}
	}

	return clierrors.New(clierrors.ExitNotFound, "The desk "+wording.OneLine(desk)+" has no worklist on this machine").
		WithHint("See which have one with 'musher desk work list --local'")
}

// localFrom says that this machine was read, and how far Musher's copy is behind if
// there is one.
func localFrom(kept *worksync.Kept) readFrom {
	from := readFrom{Source: fromThisMachine}
	if kept.IsClaimed() {
		from.LastSyncedAt, from.UnsentChanges = client.APITime{Time: kept.SyncedAt}, &kept.Unsent
	}

	return from
}

func (l *localList) read(ctx context.Context) (*localWork, error) {
	work := &localWork{Worklist: readFrom{Source: fromThisMachine}, Worklists: []localDesk{}, asked: l, isListed: map[string]bool{}}
	work.Data = []localRecord{}

	err := withLocal(ctx, l.Desk, func(lists []worksync.Kept) error {
		for i := range lists {
			listing, items, err := lists[i].Read(ctx, l.closed())
			if err != nil {
				return err //nolint:wrapcheck // it says what failed
			}

			work.add(&lists[i], listing, items)
		}

		if len(lists) == 1 {
			work.Worklist = localFrom(&lists[0])
		}

		return work.choose()
	})
	if err != nil {
		return nil, err
	}

	return work, nil
}

func (l *localWork) add(list *worksync.Kept, listing *deskwork.Listing, items []worksync.KeptItem) {
	closed, from := listing.Count(deskwork.PhaseClosed), localFrom(list)

	l.listings = append(l.listings, *listing)
	l.Worklists = append(l.Worklists, localDesk{
		Desk: list.Handle, Limit: listing.Limit, Open: len(items) - closed, Closed: closed + listing.MoreClosed,
		LastSyncedAt: from.LastSyncedAt, UnsentChanges: from.UnsentChanges,
	})

	for i := range items {
		l.items = append(l.items, localItem{KeptItem: items[i], desk: list.Handle})
	}

	// They are named whatever was asked for.
	for i := range listing.NotApplied {
		missed := notAppliedOf(listing.NotApplied[i].NotApplied)
		missed.ID, missed.Ref = listing.NotApplied[i].ID, listing.NotApplied[i].Ref
		l.NotApplied = append(l.NotApplied, *missed)
	}
}

// choose takes what was asked for from the items that were read.
func (l *localWork) choose() (err error) {
	items, known, left := make([]client.WorkItem, len(l.items)), map[string]*localItem{}, 0

	for i := range l.items {
		items[i], known[l.items[i].ID] = l.items[i].WorkItem, &l.items[i]
	}

	for i := range l.listings {
		left += l.listings[i].MoreClosed
	}

	if l.page, err = platform.SelectWork(items, &l.asked.ListWorkInput); err != nil {
		return err //nolint:wrapcheck // it says what to change
	}

	if meta := &l.page.Meta; !meta.HasMore && left > 0 && l.asked.Phase == "" {
		meta.HasMore = true

		// Of several desks, what was left out is not all at the end.
		if !l.asked.onlyRecent || len(l.listings) == 1 {
			meta.NextCursor = l.page.Data[len(l.page.Data)-1].ID
		}
	}

	l.Meta = l.page.Meta

	for i := range l.page.Data {
		record := &l.page.Data[i]
		l.isListed[record.ID] = true
		l.Data = append(l.Data, localRecordOf(known[record.ID].desk, record, &known[record.ID].KeptItem))
	}

	return nil
}

// text is the list as `--watch` draws it.
func (l *localList) text(ctx context.Context) (string, error) {
	work, err := l.read(ctx)
	if err != nil {
		return "", err
	}

	return work.text(), nil
}

func (l *localWork) text() string {
	if len(l.listings) == 0 {
		return noWorklistYet + "\n"
	}

	return worklistsText(l.listings, func(item *deskwork.Item) bool { return l.isListed[item.ID] }, time.Now())
}

func (l *localWork) show(out *output.Writer) bool {
	if len(l.listings) == 0 {
		out.Muted("%s", noWorklistYet)

		return true
	}

	fmt.Fprint(out.Out, l.text())

	if l.asked.onlyRecent && l.page.Meta.HasMore {
		out.Info("Only the %d latest closed items of a desk are shown. See them all with --all", recentlyClosed)
	} else {
		kit.SayMore(out, len(l.page.Data), workThings, l.page.Meta)
	}

	l.say(out)

	return true
}

// say tells a person how far Musher's copies are behind, where there are any.
func (l *localWork) say(out *output.Writer) {
	for i := range l.Worklists {
		if list := &l.Worklists[i]; list.UnsentChanges != nil {
			out.Info("%s was last synced %s, %s not sent", list.Desk, syncedAge(list.LastSyncedAt),
				wording.Counted(*list.UnsentChanges, "change", "changes"))
		}
	}

	for i := range l.NotApplied {
		out.Info("Musher did not apply the last change of %s: %s", l.NotApplied[i].Ref, l.NotApplied[i].text())
	}
}

// getLocal reads an item of this machine by its ref, which is unique on one list only, or
// by its id.
func getLocal(ctx context.Context, desk, work string) (*workItem, error) {
	var found []*workItem

	err := withLocal(ctx, desk, func(lists []worksync.Kept) error {
		for i := range lists {
			item, record, err := lists[i].Record(ctx, work)
			if err != nil {
				return err //nolint:wrapcheck // it says what failed
			}

			if item != nil {
				found = append(found, &workItem{
					WorkItem: &item.WorkItem, HeldBy: item.HeldBy, NotApplied: notAppliedOf(item.NotApplied), Worklist: localFrom(&lists[i]),
					Desk: record.Desk, AddedByName: item.AddedByName, History: record.History, record: record,
				})
			}
		}

		return nil
	})
	if err != nil {
		return nil, err
	}

	switch len(found) {
	case 0:
		return nil, clierrors.New(clierrors.ExitNotFound, "No work item "+wording.OneLine(work)+" on this machine").
			WithHint("See what there is with 'musher desk work list --local --all'")
	case 1:
		return found[0], nil
	}

	failure := clierrors.New(clierrors.ExitConflict, "More than one desk has a work item "+wording.OneLine(work)).
		WithHint("Name the desk with --desk")

	for _, item := range found {
		failure.Details = append(failure.Details, item.Desk+": "+wording.OneLine(item.Title))
	}

	return nil, failure
}

// renderLocalWork writes an item of this machine to stdout, with all there is of it here.
func renderLocalWork(out *output.Writer, item *workItem) {
	fmt.Fprint(out.Out, recordText(item.record, time.Now()))

	if item.NotApplied != nil {
		renderText(out, "Not applied on Musher", item.NotApplied.text())
	}

	item.Worklist.say(out)
}
