package deskwork

import (
	"bytes"
	"context"
)

// takeIn takes over items as Musher has them. All get their names here first,
// because a block of one can name another.
func (c *settling) takeIn(ctx context.Context, changes []Item) error {
	added := map[string]bool{}
	fresh := make([]*ItemCopy, len(changes))

	for i := range changes {
		theirs := &changes[i]

		mine, err := c.match(ctx, theirs)
		if err != nil {
			return err
		}

		if mine == nil {
			if mine, err = c.insert(ctx, theirs); err != nil {
				return err
			}

			added[mine.ID] = true
		}

		if fresh[i], err = c.meet(ctx, mine, theirs); err != nil {
			return err
		}
	}

	for i, known := range fresh {
		if known == nil {
			continue
		}

		if err := c.takeInOne(ctx, known, &changes[i], added[known.ID]); err != nil {
			return err
		}
	}

	return nil
}

// meet learns what Musher calls an item, and answers with it when Musher's version is
// to be looked at too.
func (c *settling) meet(ctx context.Context, mine, theirs *Item) (*ItemCopy, error) {
	known := c.of(mine)
	if theirs.Generation <= known.Generation {
		return nil, nil //nolint:nilnil // told before, and an agent may have changed it since
	}

	// Closed here before the first claim, and still open on Musher: its lines are sent
	// like those of open work, and close it there too.
	if c.isFirst && !mine.IsOpen() && theirs.IsOpen() {
		known.StaysHere = false

		return nil, c.learn(ctx, known, theirs, false)
	}

	return known, c.learn(ctx, known, theirs, !theirs.IsOpen())
}

func (c *settling) takeInOne(ctx context.Context, known *ItemCopy, theirs *Item, added bool) error {
	if added {
		return c.write(ctx, known, theirs, theirs.Generation, "")
	}

	mine, err := find(ctx, c, known.Ref)
	if err != nil {
		return err
	}

	// Lines that were not sent, or that were and were not applied.
	kept := len(c.unsent[known.ID]) > 0 || known.NotApplied != nil && mine.IsOpen()

	if kept && theirs.IsOpen() {
		return c.keep(ctx, known, theirs)
	}

	replaced, err := c.replace(ctx, known, theirs, "")
	if err != nil || !replaced || !kept {
		return err
	}

	return c.mark(ctx, known, &ItemAnswer{Refused: ReasonClosed, Current: theirs})
}

// keep leaves the agent's version of an open item, which is sent with its next
// line. A mark shows the version of Musher's that is there now.
func (c *settling) keep(ctx context.Context, known *ItemCopy, theirs *Item) (err error) {
	if known.NotApplied == nil {
		return nil
	}

	if known.NotApplied.Musher, err = c.named(ctx, theirs, known); err != nil {
		return err
	}

	return c.SaveItemCopy(ctx, known)
}

// match finds the item here that is Musher's: by ID, or else by source.
func (c *settling) match(ctx context.Context, theirs *Item) (*Item, error) {
	id := theirs.ID

	for _, known := range c.items {
		if known.MusherID == theirs.ID {
			id = known.ID
		}
	}

	item, found, err := c.ItemByID(ctx, id)
	if err != nil || found {
		return item, err
	}

	if theirs.Source != nil {
		item, found, err = c.ItemBySource(ctx, theirs.Source.System, theirs.Source.ExternalID)
		if err != nil || found {
			return item, err
		}
	}

	return nil, nil //nolint:nilnil // no item here is Musher's
}

// insert makes room for an item that is new here, without its blocks.
func (c *settling) insert(ctx context.Context, theirs *Item) (*Item, error) {
	item := *theirs
	item.Blocks = nil

	_, taken, err := c.Item(ctx, item.Ref)
	if err != nil {
		return nil, err
	}

	if taken {
		if item.Ref, err = c.freeRef(ctx); err != nil {
			return nil, err
		}
	}

	return &item, c.Insert(ctx, &item, Place{Position: PositionBottom})
}

// replace puts Musher's version in the place of ours, and says whether they
// differed.
func (c *settling) replace(ctx context.Context, known *ItemCopy, theirs *Item, reason Reason) (replaced bool, err error) {
	mine, err := find(ctx, c, known.Ref)
	if err != nil {
		return false, err
	}

	next, err := c.version(ctx, known, mine, theirs)
	if err != nil {
		return false, err
	}

	next.Generation, next.UpdatedAt = mine.Generation, mine.UpdatedAt

	before, err := encode(mine)
	if err != nil {
		return false, err
	}

	after, err := encode(next)
	if err != nil || bytes.Equal(before, after) {
		return false, err
	}

	// Higher than ours too, so that an edit made on our version is refused.
	return true, c.write(ctx, known, theirs, max(theirs.Generation, mine.Generation+1), reason)
}

// version is Musher's item as it stands on this list, where what never changes
// of an item stays ours (DESK-ITEM-002).
func (c *settling) version(ctx context.Context, known *ItemCopy, mine, theirs *Item) (*Item, error) {
	next, err := c.named(ctx, theirs, known)
	if err != nil {
		return nil, err
	}

	next.AddedBy, next.AddedAt = mine.AddedBy, mine.AddedAt
	if mine.StartedAt != nil {
		next.StartedAt = mine.StartedAt
	}

	return next, nil
}

// imported is the log's record of a version of Musher's. It has the whole item:
// a reopening clears how it ended, and the record has to keep that.
type imported struct {
	Reason Reason `json:"reason,omitempty"`
	Item   *Item  `json:"item"`
}

func (c *settling) write(ctx context.Context, known *ItemCopy, theirs *Item, generation int, reason Reason) error {
	mine, err := find(ctx, c, known.Ref)
	if err != nil {
		return err
	}

	next, err := c.version(ctx, known, mine, theirs)
	if err != nil {
		return err
	}

	next.Generation = generation

	if saveErr := c.Save(ctx, next); saveErr != nil {
		return saveErr
	}

	switch {
	case !next.IsOpen():
		err = c.SortClosed(ctx, next.Ref)
	case !mine.IsOpen():
		_, err = c.Move(ctx, next.Ref, firstPlace(next.Source))
	}

	if err != nil {
		return err
	}

	arguments, err := encode(&imported{Reason: reason, Item: next})
	if err != nil {
		return err
	}

	id, err := c.mint.ID()
	if err != nil {
		return err
	}

	return c.Record(ctx, &Operation{
		ID: id, Ref: next.Ref, Action: "import", Arguments: arguments, Actor: host, At: c.now, Generation: generation,
	})
}

// named is an item of Musher's with the names used here.
func (c *settling) named(ctx context.Context, theirs *Item, known *ItemCopy) (*Item, error) {
	item := *theirs
	item.ID, item.Ref, item.Blocks = known.ID, known.Ref, nil

	for _, block := range theirs.Blocks {
		if block.Item != "" {
			ref, err := c.refHere(ctx, block.Item)
			if err != nil {
				return nil, err
			}

			block.Item = ref

			// It waits for an item that is not here. It still waits, and a DEPENDENCY
			// has to name something.
			if ref == "" && block.Link == "" && block.Reason == BlockDependency {
				block.Reason = BlockExternal
			}
		}

		item.Blocks = append(item.Blocks, block)
	}

	return &item, nil
}

// refHere is the ref here of the item that has ref on Musher, or "".
func (c *settling) refHere(ctx context.Context, ref string) (string, error) {
	for _, known := range c.items {
		if known.MusherRef == ref {
			return known.Ref, nil
		}
	}

	item, found, err := c.Item(ctx, ref)
	if err != nil || !found || c.of(item).RefThere() != ref {
		return "", err
	}

	return ref, nil
}

// CheckTheirs refuses an item that this list could not hold or work with.
func CheckTheirs(item *Item) error {
	inProgress := item.Phase == PhaseInProgress

	switch {
	case !idGrammar.MatchString(item.ID), !IsRef(item.Ref), item.Generation < 1,
		inProgress && (item.Holder == nil || item.StartedAt == nil),
		!item.IsOpen() && item.ClosedAt == nil,
		item.Phase == PhaseReady && item.ShapedAt == nil:
		return refuse(CodeInvalid, "", "Musher's item %q is not well formed", item.Ref)
	}

	return firstError(
		checkWord("Musher's phase", item.Phase, PhaseBacklog, PhaseReady, PhaseInProgress, PhaseClosed),
		checkSource(item.Source),
	)
}
