// Package deskwork is a desk's work: one ordered worklist of work items, and the
// actions agents change it with.
//
// Service holds every rule and every refusal. The MCP server, the commands and
// the tests all go through it, so none of them can disagree about what is
// allowed. It works on this machine only: nothing here reaches the network.
package deskwork

import "time"

// Phase is where an item stands.
type Phase string

// The phases of an item. Blocked is not one of them: see Item.Blocks.
const (
	PhaseBacklog    Phase = "BACKLOG"
	PhaseReady      Phase = "READY"
	PhaseInProgress Phase = "IN_PROGRESS"
	PhaseClosed     Phase = "CLOSED"
)

// Outcome is how a closed item ended.
type Outcome string

// The outcomes of a closed item.
const (
	OutcomeCompleted  Outcome = "COMPLETED"
	OutcomeNotPlanned Outcome = "NOT_PLANNED"
	OutcomeDuplicate  Outcome = "DUPLICATE"
	OutcomeHandedOff  Outcome = "HANDED_OFF"
)

// Priority is what the source says about urgency. It never moves an item that
// is on the list already.
type Priority string

// The priorities of a source.
const (
	PriorityUrgent Priority = "URGENT"
	PriorityHigh   Priority = "HIGH"
	PriorityMedium Priority = "MEDIUM"
	PriorityLow    Priority = "LOW"
)

// SourceState says whether the thing at the source is still open there.
type SourceState string

// The states of a source.
const (
	SourceOpen   SourceState = "OPEN"
	SourceClosed SourceState = "CLOSED"
)

// CheckState is where a "done when" sentence stands.
type CheckState string

// The states of a check.
const (
	CheckOpen    CheckState = "OPEN"
	CheckMet     CheckState = "MET"
	CheckDropped CheckState = "DROPPED"
)

// BlockReason is what an item waits for.
type BlockReason string

// The reasons an item is blocked.
const (
	BlockInput      BlockReason = "INPUT"
	BlockDependency BlockReason = "DEPENDENCY"
	BlockExternal   BlockReason = "EXTERNAL"
)

// Role is what an agent's session may do to a worklist.
type Role string

// The roles of a session.
const (
	RoleCoordinator Role = "COORDINATOR"
	RoleWorker      Role = "WORKER"
	RoleFeeder      Role = "FEEDER"
)

// Party is somebody an item names: its holder, or the worker doing it.
type Party struct {
	Name string `json:"name"`
}

// Actor is who made a change.
type Actor struct {
	Name string `json:"name"`
	Role Role   `json:"role"`
}

// Source is where an item came from. A system and an external ID together name
// one item of a worklist.
type Source struct {
	System     string `json:"system"`
	ExternalID string `json:"externalId"`
	// Title is the source's own title, as it was read. The item's may differ.
	Title    string      `json:"title,omitempty"`
	Link     string      `json:"link,omitempty"`
	Priority Priority    `json:"priority,omitempty"`
	State    SourceState `json:"state,omitempty"`
	// ReadAt is when the source was read. A caller that leaves it out means now.
	ReadAt time.Time `json:"readAt,omitzero"`
}

// Link leads to where details live.
type Link struct {
	Label string `json:"label,omitempty"`
	Link  string `json:"link"`
}

// Check is one sentence that says when the item is done.
type Check struct {
	ID           string     `json:"id"`
	Sentence     string     `json:"sentence"`
	State        CheckState `json:"state"`
	Evidence     string     `json:"evidence,omitempty"`
	EvidenceLink string     `json:"evidenceLink,omitempty"`
	Reason       string     `json:"reason,omitempty"`
}

// Block is something an item waits for. It changes neither the item's phase nor
// its position.
type Block struct {
	ID     string      `json:"id"`
	Reason BlockReason `json:"reason"`
	Note   string      `json:"note"`
	Link   string      `json:"link,omitempty"`
	Item   string      `json:"item,omitempty"`
	Since  time.Time   `json:"since"`
}

// Item is one piece of work: a summary, and links to where its details live.
type Item struct {
	ID         string     `json:"id"`
	Ref        string     `json:"ref"`
	Title      string     `json:"title"`
	Summary    string     `json:"summary,omitempty"`
	Phase      Phase      `json:"phase"`
	Outcome    Outcome    `json:"outcome,omitempty"`
	Result     string     `json:"result,omitempty"`
	Source     *Source    `json:"source,omitempty"`
	Links      []Link     `json:"links,omitempty"`
	Checks     []Check    `json:"checks,omitempty"`
	Blocks     []Block    `json:"blocks,omitempty"`
	Standing   string     `json:"standing,omitempty"`
	Notes      string     `json:"notes,omitempty"`
	Holder     *Party     `json:"holder,omitempty"`
	Delegate   *Party     `json:"delegate,omitempty"`
	AddedBy    Actor      `json:"addedBy"`
	AddedAt    time.Time  `json:"addedAt"`
	UpdatedAt  time.Time  `json:"updatedAt"`
	ShapedAt   *time.Time `json:"shapedAt,omitempty"`
	StartedAt  *time.Time `json:"startedAt,omitempty"`
	ClosedAt   *time.Time `json:"closedAt,omitempty"`
	Generation int        `json:"generation"`
}

// IsOpen reports whether the item still has a position on the list.
func (i *Item) IsOpen() bool { return i.Phase != PhaseClosed }

// OpenChecks counts the checks that are neither met nor dropped.
func (i *Item) OpenChecks() int {
	open := 0

	for index := range i.Checks {
		if i.Checks[index].State == CheckOpen {
			open++
		}
	}

	return open
}

// NeedsInput reports whether the item waits for a person's answer.
func (i *Item) NeedsInput() bool {
	for index := range i.Blocks {
		if i.Blocks[index].Reason == BlockInput {
			return true
		}
	}

	return false
}

// Worklist is a desk's one ordered list: open items in order, then closed ones,
// the newest first.
type Worklist struct {
	Desk  string `json:"desk"`
	Items []Item `json:"items"`
	// Limit is how many items the desk means to have in progress at once. Going
	// over it warns and never refuses.
	Limit int `json:"limit,omitempty"`
}

// Count is how many items are in a phase.
func (l *Worklist) Count(phase Phase) int {
	count := 0

	for index := range l.Items {
		if l.Items[index].Phase == phase {
			count++
		}
	}

	return count
}

// Next is the item that comes next: the first READY one that nothing blocks.
func (l *Worklist) Next() (item *Item, found bool) {
	for index := range l.Items {
		if candidate := &l.Items[index]; candidate.Phase == PhaseReady && len(candidate.Blocks) == 0 {
			return candidate, true
		}
	}

	return nil, false
}
