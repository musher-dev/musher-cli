package deskwork

import (
	"context"
	"time"
)

// Connect says which desk on Musher a worklist is kept for, and mints the list's
// ID the first time. Nothing may be sent before Settle has the answer to a claim.
//
// The first connection makes the file one that an older musher refuses. Whoever
// calls this has to say so first.
func (s *Service) Connect(ctx context.Context, desk string, address Address) (*Copy, error) {
	if err := firstError(
		CheckDesk(desk),
		checkLine("Musher's address", address.API, maxLink, true),
		checkLine("The organization's id", address.Organization, maxName, true),
		checkLine("The desk's id", address.Desk, maxName, true),
	); err != nil {
		return nil, err
	}

	var known *Copy

	err := s.store.Write(ctx, desk, func(writer Writer) (err error) {
		known, err = writer.Copy(ctx)

		switch {
		case err != nil:
			return err //nolint:wrapcheck // the store says what failed
		case known != nil && known.Address != address:
			// What is known of one copy says nothing about another.
			return refuse(CodeConflict, "Use the desk it was first connected to",
				"The worklist of %s is connected to another desk on Musher", desk)
		case known != nil:
			return nil
		}

		id, err := s.mint.ID()
		if err != nil {
			return err
		}

		known = &Copy{Address: address, ListID: id}

		return writer.SaveCopy(ctx, known)
	})
	if err != nil {
		return nil, err //nolint:wrapcheck // the store says what failed
	}

	return known, nil
}

// Answer is what Musher said to a claim or to a send.
type Answer struct {
	// Writer is the list's number.
	Writer int
	// Applied is the last line Musher applied from this list, or nil.
	Applied *Mark
	// Cursor is where Changes ended.
	Cursor string
	// Results has one entry for each item that was sent.
	Results []ItemAnswer
	// Changes are items as Musher has them that this list was not told of: what
	// Musher changed itself, and at the first claim what is open there.
	Changes []Item
}

// ItemAnswer is what became of one item that was sent.
type ItemAnswer struct {
	// ItemID is the item's as it was sent.
	ItemID string
	// ID, Ref and Generation are the item's in the copy, when it was applied.
	ID, Ref    string
	Generation int
	// Refused is why it was not applied, or empty.
	Refused Reason
	Detail  string
	// Current is the item as the copy has it, when Musher named one.
	Current *Item
}

// Settle writes down an answer of Musher's, all of it or nothing, so that a
// process that ends halfway sends the same again.
//
// The agent's version of an open item stays, and what Musher has closed is
// frozen here too, until an agent reopens it.
func (s *Service) Settle(ctx context.Context, desk string, answer *Answer) error {
	if err := CheckDesk(desk); err != nil {
		return err
	}

	for i := range answer.Changes {
		if err := CheckTheirs(&answer.Changes[i]); err != nil {
			return err
		}
	}

	return s.store.Write(ctx, desk, func(writer Writer) error { //nolint:wrapcheck // the store says what failed
		current := &settling{
			change: &change{
				Writer: writer, mint: s.mint, result: &Result{}, now: s.mint.Now().UTC().Truncate(time.Millisecond),
			},
			items: map[string]*ItemCopy{}, unsent: map[string][]Line{},
		}

		if err := current.settleList(ctx, answer); err != nil {
			return err
		}

		for i := range answer.Results {
			if err := current.settleItem(ctx, &answer.Results[i]); err != nil {
				return err
			}
		}

		return current.takeIn(ctx, answer.Changes)
	})
}

// settling is one run of Settle, inside the store's write.
type settling struct {
	*change

	// isFirst says that this is the answer to the first claim.
	isFirst bool
	// items are what is known of the copy's items, by their ID here.
	items map[string]*ItemCopy
	// applied is the last line Musher applied, or 0.
	applied int64
	// unsent has the lines Musher was not sent, by the item's ID here.
	unsent map[string][]Line
}

func (c *settling) settleList(ctx context.Context, answer *Answer) error {
	known, err := c.Copy(ctx)
	if err != nil {
		return err
	}

	if known == nil || answer.Writer < 1 {
		return refuse(CodeConflict, "Connect it, and claim it on Musher", "This worklist is not connected to a desk on Musher")
	}

	if c.isFirst = known.Writer == 0; c.isFirst {
		if known.First, err = c.LastLine(ctx); err != nil {
			return err
		}

		if err := c.KeepClosedHere(ctx); err != nil {
			return err
		}
	}

	if answer.Applied != nil {
		c.applied = answer.Applied.Sequence

		has, lineErr := c.HasLine(ctx, *answer.Applied)
		if lineErr != nil {
			return lineErr
		}

		if !has {
			return refuse(CodeConflict, "Stop one of the two, and keep the file whose work is right",
				"Musher has a change of this list that is not in it: the file was copied, or put back from a backup")
		}
	}

	known.Writer, known.Applied, known.Cursor, known.SyncedAt = answer.Writer, answer.Applied, answer.Cursor, c.now

	if err := c.SaveCopy(ctx, known); err != nil {
		return err
	}

	return c.load(ctx)
}

func (c *settling) load(ctx context.Context) error {
	items, err := c.ItemCopies(ctx)
	if err != nil {
		return err
	}

	for i := range items {
		c.items[items[i].ID] = &items[i]
	}

	lines, err := c.Unsent(ctx, c.applied)
	if err != nil {
		return err
	}

	for i := range lines {
		c.unsent[lines[i].ItemID] = append(c.unsent[lines[i].ItemID], lines[i])
	}

	return nil
}

// of is what is known of an item, which is nothing but its names at first.
func (c *settling) of(item *Item) *ItemCopy {
	known, has := c.items[item.ID]
	if !has {
		known = &ItemCopy{ID: item.ID, Ref: item.Ref}
		c.items[item.ID] = known
	}

	return known
}

func (c *settling) settleItem(ctx context.Context, answer *ItemAnswer) error {
	id := answer.ItemID

	for _, known := range c.items {
		if known.MusherID == answer.ItemID {
			id = known.ID
		}
	}

	item, found, err := c.ItemByID(ctx, id)
	if err != nil {
		return err
	}

	if !found {
		return refuse(CodeInvalid, "", "Musher answered about an item that is not on this worklist: %q", answer.ItemID)
	}

	known := c.of(item)

	if answer.Refused != "" {
		return c.refused(ctx, known, answer)
	}

	if unmarkErr := c.unmark(ctx, known); unmarkErr != nil {
		return unmarkErr
	}

	closed, err := c.closedWhenSent(item)
	if err != nil {
		return err
	}

	return c.learn(ctx, known, &Item{ID: answer.ID, Ref: answer.Ref, Generation: answer.Generation}, closed)
}

// closedWhenSent reports whether an item was closed when it was sent. An agent
// may have closed or reopened it since.
func (c *settling) closedWhenSent(item *Item) (bool, error) {
	for i := range c.unsent[item.ID] {
		line := &c.unsent[item.ID][i]

		reopens, err := line.reopens()
		if err != nil || reopens {
			return reopens, err
		}

		if line.Action == (*Close)(nil).Name() {
			return false, nil
		}
	}

	return !item.IsOpen(), nil
}

// unmark removes the mark once a change made after it was applied. An answer to
// what was sent before says nothing about whether the agent saw it.
func (c *settling) unmark(ctx context.Context, known *ItemCopy) error {
	if known.NotApplied == nil {
		return nil
	}

	since, err := c.Unsent(ctx, known.NotApplied.Sequence)
	if err != nil {
		return err
	}

	for i := range since {
		if since[i].ItemID == known.ID && since[i].Sequence <= c.applied {
			known.NotApplied = nil

			return nil
		}
	}

	return nil
}

// refused marks an item whose change Musher did not take. One that is closed
// there is closed here as well: an item that is open here cannot be reopened.
func (c *settling) refused(ctx context.Context, known *ItemCopy, answer *ItemAnswer) error {
	theirs := answer.Current

	if theirs != nil {
		if err := CheckTheirs(theirs); err != nil {
			return err
		}
	}

	switch answer.Refused {
	case ReasonClosed, ReasonSourceTaken, ReasonHeldByAnother, ReasonChangedThere:
		if theirs == nil {
			break
		}

		if err := c.learn(ctx, known, theirs, !theirs.IsOpen()); err != nil {
			return err
		}

		if !theirs.IsOpen() {
			if _, err := c.replace(ctx, known, theirs, answer.Refused); err != nil {
				return err
			}
		}
	default:
	}

	return c.mark(ctx, known, answer)
}

func (c *settling) mark(ctx context.Context, known *ItemCopy, answer *ItemAnswer) error {
	last, err := c.LastLine(ctx)
	if err != nil {
		return err
	}

	known.NotApplied = &NotApplied{Reason: answer.Refused, Detail: answer.Detail, Sequence: last}

	if answer.Current != nil {
		if known.NotApplied.Musher, err = c.named(ctx, answer.Current, known); err != nil {
			return err
		}
	}

	return c.SaveItemCopy(ctx, known)
}

// IDThere is the ID the item has on Musher.
func (k *ItemCopy) IDThere() string {
	if k.MusherID != "" {
		return k.MusherID
	}

	return k.ID
}

// RefThere is the ref the item has on Musher.
func (k *ItemCopy) RefThere() string {
	if k.MusherRef != "" {
		return k.MusherRef
	}

	return k.Ref
}

// learn keeps the names and the generation an item has on Musher, and whether it
// is closed there.
func (c *settling) learn(ctx context.Context, known *ItemCopy, theirs *Item, closed bool) error {
	known.MusherID, known.MusherRef, known.Generation, known.ClosedAfter = "", "", theirs.Generation, nil

	if closed {
		known.ClosedAfter = &c.applied
	}

	if theirs.ID != known.ID {
		known.MusherID = theirs.ID
	}

	if theirs.Ref != known.Ref {
		known.MusherRef = theirs.Ref
	}

	if err := c.SaveItemCopy(ctx, known); err != nil {
		return err
	}

	// Musher's item keeps the ref (DESK-LIST-016). One of ours that has it here gets
	// another for sending now, or a block that names ours would name Musher's.
	ours, found, err := c.Item(ctx, theirs.Ref)
	if err != nil || !found || ours.ID == known.ID {
		return err
	}

	other := c.of(ours)
	if other.Generation != 0 || other.MusherRef != "" {
		return nil
	}

	if other.MusherRef, err = c.freeRef(ctx); err != nil {
		return err
	}

	return c.SaveItemCopy(ctx, other)
}

// freeRef mints a ref that is free here and, as far as is known, on Musher.
func (c *settling) freeRef(ctx context.Context) (string, error) {
	for {
		ref, err := c.newRef(ctx)
		if err != nil {
			return "", err
		}

		used := false
		for _, known := range c.items {
			used = used || known.MusherRef == ref
		}

		if !used {
			return ref, nil
		}
	}
}
