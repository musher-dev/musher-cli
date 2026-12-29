package desk

import (
	"context"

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
	say(out *output.Writer)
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

	page *client.Page[platform.WorkRecord]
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

// listLocal lists this machine's work. With onlyRecent it leaves out all but the latest
// closed items of each desk, and lists every open one.
func listLocal(ctx context.Context, input *platform.ListWorkInput, onlyRecent bool) (*localWork, error) {
	answer := &localWork{Worklist: readFrom{Source: fromThisMachine}, Worklists: []localDesk{}}
	answer.Data = []localRecord{}
	input.Untaken = true

	if onlyRecent {
		input.Limit = 0
	}

	err := withLocal(ctx, input.Desk, func(lists []worksync.Kept) (err error) {
		var items []client.WorkItem

		known := map[string]*worksync.KeptItem{}
		deskOf := map[string]string{}

		for i := range lists {
			listing, kept, readErr := lists[i].Read(ctx, 0)
			if readErr != nil {
				return readErr //nolint:wrapcheck // it says what failed
			}

			answer.add(&lists[i], listing, kept)

			for j := range kept {
				items = append(items, kept[j].WorkItem)
				known[kept[j].ID], deskOf[kept[j].ID] = &kept[j], lists[i].Handle
			}
		}

		if len(lists) == 1 {
			answer.Worklist = localFrom(&lists[0])
		}

		if answer.page, err = platform.SelectWork(items, input); err != nil {
			return err //nolint:wrapcheck // it says what to change
		}

		if onlyRecent {
			keepRecent(answer.page, deskOf)
		}

		answer.Meta = answer.page.Meta

		for i := range answer.page.Data {
			record := &answer.page.Data[i]
			answer.Data = append(answer.Data, localRecordOf(deskOf[record.ID], record, known[record.ID]))
		}

		return nil
	})
	if err != nil {
		return nil, err
	}

	return answer, nil
}

func (l *localWork) add(list *worksync.Kept, listing *deskwork.Listing, items []worksync.KeptItem) {
	closed, from := listing.Count(deskwork.PhaseClosed), localFrom(list)

	l.Worklists = append(l.Worklists, localDesk{
		Desk: list.Handle, Limit: listing.Limit, Open: len(items) - closed, Closed: closed,
		LastSyncedAt: from.LastSyncedAt, UnsentChanges: from.UnsentChanges,
	})

	for i := range items {
		if missed := notAppliedOf(&items[i]); missed != nil {
			missed.ID, missed.Ref = items[i].ID, items[i].Ref
			l.NotApplied = append(l.NotApplied, *missed)
		}
	}
}

// keepRecent takes the older closed work of each desk off a page. A cursor can lead to it
// only when it is all at the end, which is so with one desk.
func keepRecent(page *client.Page[platform.WorkRecord], deskOf map[string]string) {
	closed, desks := map[string]int{}, map[string]bool{}
	recent := make([]platform.WorkRecord, 0, len(page.Data))

	for i := range page.Data {
		record := &page.Data[i]
		desk := deskOf[record.ID]
		desks[desk] = true

		if record.Phase == platform.WorkDone || record.Phase == platform.WorkUnfinished {
			closed[desk]++

			if closed[desk] > recentlyClosed {
				page.Meta.HasMore = true

				continue
			}
		}

		recent = append(recent, *record)
	}

	page.Data = recent

	if page.Meta.HasMore && len(desks) == 1 {
		page.Meta.NextCursor = recent[len(recent)-1].ID
	}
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
			item, history, err := lists[i].Record(ctx, work)
			if err != nil {
				return err //nolint:wrapcheck // it says what failed
			}

			if item != nil {
				found = append(found, &workItem{
					WorkItem: &item.WorkItem, HeldBy: item.HeldBy, NotApplied: notAppliedOf(item), Worklist: localFrom(&lists[i]),
					Desk: lists[i].Handle, AddedByName: item.AddedByName, History: history,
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
