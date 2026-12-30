package deskwork

import (
	"context"
	"encoding/json"
	"time"
)

// Store keeps worklists. sqlitestore is the one that lasts.
type Store interface {
	// Desks lists the desks that have a worklist, by handle.
	Desks(ctx context.Context) ([]string, error)
	// Read gives a view of one desk's worklist that does not change under it.
	Read(ctx context.Context, desk string, view func(Reader) error) error
	// Write makes a change nobody else can come between, in this process or in
	// another. An error from change undoes all of it.
	Write(ctx context.Context, desk string, change func(Writer) error) error
}

// Reader reads one desk's worklist.
type Reader interface {
	CopyReader

	Item(ctx context.Context, ref string) (item *Item, found bool, err error)
	ItemBySource(ctx context.Context, system, externalID string) (item *Item, found bool, err error)
	// Open lists the open items in order.
	Open(ctx context.Context) ([]Item, error)
	// Closed lists at most limit closed items, the newest first, and says how many
	// more there are. A limit of 0 lists them all.
	Closed(ctx context.Context, limit int) (items []Item, more int, err error)
	// Limit is how many items the desk means to have in progress, or 0.
	Limit(ctx context.Context) (int, error)
	// History lists what was done to an item, the oldest first. Without a ref it is
	// what was done to the list itself.
	History(ctx context.Context, ref string) ([]Operation, error)
}

// Writer changes one desk's worklist.
type Writer interface {
	Reader
	CopyWriter

	// Insert adds an open item at a place.
	Insert(ctx context.Context, item *Item, place Place) error
	// Save writes an item. An open item keeps its position, and a closed one has
	// none.
	Save(ctx context.Context, item *Item) error
	// Move puts an open item at a place, and says whether that changed the order.
	Move(ctx context.Context, ref string, place Place) (moved bool, err error)
	SetLimit(ctx context.Context, limit int) error
	// Record adds to the log, which is only ever added to.
	Record(ctx context.Context, operation *Operation) error
}

// Position is one of the places an item can be put.
type Position string

// The positions of a move.
const (
	PositionTop    Position = "top"
	PositionBottom Position = "bottom"
	PositionBefore Position = "before"
	PositionAfter  Position = "after"
)

// Place is a position, and for before and after the item it is next to.
type Place struct {
	Position Position
	Anchor   string
}

// Operation is one line of the log: what was done, by whom and when.
type Operation struct {
	ID string `json:"id"`
	// Ref is the item it was done to. It is empty for a change of the list itself.
	Ref    string `json:"ref,omitempty"`
	Action string `json:"action"`
	// Arguments are those of the action, with the ids it minted.
	Arguments json.RawMessage `json:"arguments"`
	Actor     Actor           `json:"actor"`
	At        time.Time       `json:"at"`
	// Generation is the item's after the operation.
	Generation int `json:"generation,omitempty"`
}
