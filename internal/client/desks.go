package client

import (
	"context"
	"net/http"
)

// Stable route templates for the desk operations.
const (
	routeOrgDesks      = "/v1/organizations/{org}/desks"
	routeDesk          = "/v1/organizations/{org}/desks/{desk}"
	routeDeskStaffings = "/v1/organizations/{org}/desks/{desk}/staffings"
	routeStaffingEnd   = "/v1/organizations/{org}/desks/{desk}/staffings/{id}:end"
	routeOwnStaffings  = "/v1/organizations/{org}/desk-staffings/mine"
	routeDeskWork      = "/v1/organizations/{org}/desks/{desk}/work"
	routeDeskWorkEnd   = "/v1/organizations/{org}/desks/{desk}/work/{id}:end"
)

// The states a work record can be in.
const (
	WorkInProgress = "IN_PROGRESS"
	WorkDone       = "DONE"
	WorkUnfinished = "UNFINISHED"
)

// StaffingActive is the phase of a staffing that has not ended.
const StaffingActive = "ACTIVE"

// TrustPropose is the only trust a staffing is declared at: whoever staffs the
// desk proposes, and a person decides.
const TrustPropose = "PROPOSE"

// DeskReadiness says whether a desk can be staffed, and what it lacks.
type DeskReadiness struct {
	Ready   bool     `json:"ready"`
	Missing []string `json:"missing"`
}

// DeskSummary is one desk in a listing.
type DeskSummary struct {
	ID        string        `json:"id"`
	Name      string        `json:"name"`
	Handle    string        `json:"handle"`
	Purpose   string        `json:"purpose"`
	Phase     string        `json:"phase"`
	Readiness DeskReadiness `json:"readiness"`
}

// Desk is a standing area of work, with what whoever staffs it needs to know.
type Desk struct {
	ID                 string              `json:"id"`
	Name               string              `json:"name"`
	Handle             string              `json:"handle"`
	Purpose            string              `json:"purpose"`
	Phase              string              `json:"phase"`
	Readiness          DeskReadiness       `json:"readiness"`
	Charter            DeskCharter         `json:"charter"`
	Channels           []DeskChannel       `json:"channels"`
	AccessRequirements []AccessRequirement `json:"accessRequirements"`
	ConsoleURL         string              `json:"consoleUrl"`
}

// DeskCharter says why the work matters and what staff do and leave alone. Every
// part but the success criteria is text, blank when nobody wrote it.
type DeskCharter struct {
	Mission         string   `json:"mission"`
	SuccessCriteria []string `json:"successCriteria"`
	Owns            string   `json:"owns"`
	DoesNotOwn      string   `json:"doesNotOwn"`
	Priorities      string   `json:"priorities"`
	Never           string   `json:"never"`
	StopsAndAsks    string   `json:"stopsAndAsks"`
}

// DeskChannel is where a desk's work comes from, or where its staff talk.
type DeskChannel struct {
	System  string `json:"system"`
	Name    string `json:"name"`
	Link    string `json:"link"`
	UsedFor string `json:"usedFor"`
}

// AccessRequirement is what the desk's work needs to reach in another system.
type AccessRequirement struct {
	System    string   `json:"system"`
	Resource  string   `json:"resource"`
	Needs     []string `json:"needs"`
	AsksFirst []string `json:"asksFirst"`
	Reason    string   `json:"reason,omitempty"`
}

// Staffing binds whoever does a desk's work to that desk, until it is ended.
type Staffing struct {
	ID        string  `json:"id"`
	DeskID    string  `json:"deskId"`
	Phase     string  `json:"phase"`
	Trust     string  `json:"trust"`
	StaffedAt APITime `json:"staffedAt"`
}

// WorkRecord is one piece of work taken at a desk, as whoever took it
// reported it.
type WorkRecord struct {
	ID               string   `json:"id"`
	DeskID           string   `json:"deskId"`
	Title            string   `json:"title"`
	WorkLink         string   `json:"workLink"`
	Phase            string   `json:"phase"`
	UnfinishedReason string   `json:"unfinishedReason,omitempty"`
	Summary          string   `json:"summary,omitempty"`
	ResultLinks      []string `json:"resultLinks"`
	TakenAt          APITime  `json:"takenAt"`
	EndedAt          APITime  `json:"endedAt,omitzero"`
}

// staffDeskInput staffs a desk. It names no agent, which makes the caller the
// one who staffs it.
type staffDeskInput struct {
	Trust string `json:"trust"`
}

// TakeWorkInput names a piece of work and where it lives.
type TakeWorkInput struct {
	Title    string `json:"title"`
	WorkLink string `json:"workLink"`
}

// EndWorkInput says how a piece of work ended.
type EndWorkInput struct {
	EndsAs           string   `json:"endsAs"`
	UnfinishedReason string   `json:"unfinishedReason,omitempty"`
	Summary          string   `json:"summary,omitempty"`
	ResultLinks      []string `json:"resultLinks,omitempty"`
}

// ListDesks returns one page of the organization's desks.
func (c *Client) ListDesks(
	ctx context.Context, orgID string, limit int, cursor string,
) (*Page[DeskSummary], error) {
	page, _, err := do[Page[DeskSummary]](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "organizations", orgID, "desks"},
		query:  pageQuery(limit, cursor),
		op:     routeOrgDesks,
	})

	return page, err
}

// GetDesk reads one desk by id.
func (c *Client) GetDesk(ctx context.Context, orgID, deskID string) (*Desk, error) {
	desk, _, err := do[Desk](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "organizations", orgID, "desks", deskID},
		op:     routeDesk,
	})

	return desk, err
}

// StaffDesk staffs a desk with the caller.
func (c *Client) StaffDesk(ctx context.Context, orgID, deskID string) (*Staffing, error) {
	staffing, _, err := do[Staffing](ctx, c, request{
		method:     http.MethodPost,
		path:       []string{"v1", "organizations", orgID, "desks", deskID, "staffings"},
		body:       staffDeskInput{Trust: TrustPropose},
		idempotent: true,
		op:         routeDeskStaffings,
	})

	return staffing, err
}

// ListOwnStaffings returns one page of the desks the caller staffs now.
func (c *Client) ListOwnStaffings(
	ctx context.Context, orgID string, limit int, cursor string,
) (*Page[Staffing], error) {
	query := pageQuery(limit, cursor)
	query.Set("phase", StaffingActive)

	page, _, err := do[Page[Staffing]](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "organizations", orgID, "desk-staffings", "mine"},
		query:  query,
		op:     routeOwnStaffings,
	})

	return page, err
}

// EndStaffing ends a staffing for good.
func (c *Client) EndStaffing(ctx context.Context, orgID, deskID, staffingID string) (*Staffing, error) {
	staffing, _, err := do[Staffing](ctx, c, request{
		method:     http.MethodPost,
		path:       []string{"v1", "organizations", orgID, "desks", deskID, "staffings", staffingID + ":end"},
		idempotent: true,
		op:         routeStaffingEnd,
	})

	return staffing, err
}

// ListWork returns one page of a desk's work, in progress first. An empty
// phase asks for all of it.
func (c *Client) ListWork(
	ctx context.Context, orgID, deskID, phase string, limit int, cursor string,
) (*Page[WorkRecord], error) {
	query := pageQuery(limit, cursor)
	if phase != "" {
		query.Set("phase", phase)
	}

	page, _, err := do[Page[WorkRecord]](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "organizations", orgID, "desks", deskID, "work"},
		query:  query,
		op:     routeDeskWork,
	})

	return page, err
}

// TakeWork records that the caller took a piece of work at a desk they staff.
//
// The route requires an Idempotency-Key. One is made per call, so a retry
// inside the call records the work once and running the command again records
// it again.
func (c *Client) TakeWork(
	ctx context.Context, orgID, deskID string, input TakeWorkInput,
) (*WorkRecord, error) {
	record, _, err := do[WorkRecord](ctx, c, request{
		method:     http.MethodPost,
		path:       []string{"v1", "organizations", orgID, "desks", deskID, "work"},
		body:       input,
		idempotent: true,
		op:         routeDeskWork,
	})

	return record, err
}

// EndWork ends a piece of work the caller took.
func (c *Client) EndWork(
	ctx context.Context, orgID, deskID, workID string, input *EndWorkInput,
) (*WorkRecord, error) {
	record, _, err := do[WorkRecord](ctx, c, request{
		method:     http.MethodPost,
		path:       []string{"v1", "organizations", orgID, "desks", deskID, "work", workID + ":end"},
		body:       input,
		idempotent: true,
		op:         routeDeskWorkEnd,
	})

	return record, err
}
