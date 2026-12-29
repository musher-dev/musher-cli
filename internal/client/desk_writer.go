package client

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"

	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
)

// Stable route templates for the copy of a worklist that its writer keeps itself.
const (
	routeWorklistClaim = "/v1/organizations/{org}/desks/{desk}/worklist:claim"
	routeWorklistSync  = "/v1/organizations/{org}/desks/{desk}/worklist:sync"
)

// The most that one send holds. The platform refuses more.
const (
	MaxSentLines = 200
	MaxSentItems = 100
	MaxSentOrder = 5000
	MaxSentBytes = 1 << 20
)

// Why a writer ended: the endedBecause of a desk-writer-ended problem.
const (
	WriterTakenOver     = "TAKEN_OVER"
	WriterStaffingEnded = "STAFFING_ENDED"
	WriterDeskClosed    = "DESK_CLOSED"
	WriterReleased      = "RELEASED"
)

// DeskWriter is who keeps a desk's worklist itself. The desk then has a copy, and
// the platform refuses every direct change of it.
type DeskWriter struct {
	Number    int        `json:"number"`
	Holder    DeskHolder `json:"holder"`
	ClaimedAt APITime    `json:"claimedAt"`
	// LastSyncedAt is zero until it has sent something.
	LastSyncedAt APITime `json:"lastSyncedAt,omitzero"`
}

// CopiedWorkItem is a work item with the names a writer's own list has for people.
// They are only shown, and prove nothing.
type CopiedWorkItem struct {
	WorkItem

	HeldAs      string `json:"heldAs,omitempty"`
	AddedByName string `json:"addedByName,omitempty"`
}

// CopiedWorklist is one page of a worklist, and its writer if it has one.
type CopiedWorklist struct {
	Page[CopiedWorkItem]

	Writer *DeskWriter `json:"writer,omitempty"`
}

// SentLine names one line of the log a writer keeps.
type SentLine struct {
	Sequence    int64  `json:"sequence"`
	OperationID string `json:"operationId"`
}

// ClaimWorklistInput asks to become the writer of a desk's worklist.
type ClaimWorklistInput struct {
	// ListID is the writer's own list. The same one gets the same number again.
	ListID string `json:"listId"`
	// TakeOverFrom is the number of the writer to replace, or 0.
	TakeOverFrom  int    `json:"takeOverFrom,omitempty"`
	ChangesCursor string `json:"changesCursor,omitempty"`
}

// WorklistClaim is what a writer has to know when it starts.
type WorklistClaim struct {
	Number int `json:"number"`
	// After is the last line the platform applied from the list, or nil.
	After *SentLine `json:"after,omitempty"`
	// Changes are the items the platform returned or closed itself.
	Changes        []CopiedWorkItem `json:"changes"`
	ChangesCursor  string           `json:"changesCursor"`
	HasMoreChanges bool             `json:"hasMoreChanges"`
	// HeldByOthers are the refs of what somebody else has in progress.
	HeldByOthers []string `json:"heldByOthers"`
}

// SyncWorklistInput is the next part of a writer's log.
type SyncWorklistInput struct {
	Number    int            `json:"number"`
	ListID    string         `json:"listId"`
	After     *SentLine      `json:"after,omitempty"`
	Lines     []SentWorkLine `json:"lines,omitempty"`
	WorkItems []SentWorkItem `json:"workItems,omitempty"`
	// Order has the IDs of the open items. Without it the order stays.
	Order []string `json:"order,omitempty"`
	// Limit is how many items the list wants in progress. 0 sets none, so it has to
	// be in each part.
	Limit         int    `json:"limit,omitempty"`
	ChangesCursor string `json:"changesCursor,omitempty"`
}

// SentWorkLine is one action of a writer's log.
type SentWorkLine struct {
	Sequence int64  `json:"sequence"`
	ID       string `json:"id"`
	// ItemID, Ref and Generation are empty for a change of the list itself.
	ItemID     string    `json:"itemId,omitempty"`
	Ref        string    `json:"ref,omitempty"`
	Generation int       `json:"generation,omitempty"`
	Action     string    `json:"action"`
	Arguments  any       `json:"arguments"`
	Actor      WorkActor `json:"actor"`
	At         APITime   `json:"at"`
}

// WorkActor is who the writer's log says did something.
type WorkActor struct {
	Name string `json:"name"`
	Role string `json:"role"`
}

// SentWorkItem is one item that the lines changed, as it is now.
type SentWorkItem struct {
	// Item has the shape the desk specification gives a work item.
	Item any `json:"item"`
	// Reopens is the generation of the closed item to put back, or 0.
	Reopens int `json:"reopens,omitempty"`
}

// WorklistSync is what became of a send.
type WorklistSync struct {
	Number int `json:"number"`
	// Applied is the last line the platform has now, or nil.
	Applied *SentLine        `json:"applied,omitempty"`
	Results []SentItemResult `json:"results"`
	// Changes are the items the platform returned or closed itself.
	Changes        []CopiedWorkItem `json:"changes"`
	ChangesCursor  string           `json:"changesCursor"`
	HasMoreChanges bool             `json:"hasMoreChanges"`
}

// SentItemResult is what became of one item. A refused one stops no other.
type SentItemResult struct {
	// ItemID is the item's as it was sent.
	ItemID string `json:"itemId"`
	// ID, Ref and Generation are the item's on the platform, unless it was refused.
	ID         string `json:"id,omitempty"`
	Ref        string `json:"ref,omitempty"`
	Generation *int   `json:"generation,omitempty"`
	Refused    string `json:"refused,omitempty"`
	Detail     string `json:"detail,omitempty"`
	// Current is a refused item as the platform has it, or nil.
	Current *CopiedWorkItem `json:"current,omitempty"`
}

// EncodeBody writes a request's body. Go would write <, > and & as six bytes each,
// and a send has a limit in bytes.
func EncodeBody(body any) ([]byte, error) {
	var encoded bytes.Buffer

	encoder := json.NewEncoder(&encoded)
	encoder.SetEscapeHTML(false)

	if err := encoder.Encode(body); err != nil {
		return nil, repoerrors.Errorf("encode a request: %w", err)
	}

	return bytes.TrimSuffix(encoded.Bytes(), []byte("\n")), nil
}

// ListCopiedWork returns one page of a desk's worklist with its writer: the open
// items in order, then the closed ones.
func (c *Client) ListCopiedWork(ctx context.Context, orgID, deskID string, limit int, cursor string) (*CopiedWorklist, error) {
	page, _, err := do[CopiedWorklist](ctx, c, request{
		method: http.MethodGet,
		path:   worklistPath(orgID, deskID),
		query:  pageQuery(limit, cursor),
		op:     routeWorklist,
	})

	return page, err
}

// GetCopiedWork reads one item by its ref.
func (c *Client) GetCopiedWork(ctx context.Context, orgID, deskID, ref string) (*CopiedWorkItem, error) {
	item, _, err := do[CopiedWorkItem](ctx, c, request{
		method: http.MethodGet,
		path:   worklistPath(orgID, deskID, ref),
		op:     routeWorkItem,
	})

	return item, err
}

// ClaimWorklist makes the caller's list the writer of a desk's worklist. It can be
// sent again: the same list gets the same answer.
func (c *Client) ClaimWorklist(ctx context.Context, orgID, deskID string, input ClaimWorklistInput) (*WorklistClaim, error) {
	claim, _, err := do[WorklistClaim](ctx, c, request{
		method: http.MethodPost,
		path:   []string{"v1", "organizations", orgID, "desks", deskID, "worklist:claim"},
		body:   input,
		op:     routeWorklistClaim,
		once:   true,
	})

	return claim, err
}

// SyncWorklist sends the next part of a writer's log. The lines say which it is, so
// a part that is sent again changes nothing.
func (c *Client) SyncWorklist(ctx context.Context, orgID, deskID string, input *SyncWorklistInput) (*WorklistSync, error) {
	answer, _, err := do[WorklistSync](ctx, c, request{
		method: http.MethodPost,
		path:   []string{"v1", "organizations", orgID, "desks", deskID, "worklist:sync"},
		body:   input,
		op:     routeWorklistSync,
		once:   true,
	})

	return answer, err
}
