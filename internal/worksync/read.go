package worksync

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/deskwork"
)

// Kept is a worklist of this machine. Musher has a copy of it once it IsClaimed.
type Kept struct {
	deskwork.Copy

	// Handle names the list here.
	Handle string
	// Unsent is how many changes Musher lacks.
	Unsent int

	list  *deskwork.Service
	items []deskwork.ItemCopy
}

// KeptItem is an item as this machine has it, in the shape of Musher's.
type KeptItem struct {
	client.WorkItem

	// HeldBy is who has it, as the list here names them. Musher's holder is an ID,
	// which this machine is not told.
	HeldBy string
	// AddedByName is who added it, as the list here names them.
	AddedByName string
	// NotApplied is the change that Musher did not take, or nil.
	NotApplied *deskwork.NotApplied
}

// KeptLists are the worklists of this machine that were claimed on one Musher. One
// that never was is nobody's copy, and its handle may be another desk's there.
func KeptLists(ctx context.Context, list *deskwork.Service, api string) ([]Kept, error) {
	lists, err := LocalLists(ctx, list)

	return slices.DeleteFunc(lists, func(kept Kept) bool { return !kept.IsClaimed() || kept.API != api }), err
}

// IsClaimed reports whether Musher was ever told of the list.
func (k *Kept) IsClaimed() bool { return k.Writer > 0 }

// LocalLists are all worklists of this machine. One that was never claimed has no desk
// on Musher.
func LocalLists(ctx context.Context, list *deskwork.Service) ([]Kept, error) {
	desks, err := list.Desks(ctx)
	if err != nil {
		return nil, localFailure(err)
	}

	var kept []Kept

	for _, desk := range desks {
		state, err := list.CopyState(ctx, desk)
		if err != nil {
			return nil, localFailure(err)
		}

		each := Kept{Handle: desk, Unsent: state.Unsent, list: list, items: state.Items}
		if state.Copy != nil {
			each.Copy = *state.Copy
		}

		kept = append(kept, each)
	}

	return kept, nil
}

// Names reports whether what a person typed is this list's desk.
func (k *Kept) Names(wanted string) bool {
	wanted = strings.TrimSpace(wanted)

	return strings.EqualFold(wanted, k.Handle) || strings.EqualFold(wanted, k.Desk)
}

// Items are all items: the open ones in order, and then the closed ones, the last
// first.
func (k *Kept) Items(ctx context.Context) ([]KeptItem, error) {
	_, items, err := k.Read(ctx, 0)

	return items, err
}

// Read is the list as this machine has it, with at most closed closed items, or all with
// 0, and its items in the shape of Musher's.
func (k *Kept) Read(ctx context.Context, closed int) (*deskwork.Listing, []KeptItem, error) {
	listing, err := k.list.List(ctx, k.Handle, closed)
	if err != nil {
		return nil, nil, localFailure(err)
	}

	items := make([]KeptItem, len(listing.Items))
	for i := range listing.Items {
		items[i] = k.item(&listing.Items[i])
	}

	return listing, items, nil
}

// Record is an item, found as Item finds it, with what was done to it here. Both are nil
// when there is none.
func (k *Kept) Record(ctx context.Context, wanted string) (*KeptItem, []deskwork.Operation, error) {
	found, err := k.Item(ctx, wanted)
	if err != nil || found == nil {
		return nil, nil, err
	}

	record, err := k.list.Get(ctx, k.Handle, found.Ref)
	if err != nil {
		return nil, nil, localFailure(err)
	}

	item := k.item(record.Item)

	return &item, record.History, nil
}

// Item finds one by its ref or its id, here or on Musher. It is nil when there is none.
func (k *Kept) Item(ctx context.Context, wanted string) (*KeptItem, error) {
	items, err := k.Items(ctx)
	if err != nil {
		return nil, err
	}

	// The names here come first: Musher can use one of them for something else.
	for i := range items {
		if strings.EqualFold(items[i].ID, wanted) || items[i].Ref == wanted {
			return &items[i], nil
		}
	}

	for i := range k.items {
		if known := &k.items[i]; !strings.EqualFold(known.IDThere(), wanted) && known.RefThere() != wanted {
			continue
		}

		for j := range items {
			if items[j].ID == k.items[i].ID {
				return &items[j], nil
			}
		}
	}

	return nil, nil //nolint:nilnil // there is no such item
}

func (k *Kept) item(from *deskwork.Item) KeptItem {
	item := KeptItem{WorkItem: wireOf(from, k.Desk), AddedByName: from.AddedBy.Name}

	if from.Holder != nil {
		item.HeldBy = from.Holder.Name
	}

	for i := range k.items {
		if k.items[i].ID == from.ID {
			item.NotApplied = k.items[i].NotApplied
		}
	}

	return item
}

// wireOf is an item of the list here as Musher answers one.
func wireOf(from *deskwork.Item, desk string) client.WorkItem {
	item := client.WorkItem{
		ID: from.ID, Ref: from.Ref, DeskID: desk, Title: from.Title, Phase: string(from.Phase), Generation: from.Generation,
		Summary: from.Summary, Standing: from.Standing, Notes: from.Notes, Links: []client.WorkItemLink{},
		Checks: []client.WorkItemCheck{}, Blocks: []client.WorkItemBlock{}, Outcome: string(from.Outcome), Result: from.Result,
		AddedAs: string(from.AddedBy.Role), AddedAt: client.APITime{Time: from.AddedAt}, ShapedAt: wireTime(from.ShapedAt),
		StartedAt: wireTime(from.StartedAt), ClosedAt: wireTime(from.ClosedAt), UpdatedAt: client.APITime{Time: from.UpdatedAt},
	}

	if from.Delegate != nil {
		item.Delegate = from.Delegate.Name
	}

	if source := from.Source; source != nil {
		item.Source = &client.WorkItemSource{
			System: source.System, ExternalID: source.ExternalID, Title: source.Title, Link: source.Link,
			Priority: string(source.Priority), State: string(source.State), ReadAt: client.APITime{Time: source.ReadAt},
		}
	}

	for _, link := range from.Links {
		item.Links = append(item.Links, client.WorkItemLink{Link: link.Link, Label: link.Label})
	}

	for i := range from.Checks {
		check := &from.Checks[i]
		item.Checks = append(item.Checks, client.WorkItemCheck{
			ID: check.ID, Sentence: check.Sentence, State: string(check.State),
			Evidence: check.Evidence, EvidenceLink: check.EvidenceLink, Reason: check.Reason,
		})
	}

	for i := range from.Blocks {
		block := &from.Blocks[i]
		item.Blocks = append(item.Blocks, client.WorkItemBlock{
			ID: block.ID, Reason: string(block.Reason), Note: block.Note, Link: block.Link, Item: block.Item,
			Since: client.APITime{Time: block.Since},
		})
	}

	return item
}

func wireTime(at *time.Time) client.APITime {
	if at == nil {
		return client.APITime{}
	}

	return client.APITime{Time: *at}
}
