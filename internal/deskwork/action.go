package deskwork

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"
)

// Action is one change to a worklist. Each is a plain value with JSON names: the
// log keeps it as it was applied, and ParseAction reads it from a document.
type Action interface {
	// Name is the action's word in the log.
	Name() string
	run(ctx context.Context, c *change) error
}

// actions makes an empty one of each action, by name.
var actions = map[string]func() Action{
	"add":          func() Action { return &Add{} },
	"describe":     func() Action { return &Describe{} },
	"add-check":    func() Action { return &AddCheck{} },
	"meet-check":   func() Action { return &MeetCheck{} },
	"drop-check":   func() Action { return &DropCheck{} },
	"reword-check": func() Action { return &RewordCheck{} },
	"block":        func() Action { return &AddBlock{} },
	"unblock":      func() Action { return &RemoveBlock{} },
	"shape":        func() Action { return &Shape{} },
	"take":         func() Action { return &Take{} },
	"return":       func() Action { return &Return{} },
	"close":        func() Action { return &Close{} },
	"reopen":       func() Action { return &Reopen{} },
	"move":         func() Action { return &Move{} },
	"set-limit":    func() Action { return &SetLimit{} },
}

// ParseAction reads an action from its name and its arguments in JSON. It
// refuses an argument the action does not have.
func ParseAction(name string, arguments json.RawMessage) (Action, error) {
	build, known := actions[name]
	if !known {
		return nil, refuse(CodeInvalid, "", "%q is not an action", name)
	}

	action := build()

	if len(arguments) == 0 {
		return action, nil
	}

	decoder := json.NewDecoder(bytes.NewReader(arguments))
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(action); err != nil {
		return nil, refuse(CodeInvalid, "", "The arguments of %s cannot be read: %v", name, err)
	}

	return action, nil
}

// Add puts new work at the bottom of BACKLOG, or at the top of the list when its
// source says it is urgent. Work whose source is on the list already is not
// added again: its source is refreshed, and it stays where it is.
type Add struct {
	// ID and Ref are minted when they are left out.
	ID      string     `json:"id,omitempty"`
	Ref     string     `json:"ref,omitempty"`
	Title   string     `json:"title"`
	Summary string     `json:"summary,omitempty"`
	Source  *Source    `json:"source,omitempty"`
	Links   []Link     `json:"links,omitempty"`
	Checks  []NewCheck `json:"checks,omitempty"`
	Notes   string     `json:"notes,omitempty"`
	// Reopen puts work that was closed back in BACKLOG.
	Reopen bool `json:"reopen,omitempty"`
}

// NewCheck is a check that an item is added with.
type NewCheck struct {
	// ID is minted when it is left out.
	ID       string `json:"id,omitempty"`
	Sentence string `json:"sentence"`
}

// Name implements Action.
func (*Add) Name() string { return "add" }

func (a *Add) check() error {
	if err := firstError(
		checkLine("title", a.Title, maxTitle, true),
		checkText("summary", a.Summary, maxSummary, false),
		checkSource(a.Source),
		checkLinks(a.Links),
		checkCount("checks", len(a.Checks), maxChecks),
		checkNotes(a.Notes),
	); err != nil {
		return err
	}

	if a.ID != "" && !idGrammar.MatchString(a.ID) {
		return refuse(CodeInvalid, "Leave it out to have one made", "%q is not a UUIDv7", a.ID)
	}

	if a.Ref != "" && !IsRef(a.Ref) {
		return refuse(CodeInvalid, "Leave it out to have one made", "%q is not a ref", a.Ref)
	}

	return nil
}

func (a *Add) run(ctx context.Context, c *change) error {
	if a.Reopen && c.caller.Role == RoleWorker && !c.anyRole {
		return refuse(CodeNotAllowed, "Leave it to the coordinator", "A worker may not reopen work")
	}

	if err := a.check(); err != nil {
		return err
	}

	if a.Source != nil {
		existing, found, err := c.ItemBySource(ctx, a.Source.System, a.Source.ExternalID)
		if err != nil {
			return err
		}

		if found && c.allowItem(existing.Ref) != nil && c.caller.Role == RoleWorker {
			// Another agent's item. The worker learns which, and changes nothing.
			c.result.Item = existing

			return nil
		}

		if found {
			return a.refresh(ctx, c, existing)
		}
	}

	return a.insert(ctx, c)
}

func (a *Add) insert(ctx context.Context, c *change) error {
	added := *a

	if err := added.mintIDs(ctx, c); err != nil {
		return err
	}

	item := &Item{
		ID: added.ID, Ref: added.Ref, Title: added.Title, Summary: added.Summary, Phase: PhaseBacklog,
		Links: added.Links, Notes: added.Notes,
		AddedBy: c.caller.Actor, AddedAt: c.now, UpdatedAt: c.now, Generation: 1,
	}

	if added.Source != nil {
		added.Source = readNow(added.Source, c.now)
		item.Source = added.Source
	}

	added.Checks = slices.Clone(added.Checks)

	for i := range added.Checks {
		if err := addCheck(c, item, &added.Checks[i]); err != nil {
			return err
		}
	}

	if err := c.Insert(ctx, item, firstPlace(item.Source)); err != nil {
		return err
	}

	c.result.Item, c.result.Created = item, true

	return c.log(ctx, &added, item)
}

// firstPlace is where an item comes on the list: what is urgent at its source goes
// before all else.
func firstPlace(source *Source) Place {
	if source != nil && source.Priority == PriorityUrgent {
		return Place{Position: PositionTop}
	}

	return Place{Position: PositionBottom}
}

func (a *Add) mintIDs(ctx context.Context, c *change) error {
	if a.ID == "" {
		id, err := c.mint.ID()
		if err != nil {
			return err
		}

		a.ID = id
	}

	if a.Ref == "" {
		ref, err := c.newRef(ctx)
		a.Ref = ref

		return err
	}

	_, taken, err := c.Item(ctx, a.Ref)
	if err != nil {
		return err
	}

	if taken {
		return refuse(CodeConflict, "Leave it out to have one made", "%s is another item's ref", a.Ref)
	}

	return nil
}

// refresh takes over what the source says now, and nothing else of the item. What a
// feeder leaves out is gone from the source, and what others leave out stays. With
// Reopen it also puts a closed one back, in the same change. A reading older than
// the one that is kept changes nothing.
func (a *Add) refresh(ctx context.Context, c *change, item *Item) error {
	source := readNow(a.Source, c.now)

	// Two feeders, or one that retries, can deliver out of order.
	if source.ReadAt.Before(item.Source.ReadAt) {
		c.result.Item = item

		return nil
	}

	// A feeder has read the whole source. Anybody else tells what they know of it,
	// such as a person's message about an issue the feeder brought in.
	if c.caller.Role != RoleFeeder {
		source = item.Source.with(source)
	}

	again := a.Reopen && !item.IsOpen()

	same := *source
	same.ReadAt = item.Source.ReadAt

	action := &Add{ID: item.ID, Ref: item.Ref, Title: item.Title, Source: source, Reopen: again}

	if same == *item.Source && !again {
		return c.readAgain(ctx, item, source)
	}

	err := c.editItem(ctx, item, action, func(item *Item) error {
		item.Source = source

		if again {
			item.reopen()
		}

		return nil
	})
	if err != nil || !again {
		return err
	}

	return c.placeReopened(ctx, item)
}

// readAgain keeps the time of a reading that found nothing new. That is no change
// of the item: a feeder that polls must not make stale what every other agent has
// read, nor fill the log.
func (c *change) readAgain(ctx context.Context, item *Item, source *Source) error {
	c.result.Item = item

	if source.ReadAt.Equal(item.Source.ReadAt) {
		return nil
	}

	item.Source = source

	return c.Save(ctx, item)
}

// with is the source with the fields that a partial reading gives. One that gives
// nothing new is no reading of the source, and leaves its time too.
func (s *Source) with(partial *Source) *Source {
	merged := *s

	merged.Title = cmp.Or(partial.Title, s.Title)
	merged.Link = cmp.Or(partial.Link, s.Link)
	merged.Priority = cmp.Or(partial.Priority, s.Priority)
	merged.State = cmp.Or(partial.State, s.State)

	if merged != *s {
		merged.ReadAt = partial.ReadAt
	}

	return &merged
}

// readNow gives a source the time it was read.
func readNow(source *Source, now time.Time) *Source {
	read := *source
	if read.ReadAt.IsZero() {
		read.ReadAt = now
	}

	read.ReadAt = read.ReadAt.UTC().Truncate(time.Millisecond)

	return &read
}

// Describe changes what an open item says. A field that is left out stays, and
// one that is empty is cleared.
type Describe struct {
	Ref string `json:"ref"`
	// Generation is the item's as the caller read it. An edit of the title, the
	// summary or the notes needs it, because it replaces what somebody else may
	// have written since.
	Generation *int    `json:"generation,omitempty"`
	Title      *string `json:"title,omitempty"`
	Summary    *string `json:"summary,omitempty"`
	Standing   *string `json:"standing,omitempty"`
	Notes      *string `json:"notes,omitempty"`
	Links      *[]Link `json:"links,omitempty"`
}

// Name implements Action.
func (*Describe) Name() string { return "describe" }

func (a *Describe) run(ctx context.Context, c *change) error {
	return c.openEdit(ctx, a.Ref, a, func(item *Item) error {
		if err := a.current(item); err != nil {
			return err
		}

		return firstError(
			replace(&item.Title, a.Title, func(v string) error { return checkLine("title", v, maxTitle, true) }),
			replace(&item.Summary, a.Summary, func(v string) error { return checkText("summary", v, maxSummary, false) }),
			replace(&item.Standing, a.Standing, func(v string) error { return checkText("standing", v, maxStanding, false) }),
			replace(&item.Notes, a.Notes, checkNotes),
			replace(&item.Links, a.Links, checkLinks),
		)
	})
}

// current refuses an edit made on an older reading of the item.
func (a *Describe) current(item *Item) error {
	const next = "Read the item with get_work, make the edit on what it says now, and send its generation"

	replacesText := a.Title != nil || a.Summary != nil || a.Notes != nil

	switch {
	case a.Generation == nil && replacesText:
		return refuse(CodeInvalid, next, "An edit of the title, summary or notes needs the generation it was made on")
	case a.Generation != nil && *a.Generation != item.Generation:
		return refuse(CodeConflict, next, "%s has changed since generation %d", item.Ref, *a.Generation)
	default:
		return nil
	}
}

// replace puts a value that was given in a field, if the check allows it.
func replace[T any](field, value *T, check func(T) error) error {
	if value == nil {
		return nil
	}

	if err := check(*value); err != nil {
		return err
	}

	*field = *value

	return nil
}

// AddCheck adds a sentence that says when the item is done.
type AddCheck struct {
	Ref string `json:"ref"`
	// CheckID is minted when it is left out.
	CheckID  string `json:"checkId,omitempty"`
	Sentence string `json:"sentence"`
}

// Name implements Action.
func (*AddCheck) Name() string { return "add-check" }

func (a *AddCheck) run(ctx context.Context, c *change) error {
	added := *a

	return c.openEdit(ctx, a.Ref, &added, func(item *Item) error {
		check := &NewCheck{ID: a.CheckID, Sentence: a.Sentence}
		if err := addCheck(c, item, check); err != nil {
			return err
		}

		added.CheckID = check.ID

		return nil
	})
}

// addCheck puts an open check on an item, and mints its ID if it has none.
func addCheck(c *change, item *Item, check *NewCheck) error {
	taken := func(id string) bool {
		return slices.ContainsFunc(item.Checks, func(other Check) bool { return other.ID == id })
	}

	if err := firstError(
		checkLine("A check's sentence", check.Sentence, maxSentence, true),
		checkCount("checks", len(item.Checks)+1, maxChecks),
		c.partID(&check.ID, "c-", taken),
	); err != nil {
		return err
	}

	item.Checks = append(item.Checks, Check{ID: check.ID, Sentence: check.Sentence, State: CheckOpen})

	return nil
}

// editCheck settles or rewords one check of an open item. A check that is met or
// dropped stays as it is: what was shown to hold is a record.
func (c *change) editCheck(ctx context.Context, ref, id string, action Action, apply func(check *Check) error) error {
	return c.openEdit(ctx, ref, action, func(item *Item) error {
		for i := range item.Checks {
			check := &item.Checks[i]
			if check.ID != id {
				continue
			}

			if check.State != CheckOpen {
				return refuse(CodeCheckSettled, "Add a new check for what is still to do", "Check %s is %s already", id, check.State)
			}

			return apply(check)
		}

		return refuse(CodeNotFound, "Read the item with get_work to see its checks", "%s has no check %q", ref, id)
	})
}

// MeetCheck says that a check holds, and what shows it.
type MeetCheck struct {
	Ref          string `json:"ref"`
	CheckID      string `json:"checkId"`
	Evidence     string `json:"evidence,omitempty"`
	EvidenceLink string `json:"evidenceLink,omitempty"`
}

// Name implements Action.
func (*MeetCheck) Name() string { return "meet-check" }

func (a *MeetCheck) run(ctx context.Context, c *change) error {
	return c.editCheck(ctx, a.Ref, a.CheckID, a, func(check *Check) error {
		if strings.TrimSpace(a.Evidence) == "" && a.EvidenceLink == "" {
			return refuse(CodeInvalid, "Say what shows it, or link to it", "A met check needs evidence or evidenceLink")
		}

		if err := firstError(
			checkText("evidence", a.Evidence, maxCheckText, false),
			checkLink("evidenceLink", a.EvidenceLink, false),
		); err != nil {
			return err
		}

		*check = Check{
			ID: check.ID, Sentence: check.Sentence, State: CheckMet, Evidence: a.Evidence, EvidenceLink: a.EvidenceLink,
		}

		return nil
	})
}

// DropCheck says that a check no longer applies, and why.
type DropCheck struct {
	Ref     string `json:"ref"`
	CheckID string `json:"checkId"`
	Reason  string `json:"reason"`
}

// Name implements Action.
func (*DropCheck) Name() string { return "drop-check" }

func (a *DropCheck) run(ctx context.Context, c *change) error {
	return c.editCheck(ctx, a.Ref, a.CheckID, a, func(check *Check) error {
		if err := checkText("reason", a.Reason, maxCheckText, true); err != nil {
			return err
		}

		*check = Check{ID: check.ID, Sentence: check.Sentence, State: CheckDropped, Reason: a.Reason}

		return nil
	})
}

// RewordCheck changes the sentence of a check that is still open.
type RewordCheck struct {
	Ref      string `json:"ref"`
	CheckID  string `json:"checkId"`
	Sentence string `json:"sentence"`
}

// Name implements Action.
func (*RewordCheck) Name() string { return "reword-check" }

func (a *RewordCheck) run(ctx context.Context, c *change) error {
	return c.editCheck(ctx, a.Ref, a.CheckID, a, func(check *Check) error {
		if err := checkLine("A check's sentence", a.Sentence, maxSentence, true); err != nil {
			return err
		}

		check.Sentence = a.Sentence

		return nil
	})
}

// AddBlock says what an open item waits for. The item keeps its phase and its
// position.
type AddBlock struct {
	Ref string `json:"ref"`
	// BlockID is minted when it is left out.
	BlockID string      `json:"blockId,omitempty"`
	Reason  BlockReason `json:"reason"`
	Note    string      `json:"note"`
	Link    string      `json:"link,omitempty"`
	Item    string      `json:"item,omitempty"`
}

// Name implements Action.
func (*AddBlock) Name() string { return "block" }

func (a *AddBlock) check() error {
	if err := firstError(
		checkWord("A block's reason", a.Reason, BlockInput, BlockDependency, BlockExternal),
		checkLine("A block's note", a.Note, maxNote, true),
		checkLink("A block's link", a.Link, false),
	); err != nil {
		return err
	}

	switch {
	case a.Reason == BlockInput && a.Link == "":
		return refuse(CodeInvalid, "Ask the question first, then link to where a person answers it",
			"A block for INPUT needs a link")
	case a.Reason == BlockDependency && a.Link == "" && a.Item == "":
		return refuse(CodeInvalid, "Name the item it waits for, or link to it",
			"A block for DEPENDENCY needs an item or a link")
	case a.Item != "" && a.Item == a.Ref:
		return refuse(CodeInvalid, "Name another item", "%s cannot wait for itself", a.Ref)
	default:
		return nil
	}
}

func (a *AddBlock) run(ctx context.Context, c *change) error {
	added := *a

	return c.openEdit(ctx, a.Ref, &added, func(item *Item) error {
		if err := firstError(a.check(), checkCount("blocks", len(item.Blocks)+1, maxBlocks)); err != nil {
			return err
		}

		if a.Item != "" {
			if _, err := find(ctx, c, a.Item); err != nil {
				return err
			}
		}

		if err := c.partID(&added.BlockID, "b-", func(id string) bool {
			return slices.ContainsFunc(item.Blocks, func(block Block) bool { return block.ID == id })
		}); err != nil {
			return err
		}

		item.Blocks = append(item.Blocks, Block{
			ID: added.BlockID, Reason: a.Reason, Note: a.Note, Link: a.Link, Item: a.Item, Since: c.now,
		})

		return nil
	})
}

// RemoveBlock says that an item no longer waits for something.
type RemoveBlock struct {
	Ref     string `json:"ref"`
	BlockID string `json:"blockId"`
}

// Name implements Action.
func (*RemoveBlock) Name() string { return "unblock" }

func (a *RemoveBlock) run(ctx context.Context, c *change) error {
	return c.openEdit(ctx, a.Ref, a, func(item *Item) error {
		left := slices.DeleteFunc(slices.Clone(item.Blocks), func(block Block) bool { return block.ID == a.BlockID })
		if len(left) == len(item.Blocks) {
			return refuse(CodeNotFound, "Read the item with get_work to see its blocks", "%s has no block %q", a.Ref, a.BlockID)
		}

		item.Blocks = left

		return nil
	})
}

// Shape makes an item READY: somebody could start it and know when it is done.
type Shape struct {
	Ref string `json:"ref"`
}

// Name implements Action.
func (*Shape) Name() string { return "shape" }

func (a *Shape) run(ctx context.Context, c *change) error {
	return c.openEdit(ctx, a.Ref, a, func(item *Item) error {
		if item.Phase != PhaseBacklog {
			return refuse(CodeWrongPhase, "Only an item in BACKLOG is made READY", "%s is %s", item.Ref, item.Phase)
		}

		var lacks []string

		if strings.TrimSpace(item.Summary) == "" {
			lacks = append(lacks, "a summary of what will be different and why")
		}

		if len(item.Checks) == 0 {
			lacks = append(lacks, "a check that says when it is done")
		}

		if len(lacks) > 0 {
			return refuse(CodeNotShaped, "Add it with update_work, then make the item ready",
				"%s needs %s", item.Ref, strings.Join(lacks, " and "))
		}

		item.Phase, item.ShapedAt = PhaseReady, &c.now

		return nil
	})
}

// Take starts an item, and makes the caller the one who answers for it.
type Take struct {
	// Ref is the item to take.
	Ref string `json:"ref,omitempty"`
	// Next takes the first READY item that nothing blocks, instead of Ref.
	Next bool `json:"next,omitempty"`
	// Delegate is the worker who will do it, if that is not the holder. Left out,
	// it stays who it was.
	Delegate *Party `json:"delegate,omitempty"`
}

// Name implements Action.
func (*Take) Name() string { return "take" }

func (a *Take) run(ctx context.Context, c *change) error {
	if err := c.allowList("take work"); err != nil {
		return err
	}

	if a.Next == (a.Ref != "") {
		return refuse(CodeInvalid, "Name one item, or ask for the next", "A take needs either a ref or next")
	}

	if a.Delegate != nil {
		if err := checkLine("delegate", a.Delegate.Name, maxName, true); err != nil {
			return err
		}
	}

	taken := *a

	if a.Next {
		open, err := c.Open(ctx)
		if err != nil {
			return err
		}

		next, found := (&Worklist{Items: open}).Next()
		if !found {
			return refuse(CodeNothingReady, "List the work: shape an item in BACKLOG, or see what the blocked ones wait for",
				"No item is READY without a block")
		}

		taken.Ref = next.Ref
	}

	return c.edit(ctx, taken.Ref, &taken, func(item *Item) error { return taken.apply(item, c) })
}

func (a *Take) apply(item *Item, c *change) error {
	if err := needOpen(item); err != nil {
		return err
	}

	if item.Phase == PhaseInProgress && item.Holder.Name != c.caller.Name {
		return refuse(CodeAlreadyTaken, "Leave it to them, and take another item",
			"%s is in progress and %s holds it", item.Ref, item.Holder.Name)
	}

	item.Phase = PhaseInProgress
	item.Holder = &Party{Name: c.caller.Name}

	if a.Delegate != nil {
		item.Delegate = a.Delegate
	}

	if item.StartedAt == nil {
		item.StartedAt = &c.now
	}

	return nil
}

// Return puts an item that is in progress back where it came from. It keeps its
// position.
type Return struct {
	Ref string `json:"ref"`
}

// Name implements Action.
func (*Return) Name() string { return "return" }

func (a *Return) run(ctx context.Context, c *change) error {
	if err := c.allowList("put work back"); err != nil {
		return err
	}

	return c.edit(ctx, a.Ref, a, func(item *Item) error {
		if item.Phase != PhaseInProgress {
			next := "It needs no putting back"
			if !item.IsOpen() {
				next = "Reopen it instead if there is more to do"
			}

			return refuse(CodeWrongPhase, next, "%s is %s, not IN_PROGRESS", item.Ref, item.Phase)
		}

		if item.Holder.Name != c.caller.Name {
			return notHolder(item, "return")
		}

		item.Phase = PhaseBacklog
		if item.ShapedAt != nil {
			item.Phase = PhaseReady
		}

		item.Holder, item.Delegate = nil, nil

		return nil
	})
}

// Close ends an item, and says how.
type Close struct {
	Ref     string  `json:"ref"`
	Outcome Outcome `json:"outcome"`
	Result  string  `json:"result,omitempty"`
}

// Name implements Action.
func (*Close) Name() string { return "close" }

func (a *Close) run(ctx context.Context, c *change) error {
	return c.openEdit(ctx, a.Ref, a, func(item *Item) error {
		if item.Phase == PhaseInProgress && !item.isWorkedBy(c.caller.Name) {
			return notHolder(item, "close")
		}

		if err := firstError(
			checkWord("outcome", a.Outcome, OutcomeCompleted, OutcomeNotPlanned, OutcomeDuplicate, OutcomeHandedOff),
			checkText("result", a.Result, maxResult, false),
			a.complete(item),
		); err != nil {
			return err
		}

		item.Phase, item.Outcome, item.Result = PhaseClosed, a.Outcome, a.Result
		item.ClosedAt, item.Blocks = &c.now, nil

		return nil
	})
}

// isWorkedBy reports whether name is the holder, or the delegate it named.
func (i *Item) isWorkedBy(name string) bool {
	return i.Holder.Name == name || i.Delegate != nil && i.Delegate.Name == name
}

func notHolder(item *Item, doing string) error {
	return refuse(CodeNotHolder, "Leave it to them. If that session is gone, start it again under the same name",
		"%s is in progress, and only %s may %s it", item.Ref, item.workers(doing), doing)
}

// workers names who may do something to an item in progress. Only the holder may
// return one.
func (i *Item) workers(doing string) string {
	if i.Delegate == nil || doing == "return" {
		return i.Holder.Name
	}

	return i.Holder.Name + " or " + i.Delegate.Name
}

// complete refuses to call work completed that nothing shows to be.
func (a *Close) complete(item *Item) error {
	if a.Outcome != OutcomeCompleted {
		return nil
	}

	if item.OpenChecks() > 0 {
		var open []string

		for i := range item.Checks {
			if item.Checks[i].State == CheckOpen {
				open = append(open, item.Checks[i].ID)
			}
		}

		return refuse(CodeChecksOpen, "Meet each with evidence, or drop it with a reason, then close the item",
			"%s has open checks: %s", item.Ref, strings.Join(open, ", "))
	}

	met := slices.ContainsFunc(item.Checks, func(check Check) bool { return check.State == CheckMet })
	if !met && strings.TrimSpace(a.Result) == "" {
		return refuse(CodeResultNeeded, "Say in result what came of it", "%s has no met check to show that it is done", item.Ref)
	}

	return nil
}

// Reopen puts a closed item back in BACKLOG, to be shaped again: at the top when its
// source is urgent, and at the bottom otherwise.
type Reopen struct {
	Ref string `json:"ref"`
}

// Name implements Action.
func (*Reopen) Name() string { return "reopen" }

func (a *Reopen) run(ctx context.Context, c *change) error {
	if err := c.allowList("reopen work"); err != nil {
		return err
	}

	item, err := find(ctx, c, a.Ref)
	if err != nil {
		return err
	}

	if item.IsOpen() {
		return refuse(CodeWrongPhase, "It is on the list already", "%s is %s, not CLOSED", item.Ref, item.Phase)
	}

	if err := c.editItem(ctx, item, a, func(item *Item) error {
		item.reopen()

		return nil
	}); err != nil {
		return err
	}

	return c.placeReopened(ctx, item)
}

func (i *Item) reopen() {
	i.Phase = PhaseBacklog
	i.Outcome, i.Result, i.ClosedAt = "", "", nil
	i.Holder, i.Delegate, i.ShapedAt = nil, nil, nil
}

// placeReopened gives an item that was just reopened the place a new one gets.
func (c *change) placeReopened(ctx context.Context, item *Item) error {
	c.result.Reopened = true

	_, err := c.Move(ctx, item.Ref, firstPlace(item.Source))

	return err
}

// Move puts an open item elsewhere in the order. The item itself does not
// change, and neither does its generation.
type Move struct {
	Ref string `json:"ref"`
	// One of the three says where: To is "top" or "bottom", and the others name
	// the open item to put it next to.
	To     Position `json:"to,omitempty"`
	Before string   `json:"before,omitempty"`
	After  string   `json:"after,omitempty"`
}

// Name implements Action.
func (*Move) Name() string { return "move" }

func (a *Move) run(ctx context.Context, c *change) error {
	if err := c.allowList("change the order"); err != nil {
		return err
	}

	place, err := a.place()
	if err != nil {
		return err
	}

	item, err := findOpen(ctx, c, a.Ref)
	if err != nil {
		return err
	}

	if place.Anchor != "" {
		if _, anchorErr := findOpen(ctx, c, place.Anchor); anchorErr != nil {
			return anchorErr
		}
	}

	c.result.Item = item

	moved, err := c.Move(ctx, a.Ref, place)
	if err != nil || !moved {
		return err
	}

	return c.log(ctx, a, item)
}

// place reads where to, which exactly one of the three says.
func (a *Move) place() (Place, error) {
	var places []Place

	if a.To != "" {
		if err := checkWord("The place to move to", a.To, PositionTop, PositionBottom); err != nil {
			return Place{}, err
		}

		places = append(places, Place{Position: a.To})
	}

	if a.Before != "" {
		places = append(places, Place{Position: PositionBefore, Anchor: a.Before})
	}

	if a.After != "" {
		places = append(places, Place{Position: PositionAfter, Anchor: a.After})
	}

	if len(places) != 1 || places[0].Anchor == a.Ref {
		return Place{}, refuse(CodeInvalid, "Say to top or bottom, or name another open item to put it before or after",
			"A move needs one place to go")
	}

	return places[0], nil
}

func findOpen(ctx context.Context, c *change, ref string) (*Item, error) {
	item, err := find(ctx, c, ref)
	if err != nil {
		return nil, err
	}

	return item, needOpen(item)
}

// SetLimit says how many items the desk means to have in progress at once.
type SetLimit struct {
	Limit int `json:"limit"`
}

// Name implements Action.
func (*SetLimit) Name() string { return "set-limit" }

func (a *SetLimit) run(ctx context.Context, c *change) error {
	if err := c.allowList("set the limit"); err != nil {
		return err
	}

	if a.Limit < 1 || a.Limit > MaxLimit {
		return refuse(CodeInvalid, "", "The limit is from 1 to %d, not %d", MaxLimit, a.Limit)
	}

	current, err := c.Limit(ctx)
	if err != nil || current == a.Limit {
		return err
	}

	if err := c.SetLimit(ctx, a.Limit); err != nil {
		return err
	}

	return c.log(ctx, a, nil)
}
