package worksync

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/deskwork"
)

// outgoing has some items, with a line for each, and an order of its own length.
func outgoing(items, order int, notes string) *deskwork.Outgoing {
	made := &deskwork.Outgoing{Copy: deskwork.Copy{ListID: "list", Writer: 1}, Limit: 3}

	for i := range items {
		id := strconv.Itoa(i)
		made.Items = append(made.Items, deskwork.OutgoingItem{Item: deskwork.Item{ID: id, Notes: notes}})
		made.Lines = append(made.Lines, deskwork.Line{
			ID: "line " + id, Action: "add", Arguments: json.RawMessage(`{}`), Sequence: int64(i + 1), ItemID: id,
		})
	}

	for range order {
		made.Order = append(made.Order, "0195f2a0-0000-7000-8000-000000000000")
	}

	return made
}

func TestPartsAtTheirLimits(t *testing.T) {
	t.Parallel()

	quarter := strings.Repeat("a", client.MaxSentBytes/4)
	// With < as six bytes this would be far over.
	nearly := strings.Repeat("<", client.MaxSentBytes-envelope-600)

	for name, test := range map[string]struct {
		from                *deskwork.Outgoing
		lines, items, order int
		isLast              bool
	}{
		"nothing":                        {from: outgoing(0, 0, ""), isLast: true},
		"as many items as there may be":  {from: outgoing(100, 100, ""), lines: 100, items: 100, order: 100, isLast: true},
		"one item more":                  {from: outgoing(101, 101, ""), lines: 100, items: 100},
		"the longest order":              {from: outgoing(1, 5000, ""), lines: 1, items: 1, order: 5000, isLast: true},
		"an order that is too long":      {from: outgoing(1, 5001, ""), lines: 1, items: 1, isLast: true},
		"bytes":                          {from: outgoing(5, 5, quarter), lines: 3, items: 3},
		"the last line waits with order": {from: outgoing(4, 5000, quarter[:len(quarter)*9/10]), lines: 3, items: 3},
		"one item that fills a part":     {from: outgoing(1, 1, nearly), lines: 1, items: 1, order: 1, isLast: true},
		"and leaves no room for order":   {from: outgoing(1, 5000, nearly), lines: 1, items: 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			next, err := cut(test.from)
			if err != nil {
				t.Fatal(err)
			}

			input := &next.input
			if len(input.Lines) != test.lines || len(input.WorkItems) != test.items || len(input.Order) != test.order || next.isLast != test.isLast {
				t.Errorf("a part has %d lines, %d items and an order of %d, last: %v",
					len(input.Lines), len(input.WorkItems), len(input.Order), next.isLast)
			}

			// Without the limit in each part, Musher would take it that there is none.
			if input.Limit != 3 {
				t.Errorf("the limit is %d", input.Limit)
			}

			body, err := client.EncodeBody(input)
			if err != nil || len(body) > client.MaxSentBytes {
				t.Errorf("a part has %d bytes, %v", len(body), err)
			}
		})
	}
}

// TestItemGoesWithItsLastLine and with that one alone.
func TestItemGoesWithItsLastLine(t *testing.T) {
	t.Parallel()

	from := outgoing(1, 1, "")
	for i := range client.MaxSentLines {
		line := from.Lines[0]
		line.Sequence = int64(i + 2)
		from.Lines = append(from.Lines, line)
	}

	next, err := cut(from)
	if err != nil || len(next.input.Lines) != client.MaxSentLines || len(next.input.WorkItems) != 0 {
		t.Errorf("the first part has %d lines and %d items, %v", len(next.input.Lines), len(next.input.WorkItems), err)
	}

	from.Lines = from.Lines[client.MaxSentLines:]

	if next, err = cut(from); err != nil || len(next.input.WorkItems) != 1 {
		t.Errorf("the second part has %d items, %v", len(next.input.WorkItems), err)
	}
}

// TestCleanedTextIsSaid names the item and its fields when a send does not have the
// text as the list has it.
func TestCleanedTextIsSaid(t *testing.T) {
	t.Parallel()

	from := outgoing(2, 2, "")
	from.Items[0].Item.Ref, from.Items[0].Cleaned = "w-7k3f", []string{"notes", "links"}

	next, err := cut(from)
	if err != nil {
		t.Fatal(err)
	}

	var said []string

	sync := New(nil, nil, Options{Say: func(line string) { said = append(said, line) }})
	sync.sayBefore(from, next)

	if len(said) != 1 || !strings.Contains(said[0], "w-7k3f has control characters") || !strings.Contains(said[0], "notes, links") {
		t.Errorf("it said %q", said)
	}
}
