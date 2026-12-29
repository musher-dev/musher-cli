package deskwork

import (
	"context"
	"encoding/json"
	"slices"

	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
)

// Outgoing is all that Musher was not sent of a worklist, with the names Musher
// knows the items by. How it is cut into requests is the sender's to decide.
type Outgoing struct {
	Copy Copy
	// Lines are in order. Their sequences have gaps.
	Lines []Line
	// Items are those the lines touched, as they are now.
	Items []OutgoingItem
	// Order has the ID of every open item.
	Order []string
	Limit int
}

// OutgoingItem is one item that was changed.
type OutgoingItem struct {
	Item Item
	// Reopens is the generation Musher gave the closed item that an agent reopened,
	// or 0. Without it Musher leaves an item that is closed there as it is.
	Reopens int
	// Cleaned names the fields that held characters Musher refuses, which Item does
	// not hold any more. The list here keeps them.
	Cleaned []string
}

// Unsent reads what Musher has to be sent, in one read that no change can come
// between. A desk that was never claimed is refused: the claim decides what is
// sent at all.
func (s *Service) Unsent(ctx context.Context, desk string) (*Outgoing, error) {
	if err := CheckDesk(desk); err != nil {
		return nil, err
	}

	var outgoing *Outgoing

	err := s.store.Read(ctx, desk, func(reader Reader) (err error) {
		outgoing, err = readUnsent(ctx, reader)

		return err
	})
	if err != nil {
		return nil, err //nolint:wrapcheck // the store says what failed
	}

	return outgoing, nil
}

func readUnsent(ctx context.Context, reader Reader) (*Outgoing, error) {
	known, err := reader.Copy(ctx)
	if err != nil {
		return nil, err //nolint:wrapcheck // the store says what failed
	}

	if known == nil || known.Writer == 0 {
		return nil, refuse(CodeConflict, "Claim it on Musher first", "This worklist was never claimed on Musher")
	}

	outgoing := &Outgoing{Copy: *known}

	after := int64(0)
	if known.Applied != nil {
		after = known.Applied.Sequence
	}

	if outgoing.Lines, err = reader.Unsent(ctx, after); err != nil {
		return nil, err //nolint:wrapcheck // the store says what failed
	}

	copies, err := reader.ItemCopies(ctx)
	if err != nil {
		return nil, err //nolint:wrapcheck // the store says what failed
	}

	theirs := newNames(copies)

	if addErr := outgoing.addItems(ctx, reader, theirs); addErr != nil {
		return nil, addErr
	}

	for i := range outgoing.Lines {
		if lineErr := theirs.line(&outgoing.Lines[i]); lineErr != nil {
			return nil, lineErr
		}
	}

	if cleanErr := outgoing.cleanAll(); cleanErr != nil {
		return nil, cleanErr
	}

	open, err := reader.Open(ctx)
	if err != nil {
		return nil, err //nolint:wrapcheck // the store says what failed
	}

	for i := range open {
		outgoing.Order = append(outgoing.Order, theirs.id(open[i].ID))
	}

	outgoing.Limit, err = reader.Limit(ctx)

	return outgoing, err //nolint:wrapcheck // the store says what failed
}

// addItems adds each item the lines touched, once.
func (o *Outgoing) addItems(ctx context.Context, reader Reader, theirs *names) error {
	places := map[string]int{}

	for i := range o.Lines {
		line := &o.Lines[i]
		if line.ItemID == "" {
			continue
		}

		if _, has := places[line.ItemID]; has {
			continue
		}

		item, found, err := reader.ItemByID(ctx, line.ItemID)
		if err != nil {
			return err //nolint:wrapcheck // the store says what failed
		}

		if !found {
			return repoerrors.Errorf("the log names an item that is gone: %s", line.Ref)
		}

		theirs.item(item)

		places[line.ItemID] = len(o.Items)
		o.Items = append(o.Items, OutgoingItem{Item: *item})
	}

	return o.addReopenings(ctx, reader, theirs, places)
}

// addReopenings names the closed version each reopened item replaces. The line of
// the reopening may have been applied in an earlier send than the item.
func (o *Outgoing) addReopenings(ctx context.Context, reader Reader, theirs *names, places map[string]int) error {
	first := int64(-1)

	for id := range places {
		if known := theirs.byID[id]; known != nil && known.ClosedAfter != nil && (first < 0 || *known.ClosedAfter < first) {
			first = *known.ClosedAfter
		}
	}

	if first < 0 {
		return nil
	}

	lines, err := reader.Unsent(ctx, first)
	if err != nil {
		return err //nolint:wrapcheck // the store says what failed
	}

	for i := range lines {
		index, touched := places[lines[i].ItemID]
		if !touched {
			continue
		}

		known := theirs.byID[lines[i].ItemID]
		if known == nil || known.ClosedAfter == nil || lines[i].Sequence <= *known.ClosedAfter {
			continue
		}

		reopens, err := lines[i].reopens()
		if err != nil {
			return err
		}

		if reopens {
			o.Items[index].Reopens = known.Generation
		}
	}

	return nil
}

// reopens reports whether an agent put closed work back with this line.
func (l *Line) reopens() (bool, error) {
	switch l.Action {
	case (*Reopen)(nil).Name():
		return true, nil
	case (*Add)(nil).Name():
		var added Add
		if err := json.Unmarshal(l.Arguments, &added); err != nil {
			return false, repoerrors.Errorf("read a line of the log: %w", err)
		}

		return added.Reopen, nil
	default:
		return false, nil
	}
}

// names turns the names used here into Musher's.
type names struct {
	byID, byRef map[string]*ItemCopy
}

func newNames(copies []ItemCopy) *names {
	theirs := &names{byID: map[string]*ItemCopy{}, byRef: map[string]*ItemCopy{}}

	for i := range copies {
		theirs.byID[copies[i].ID], theirs.byRef[copies[i].Ref] = &copies[i], &copies[i]
	}

	return theirs
}

func (n *names) id(id string) string {
	if known, has := n.byID[id]; has {
		return known.musherID()
	}

	return id
}

func (n *names) ref(ref string) string {
	if known, has := n.byRef[ref]; has {
		return known.musherRef()
	}

	return ref
}

func (n *names) item(item *Item) {
	item.ID, item.Ref = n.id(item.ID), n.ref(item.Ref)

	for i := range item.Blocks {
		item.Blocks[i].Item = n.ref(item.Blocks[i].Item)
	}
}

var (
	// editedTexts are the arguments that write what an item says now. Of these only
	// the names leave this machine: an earlier text may have been written before
	// anybody meant to send it, and the item has the current one.
	editedTexts = []string{"title", "summary", "standing", "notes", "links", "source", "checks", "sentence"}
	// refArguments name another item.
	refArguments = []string{"before", "after", "item"}
)

// line gives a line Musher's names, and leaves out the texts of an edit. Results,
// evidence and reasons stay whole. The log here keeps everything.
func (n *names) line(line *Line) error {
	var arguments map[string]json.RawMessage
	if err := json.Unmarshal(line.Arguments, &arguments); err != nil {
		return repoerrors.Errorf("read a line of the log: %w", err)
	}

	// A source that is read again is logged with the title the item has already.
	if line.Action == (*Add)(nil).Name() && line.Generation > 1 {
		delete(arguments, "title")
	}

	// The line itself has these.
	for _, name := range []string{"id", "ref", "generation"} {
		delete(arguments, name)
	}

	var fields []string

	for _, name := range editedTexts {
		if _, given := arguments[name]; given {
			fields = append(fields, name)
			delete(arguments, name)
		}
	}

	if fields != nil {
		slices.Sort(fields)

		encoded, err := encode(fields)
		if err != nil {
			return err
		}

		arguments["fields"] = encoded
	}

	for _, name := range refArguments {
		given, has := arguments[name]
		if !has {
			continue
		}

		var ref string
		if err := json.Unmarshal(given, &ref); err != nil {
			return repoerrors.Errorf("read a line of the log: %w", err)
		}

		encoded, err := encode(n.ref(ref))
		if err != nil {
			return err
		}

		arguments[name] = encoded
	}

	encoded, err := encode(arguments)
	line.Arguments, line.ItemID, line.Ref = encoded, n.id(line.ItemID), n.ref(line.Ref)

	return err
}
