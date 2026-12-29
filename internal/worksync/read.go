package worksync

import (
	"context"
	"strings"
	"time"

	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/deskwork"
)

// Kept is a worklist of this machine that Musher has a copy of.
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
	// NotApplied is the change that Musher did not take, or nil.
	NotApplied *deskwork.NotApplied
}

// KeptLists are the worklists of this machine that were claimed on one Musher. One
// that never was is nobody's copy, and its handle may be another desk's there.
func KeptLists(ctx context.Context, list *deskwork.Service, api string) ([]Kept, error) {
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

		if state.Copy != nil && state.Copy.Writer > 0 && state.Copy.API == api {
			kept = append(kept, Kept{Copy: *state.Copy, Handle: desk, Unsent: state.Unsent, list: list, items: state.Items})
		}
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
	listing, err := k.list.List(ctx, k.Handle, 0)
	if err != nil {
		return nil, localFailure(err)
	}

	items := make([]KeptItem, len(listing.Items))
	for i := range listing.Items {
		items[i] = k.item(&listing.Items[i])
	}

	return items, nil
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
	item := KeptItem{WorkItem: wireOf(from, k.Desk)}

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
