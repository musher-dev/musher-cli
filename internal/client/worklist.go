package client

import (
	"context"
	"net/http"
)

// Stable route templates for a desk's worklist.
const (
	routeWorklist      = "/v1/organizations/{org}/desks/{desk}/worklist"
	routeWorkItem      = "/v1/organizations/{org}/desks/{desk}/worklist/{ref}"
	routeWorkItemTake  = "/v1/organizations/{org}/desks/{desk}/worklist/{ref}:take"
	routeWorkItemClose = "/v1/organizations/{org}/desks/{desk}/worklist/{ref}:close"
)

// The phases of a work item.
const (
	WorkBacklog    = "BACKLOG"
	WorkReady      = "READY"
	WorkInProgress = "IN_PROGRESS"
	WorkClosed     = "CLOSED"
)

// How a closed work item ended.
const (
	OutcomeCompleted  = "COMPLETED"
	OutcomeNotPlanned = "NOT_PLANNED"
	OutcomeDuplicate  = "DUPLICATE"
	OutcomeHandedOff  = "HANDED_OFF"
)

// The states of a check.
const (
	CheckOpen    = "OPEN"
	CheckMet     = "MET"
	CheckDropped = "DROPPED"
)

// Why a worklist refuses an action: the refusal of a work-item-refused problem.
const (
	RefusalWrongPhase   = "WRONG_PHASE"
	RefusalAlreadyTaken = "ALREADY_TAKEN"
	RefusalNotHolder    = "NOT_HOLDER"
	RefusalChecksOpen   = "CHECKS_OPEN"
)

// WorkItem is one piece of work on a desk's worklist. The platform keeps what
// whoever staffs the desk says of it, and checks none of it.
type WorkItem struct {
	ID string `json:"id"`
	// Ref is its short name on the worklist, which names it in every path.
	Ref    string `json:"ref"`
	DeskID string `json:"deskId"`
	Title  string `json:"title"`
	Phase  string `json:"phase"`
	// Generation counts every change to what it says.
	Generation int `json:"generation"`
	// Summary is what will be different once it is done.
	Summary string `json:"summary,omitempty"`
	// Standing is where it stands now.
	Standing string          `json:"standing,omitempty"`
	Notes    string          `json:"notes,omitempty"`
	Links    []WorkItemLink  `json:"links"`
	Checks   []WorkItemCheck `json:"checks"`
	Blocks   []WorkItemBlock `json:"blocks"`
	Source   *WorkItemSource `json:"source,omitempty"`
	Holder   *DeskHolder     `json:"holder,omitempty"`
	// Delegate is whom its holder says does it.
	Delegate string `json:"delegate,omitempty"`
	Outcome  string `json:"outcome,omitempty"`
	// Result is what came of it.
	Result string `json:"result,omitempty"`
	// AddedBy is whose credential added it, and AddedAs the part they said they play.
	AddedBy DeskHolder `json:"addedBy,omitzero"`
	AddedAs string     `json:"addedAs"`
	AddedAt APITime    `json:"addedAt,omitzero"`
	// ShapedAt is when it was made ready.
	ShapedAt APITime `json:"shapedAt,omitzero"`
	// StartedAt is when it was first taken.
	StartedAt APITime `json:"startedAt,omitzero"`
	ClosedAt  APITime `json:"closedAt,omitzero"`
	UpdatedAt APITime `json:"updatedAt,omitzero"`
}

// WorkItemLink is one place the details of the work are. The platform takes only
// https links.
type WorkItemLink struct {
	Link  string `json:"link"`
	Label string `json:"label,omitempty"`
}

// WorkItemCheck is one sentence that says when an item is done.
type WorkItemCheck struct {
	ID           string `json:"id"`
	Sentence     string `json:"sentence"`
	State        string `json:"state"`
	Evidence     string `json:"evidence,omitempty"`
	EvidenceLink string `json:"evidenceLink,omitempty"`
	// Reason is why a dropped check is no longer asked for.
	Reason string `json:"reason,omitempty"`
}

// WorkItemBlock is one reason an open item cannot move on.
type WorkItemBlock struct {
	ID     string `json:"id"`
	Reason string `json:"reason"`
	Note   string `json:"note"`
	Link   string `json:"link,omitempty"`
	// Item is the ref of the item that comes first.
	Item  string  `json:"item,omitempty"`
	Since APITime `json:"since,omitzero"`
}

// WorkItemSource is what an item was made from, in the application people use.
type WorkItemSource struct {
	System     string `json:"system"`
	ExternalID string `json:"externalId"`
	Title      string `json:"title,omitempty"`
	Link       string `json:"link,omitempty"`
	Priority   string `json:"priority,omitempty"`
	State      string `json:"state,omitempty"`
	// ReadAt is when it was last read there.
	ReadAt APITime `json:"readAt,omitzero"`
}

// DeskHolder is who holds a piece of work: a member or an agent.
type DeskHolder struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

// AddWorkItemInput is a new item of a worklist.
type AddWorkItemInput struct {
	Title string         `json:"title"`
	Links []WorkItemLink `json:"links,omitempty"`
}

// CloseWorkItemInput says how an item ended.
type CloseWorkItemInput struct {
	Outcome string `json:"outcome"`
	Result  string `json:"result,omitempty"`
}

// workLinksInput replaces the links of an item, and nothing else of it.
type workLinksInput struct {
	Links []WorkItemLink `json:"links,omitempty"`
}

// takeWorkItemInput takes an item for the caller, who names no delegate.
type takeWorkItemInput struct{}

func worklistPath(orgID, deskID string, more ...string) []string {
	return append([]string{"v1", "organizations", orgID, "desks", deskID, "worklist"}, more...)
}

// ListWorkItems returns one page of a desk's worklist: the open items in the
// list's order, then the closed ones, the last closed first. An empty phase asks
// for all of them.
func (c *Client) ListWorkItems(
	ctx context.Context, orgID, deskID, phase string, limit int, cursor string,
) (*Page[WorkItem], error) {
	query := pageQuery(limit, cursor)
	if phase != "" {
		query.Set("phase", phase)
	}

	page, _, err := do[Page[WorkItem]](ctx, c, request{
		method: http.MethodGet,
		path:   worklistPath(orgID, deskID),
		query:  query,
		op:     routeWorklist,
	})

	return page, err
}

// GetWorkItem reads one item by its ref.
func (c *Client) GetWorkItem(ctx context.Context, orgID, deskID, ref string) (*WorkItem, error) {
	item, _, err := do[WorkItem](ctx, c, request{
		method: http.MethodGet,
		path:   worklistPath(orgID, deskID, ref),
		op:     routeWorkItem,
	})

	return item, err
}

// AddWorkItem puts an item on the worklist of a desk the caller staffs. The
// platform answers a key it has seen with what it answered then, for 24 hours.
func (c *Client) AddWorkItem(
	ctx context.Context, orgID, deskID, key string, input AddWorkItemInput,
) (*WorkItem, error) {
	item, _, err := do[WorkItem](ctx, c, request{
		method: http.MethodPost,
		path:   worklistPath(orgID, deskID),
		body:   input,
		op:     routeWorklist,
		key:    key,
	})

	return item, err
}

// TakeWorkItem makes the caller the holder of an open item. Taking an item the
// caller holds already changes nothing.
func (c *Client) TakeWorkItem(ctx context.Context, orgID, deskID, ref string) (*WorkItem, error) {
	item, _, err := do[WorkItem](ctx, c, request{
		method: http.MethodPost,
		path:   worklistPath(orgID, deskID, ref+":take"),
		body:   takeWorkItemInput{},
		op:     routeWorkItemTake,
	})

	return item, err
}

// SetWorkItemLinks gives an open item these links in place of those it has.
func (c *Client) SetWorkItemLinks(
	ctx context.Context, orgID, deskID, ref string, links []WorkItemLink,
) (*WorkItem, error) {
	item, _, err := do[WorkItem](ctx, c, request{
		method: http.MethodPatch,
		path:   worklistPath(orgID, deskID, ref),
		body:   workLinksInput{Links: links},
		op:     routeWorkItem,
	})

	return item, err
}

// CloseWorkItem ends an open item. One in progress is its holder's to close.
func (c *Client) CloseWorkItem(
	ctx context.Context, orgID, deskID, ref string, input CloseWorkItemInput,
) (*WorkItem, error) {
	item, _, err := do[WorkItem](ctx, c, request{
		method: http.MethodPost,
		path:   worklistPath(orgID, deskID, ref+":close"),
		body:   input,
		op:     routeWorkItemClose,
	})

	return item, err
}
