package deskwork

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
)

// Caller is whose session makes a change, and what it may do.
type Caller struct {
	Actor

	// Item is the ref of the one item a worker may change.
	Item string
}

// Service has the use cases of a worklist.
type Service struct {
	store Store
	mint  Mint

	// anyRole lets every role do everything. Only the specification's cases set
	// it: they say what a host allows, and most allow it all.
	anyRole bool
}

// Mint makes what a new thing needs. Tests replace it to know the values.
type Mint struct {
	Now func() time.Time
	// ID makes an item's or an operation's ID, a UUIDv7.
	ID func() (string, error)
	// Code makes a random word of the ref alphabet.
	Code func(length int) string
}

// New builds a Service on a store. A part of mint that is nil gets the real one.
func New(store Store, mint Mint) *Service {
	if mint.Now == nil {
		mint.Now = time.Now
	}

	if mint.ID == nil {
		mint.ID = newID
	}

	if mint.Code == nil {
		mint.Code = randomCode
	}

	return &Service{store: store, mint: mint}
}

func newID() (string, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return "", repoerrors.Errorf("make an id: %w", err)
	}

	return id.String(), nil
}

// codeAlphabet is Crockford's base 32: no i, l, o or u, which are misread.
const codeAlphabet = "0123456789abcdefghjkmnpqrstvwxyz"

func randomCode(length int) string {
	code := make([]byte, length)
	_, _ = rand.Read(code) // it never fails: it ends the program instead

	for i := range code {
		code[i] = codeAlphabet[int(code[i])%len(codeAlphabet)]
	}

	return string(code)
}

// Desks lists the desks that have a worklist here.
func (s *Service) Desks(ctx context.Context) ([]string, error) {
	return s.store.Desks(ctx) //nolint:wrapcheck // the store says what failed
}

// Listing is a worklist with what was left out of it.
type Listing struct {
	Worklist

	// MoreClosed is how many closed items the limit left out.
	MoreClosed int
	// NotApplied are the items with a change that Musher did not take, the latest
	// first, closed ones included. They are not cut to the limit.
	NotApplied []ItemCopy
}

// List reads a desk's worklist, with at most closed closed items; 0 is all.
func (s *Service) List(ctx context.Context, desk string, closed int) (*Listing, error) {
	if err := CheckDesk(desk); err != nil {
		return nil, err
	}

	listing := &Listing{Desk: desk, Items: []Item{}}

	err := s.store.Read(ctx, desk, func(reader Reader) error {
		open, err := reader.Open(ctx)
		if err != nil {
			return err //nolint:wrapcheck // the store says what failed
		}

		ended, more, err := reader.Closed(ctx, closed)
		if err != nil {
			return err //nolint:wrapcheck // the store says what failed
		}

		listing.Items = append(append(listing.Items, open...), ended...)
		listing.MoreClosed = more

		listing.Limit, err = reader.Limit(ctx)
		if err != nil {
			return err //nolint:wrapcheck // the store says what failed
		}

		listing.NotApplied, err = notApplied(ctx, reader)

		return err
	})
	if err != nil {
		return nil, err //nolint:wrapcheck // the store says what failed
	}

	return listing, nil
}

// Record is one item and what was done to it.
type Record struct {
	Desk    string      `json:"desk"`
	Item    *Item       `json:"item"`
	History []Operation `json:"history"`
	// NotApplied is the item's change that Musher did not take, or nil.
	NotApplied *NotApplied `json:"-"`
}

// Get reads one item and its history.
func (s *Service) Get(ctx context.Context, desk, ref string) (*Record, error) {
	if err := CheckDesk(desk); err != nil {
		return nil, err
	}

	record := &Record{Desk: desk}

	err := s.store.Read(ctx, desk, func(reader Reader) error {
		item, err := find(ctx, reader, ref)
		if err != nil {
			return err
		}

		record.Item = item

		record.History, err = reader.History(ctx, ref)
		if err != nil {
			return err //nolint:wrapcheck // the store says what failed
		}

		marked, err := notApplied(ctx, reader)

		for i := range marked {
			if marked[i].Ref == ref {
				record.NotApplied = marked[i].NotApplied
			}
		}

		return err
	})
	if err != nil {
		return nil, err //nolint:wrapcheck // the store says what failed
	}

	return record, nil
}

// Result is what a change came to.
type Result struct {
	// Item is the last item changed, as it is now. It is nil when the change was
	// to the list itself.
	Item *Item
	// Created says that Item is new.
	Created bool
	// Reopened says that Item was closed before.
	Reopened bool
	// InProgress and Limit are the desk's, after the change.
	InProgress int
	Limit      int
	// Holding are the other items in progress that the caller holds.
	Holding []string
}

// OverLimit reports whether the desk has more in progress than it means to.
func (r *Result) OverLimit() bool { return r.Limit > 0 && r.InProgress > r.Limit }

// Apply makes changes to a desk's worklist, all of them or none, in order. Each
// that changes something is one line in the log. One that would change nothing,
// such as taking what the caller holds, succeeds and leaves no line.
func (s *Service) Apply(ctx context.Context, desk string, caller Caller, actions ...Action) (*Result, error) {
	if err := firstError(CheckDesk(desk), checkCaller(caller)); err != nil {
		return nil, err
	}

	var result *Result

	err := s.store.Write(ctx, desk, func(writer Writer) error {
		// A store may run this again, so each run starts from nothing.
		result = &Result{}

		current := &change{
			Writer: writer, mint: s.mint, caller: caller, result: result, anyRole: s.anyRole,
			now: s.mint.Now().UTC().Truncate(time.Millisecond),
		}

		for _, action := range actions {
			if err := action.run(ctx, current); err != nil {
				return err
			}
		}

		return current.summarize(ctx)
	})
	if err != nil {
		return nil, err //nolint:wrapcheck // the store says what failed
	}

	return result, nil
}

func checkCaller(caller Caller) error {
	if err := firstError(
		checkLine("The caller's name", caller.Name, maxName, true),
		checkWord("The caller's role", caller.Role, RoleCoordinator, RoleWorker, RoleFeeder),
	); err != nil {
		return err
	}

	if caller.Role == RoleWorker && !IsRef(caller.Item) {
		return refuse(CodeInvalid, "Start the worker with the ref of its item", "A worker has one item, and %q is not a ref", caller.Item)
	}

	return nil
}

// change is one run of Apply, inside the store's write.
type change struct {
	Writer

	mint   Mint
	caller Caller
	now    time.Time
	result *Result

	anyRole bool
}

// find reads an item, and refuses a ref that has none.
func find(ctx context.Context, reader Reader, ref string) (*Item, error) {
	item, found, err := reader.Item(ctx, ref)
	if err != nil {
		return nil, err //nolint:wrapcheck // the store says what failed
	}

	if !found {
		return nil, refuse(CodeNotFound, "List the work to see each item's ref", "No item %q on this worklist", ref)
	}

	return item, nil
}

// allowItem refuses a caller that may not change the item.
func (c *change) allowItem(ref string) error {
	switch {
	case c.anyRole, c.caller.Role == RoleCoordinator, c.caller.Role == RoleWorker && c.caller.Item == ref:
		return nil
	case c.caller.Role == RoleWorker:
		return refuse(CodeNotAllowed, "Change your own item, or add new work for the coordinator to place",
			"This session works on %s and may not change %s", c.caller.Item, ref)
	default:
		return refuse(CodeNotAllowed, "Add what you read from the source, and leave the rest to the coordinator",
			"A feeder may not change %s", ref)
	}
}

// allowList refuses a caller that does not run the whole list.
func (c *change) allowList(doing string) error {
	if c.anyRole || c.caller.Role == RoleCoordinator {
		return nil
	}

	return refuse(CodeNotAllowed, "Leave it to the coordinator", "Only the coordinator may %s", doing)
}

// edit changes one item with apply, and logs it as action. An edit that leaves
// the item as it was writes nothing.
func (c *change) edit(ctx context.Context, ref string, action Action, apply func(item *Item) error) error {
	item, err := find(ctx, c, ref)
	if err != nil {
		return err
	}

	return c.editItem(ctx, item, action, apply)
}

func (c *change) editItem(ctx context.Context, item *Item, action Action, apply func(item *Item) error) error {
	before, err := encode(item)
	if err != nil {
		return err
	}

	if applyErr := apply(item); applyErr != nil {
		return applyErr
	}

	c.result.Item = item

	after, err := encode(item)
	if err != nil {
		return err
	}

	if bytes.Equal(before, after) {
		return nil
	}

	item.Generation++
	item.UpdatedAt = c.now

	if err := c.Save(ctx, item); err != nil {
		return err
	}

	return c.log(ctx, action, item)
}

// openEdit is edit for the actions that only an open item takes.
func (c *change) openEdit(ctx context.Context, ref string, action Action, apply func(item *Item) error) error {
	if err := c.allowItem(ref); err != nil {
		return err
	}

	return c.edit(ctx, ref, action, func(item *Item) error {
		if err := needOpen(item); err != nil {
			return err
		}

		return apply(item)
	})
}

func needOpen(item *Item) error {
	if item.IsOpen() {
		return nil
	}

	return refuse(CodeWrongPhase, "Reopen it first if there is more to do", "%s is closed", item.Ref)
}

// log records an action. item is nil when it was done to the list.
func (c *change) log(ctx context.Context, action Action, item *Item) error {
	arguments, err := encode(action)
	if err != nil {
		return err
	}

	id, err := c.mint.ID()
	if err != nil {
		return err
	}

	operation := &Operation{ID: id, Action: action.Name(), Arguments: arguments, Actor: c.caller.Actor, At: c.now}
	if item != nil {
		operation.Ref, operation.Generation = item.Ref, item.Generation
	}

	return c.Record(ctx, operation)
}

// summarize fills in where the desk stands after the change.
func (c *change) summarize(ctx context.Context) error {
	open, err := c.Open(ctx)
	if err != nil {
		return err
	}

	for i := range open {
		if open[i].Phase != PhaseInProgress {
			continue
		}

		c.result.InProgress++

		if open[i].Holder.Name == c.caller.Name && (c.result.Item == nil || open[i].Ref != c.result.Item.Ref) {
			c.result.Holding = append(c.result.Holding, open[i].Ref)
		}
	}

	c.result.Limit, err = c.Limit(ctx)

	return err
}

// newRef mints a ref no item of the worklist has. Nothing is ever deleted, so it
// is not one that an earlier item had either.
func (c *change) newRef(ctx context.Context) (string, error) {
	const (
		shortest, longest = 4, 8
		triesEach         = 4
	)

	for length := shortest; length <= longest; length++ {
		for range triesEach {
			ref := "w-" + c.mint.Code(length)

			_, taken, err := c.Item(ctx, ref)
			if err != nil {
				return "", err
			}

			if !taken {
				return ref, nil
			}
		}
	}

	return "", repoerrors.Errorf("no free ref after %d tries", triesEach*(longest-shortest+1))
}

// partID checks the ID that was given to a check or a block, or mints one with
// the prefix. taken says which the item has.
func (c *change) partID(id *string, prefix string, taken func(id string) bool) error {
	const length = 4

	for *id == "" {
		if minted := prefix + c.mint.Code(length); !taken(minted) {
			*id = minted

			return nil
		}
	}

	if !partGrammar.MatchString(*id) || taken(*id) {
		return refuse(CodeInvalid, "Leave it out to have one made", "%q cannot be an id here, or the item has it already", *id)
	}

	return nil
}

func encode(value any) (json.RawMessage, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, repoerrors.Errorf("encode work: %w", err)
	}

	return encoded, nil
}
