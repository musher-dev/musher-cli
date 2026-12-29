package worksync

import (
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/deskwork"
)

// envelope is room for what a send has besides its lines, items and order.
const envelope = 4 << 10

// part is what one send holds of all that Musher lacks.
type part struct {
	input client.SyncWorklistInput
	// size is how many bytes it has, at most.
	size int
	// isLast says that nothing is left after it, the order included.
	isLast bool
	// cleaned are the items whose text was changed to be sent.
	cleaned []*deskwork.OutgoingItem
}

// cut takes as much of the front of the log as one send may hold. An item goes with
// its last line, so it is sent once, as it is now. The order goes with the last line
// of all, because it names items that come in earlier parts.
func cut(outgoing *deskwork.Outgoing) (*part, error) {
	known := &outgoing.Copy
	next := &part{size: envelope, input: client.SyncWorklistInput{
		Number: known.Writer, ListID: known.ListID, After: sentLine(known.Applied),
		Limit: outgoing.Limit, ChangesCursor: known.Cursor,
	}}

	order, orderSize, err := orderOf(outgoing)
	if err != nil {
		return nil, err
	}

	items := map[string]*deskwork.OutgoingItem{}
	for i := range outgoing.Items {
		items[outgoing.Items[i].Item.ID] = &outgoing.Items[i]
	}

	lastLine := map[string]int{}
	for i := range outgoing.Lines {
		lastLine[outgoing.Lines[i].ItemID] = i
	}

	for i := range outgoing.Lines {
		line, reserved := &outgoing.Lines[i], 0

		item := items[line.ItemID]
		if lastLine[line.ItemID] != i {
			item = nil
		}

		if i == len(outgoing.Lines)-1 {
			reserved = orderSize
		}

		if goesOn, err := next.add(line, item, reserved); err != nil || !goesOn {
			return next, err
		}
	}

	next.input.Order, next.isLast = order, true

	return next, nil
}

// add puts a line in the part, with its item if this is the item's last line, and
// reports whether more may follow. reserved is room that has to stay free.
//
// The first line is always added. The limits let the largest item through with its
// last line, though a long order may then have to follow in a part of its own.
func (p *part) add(line *deskwork.Line, item *deskwork.OutgoingItem, reserved int) (goesOn bool, err error) {
	sent := wireLine(line)

	added, err := sizeOf(sent)
	if err != nil {
		return false, err
	}

	items := p.input.WorkItems

	if item != nil {
		items = append(items, wireItem(item))

		size, sizeErr := sizeOf(items[len(items)-1])
		if sizeErr != nil {
			return false, sizeErr
		}

		added += size
	}

	fits := len(p.input.Lines) < client.MaxSentLines && len(items) <= client.MaxSentItems &&
		p.size+added+reserved <= client.MaxSentBytes
	if !fits && len(p.input.Lines) > 0 {
		return false, nil
	}

	p.input.Lines, p.input.WorkItems = append(p.input.Lines, sent), items
	p.size += added

	if item != nil && len(item.Cleaned) > 0 {
		p.cleaned = append(p.cleaned, item)
	}

	return fits, nil
}

// orderOf is the order that can be sent, which is none when it is too long.
func orderOf(outgoing *deskwork.Outgoing) (order []string, size int, err error) {
	if len(outgoing.Order) > client.MaxSentOrder {
		return nil, 0, nil
	}

	size, err = sizeOf(outgoing.Order)

	return outgoing.Order, size, err
}

// sizeOf is how many bytes a value has in a send, with the comma after it.
func sizeOf(value any) (int, error) {
	encoded, err := client.EncodeBody(value)

	return len(encoded) + 1, err //nolint:wrapcheck // the client says what failed
}
