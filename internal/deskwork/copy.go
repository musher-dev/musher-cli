package deskwork

import (
	"cmp"
	"context"
	"slices"
	"time"
)

// RoleHost is the role in the log of what Musher changed itself. No session may
// have it, and no line that has it is ever sent.
const RoleHost Role = "HOST"

// host is who the log says made such a change.
var host = Actor{Name: "Musher", Role: RoleHost}

// Address names one desk of one Musher. A handle is unique only in an
// organization.
type Address struct {
	API          string `json:"api"`
	Organization string `json:"organization"`
	Desk         string `json:"desk"`
}

// Mark names one line of the log.
type Mark struct {
	Sequence    int64
	OperationID string
}

// Copy is what this machine knows of the copy Musher keeps of a worklist.
type Copy struct {
	Address

	// ListID tells this list from another of the same desk. It is minted once.
	ListID string
	// Writer is the number Musher gave this list, or 0 before the first claim.
	Writer int
	// First is the last line there was before the first claim.
	First int64
	// Applied is the last line Musher applied. It is nil when it has none.
	Applied *Mark
	// Cursor is how far Musher's own changes were read.
	Cursor string
	// SyncedAt is when Musher last answered.
	SyncedAt time.Time
}

// ItemCopy is what this machine knows of one item in Musher's copy.
type ItemCopy struct {
	// ID and Ref are the item's names here.
	ID, Ref string
	// Generation is Musher's own, or 0 while the item is not known to be there.
	Generation int
	// ClosedAfter is there when the item is closed on Musher: the last line Musher had
	// applied when it said so. Only a reopening after that line opens it there.
	ClosedAfter *int64
	// MusherID and MusherRef are the item's names there, where they differ.
	MusherID, MusherRef string
	// StaysHere says that the item was closed before the first claim, and that Musher
	// did not have it open then. What was done to it until then is never sent.
	StaysHere bool
	// NotApplied is the change Musher did not take, or nil.
	NotApplied *NotApplied
}

// Reason is why Musher did not apply a change.
type Reason string

// The reasons that say more than that the item was not applied. Musher has
// others, which are kept as it gives them.
const (
	// ReasonClosed is an item that is closed on Musher, and frozen there.
	ReasonClosed Reason = "CLOSED"
	// ReasonHeldByAnother is an item somebody else has in progress there.
	ReasonHeldByAnother Reason = "HELD_BY_ANOTHER"
	// ReasonSourceTaken is a source whose item there is closed.
	ReasonSourceTaken Reason = "SOURCE_TAKEN"
	// ReasonChangedThere is an item Musher changed itself, which this list had not
	// been told of.
	ReasonChangedThere Reason = "CHANGED_THERE"
)

// NotApplied is a change that Musher did not take into its copy.
type NotApplied struct {
	Reason Reason
	// Detail is what else Musher said, such as the field that is not valid.
	Detail string
	// Musher is the item as Musher has it, or nil when it named none.
	Musher *Item
	// Sequence is the last line there was when the mark was made. A later change
	// that is applied removes the mark.
	Sequence int64
}

// Line is a line of the log with its place in it. The places of one desk have
// gaps, because all desks of a file share one count.
type Line struct {
	Operation

	Sequence int64
	// ItemID is empty for a change of the list itself.
	ItemID string
}

// CopyReader reads what is known of Musher's copy of one desk's worklist.
type CopyReader interface {
	// Copy is nil until Musher's first answer was settled. Until then there are no
	// ItemCopies to ask for, and nothing is Unsent.
	Copy(ctx context.Context) (*Copy, error)
	ItemCopies(ctx context.Context) ([]ItemCopy, error)
	ItemByID(ctx context.Context, id string) (item *Item, found bool, err error)
	// Unsent lists the lines after a sequence that may be sent, in order. It leaves
	// out Musher's own changes, what a version of Musher's has replaced since, and
	// what was done before the first claim to work that was closed by then.
	Unsent(ctx context.Context, after int64) ([]Line, error)
	HasLine(ctx context.Context, line Mark) (bool, error)
	// LastLine is the highest sequence of the log, or 0.
	LastLine(ctx context.Context) (int64, error)
}

// CopyWriter changes what is known of Musher's copy of one desk's worklist.
type CopyWriter interface {
	// SaveCopy makes the file one that an older musher refuses.
	SaveCopy(ctx context.Context, known *Copy) error
	SaveItemCopy(ctx context.Context, known *ItemCopy) error
	// KeepClosedHere marks every item that is closed now with StaysHere.
	KeepClosedHere(ctx context.Context) error
	// SortClosed puts a closed item among the others by when it was closed. Save
	// takes it for the one closed last.
	SortClosed(ctx context.Context, ref string) error
}

// CopyState is how a worklist and Musher's copy of it stand to each other.
type CopyState struct {
	// Copy is nil until Musher's first answer was settled.
	Copy *Copy
	// Unsent counts the lines Musher lacks. It is 0 before the first claim, which
	// decides what is sent at all.
	Unsent int
	Items  []ItemCopy
}

// CopyState reads what is known of Musher's copy of a desk's worklist.
func (s *Service) CopyState(ctx context.Context, desk string) (*CopyState, error) {
	if err := CheckDesk(desk); err != nil {
		return nil, err
	}

	state := &CopyState{}

	err := s.store.Read(ctx, desk, func(reader Reader) (err error) {
		*state = CopyState{}

		if state.Copy, err = reader.Copy(ctx); err != nil || state.Copy == nil {
			return err //nolint:wrapcheck // the store says what failed
		}

		if state.Items, err = reader.ItemCopies(ctx); err != nil || state.Copy.Writer == 0 {
			return err //nolint:wrapcheck // the store says what failed
		}

		lines, err := reader.Unsent(ctx, state.Copy.appliedThrough())
		state.Unsent = len(lines)

		return err //nolint:wrapcheck // the store says what failed
	})
	if err != nil {
		return nil, err //nolint:wrapcheck // the store says what failed
	}

	return state, nil
}

// appliedThrough is the sequence of the last line Musher applied, or 0.
func (c *Copy) appliedThrough() int64 {
	if c.Applied == nil {
		return 0
	}

	return c.Applied.Sequence
}

// notApplied lists the items with a mark, the latest first.
func notApplied(ctx context.Context, reader CopyReader) ([]ItemCopy, error) {
	if known, err := reader.Copy(ctx); err != nil || known == nil {
		return nil, err //nolint:wrapcheck // the store says what failed
	}

	items, err := reader.ItemCopies(ctx)
	if err != nil {
		return nil, err //nolint:wrapcheck // the store says what failed
	}

	marked := slices.DeleteFunc(items, func(item ItemCopy) bool { return item.NotApplied == nil })
	slices.SortStableFunc(marked, func(a, b ItemCopy) int { return cmp.Compare(b.NotApplied.Sequence, a.NotApplied.Sequence) })

	return marked, nil
}
