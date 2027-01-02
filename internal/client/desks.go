package client

import (
	"context"
	"net/http"
)

// Stable route templates for the desk operations.
const (
	routeOrgDesks      = "/v1/organizations/{org}/desks"
	routeDesk          = "/v1/organizations/{org}/desks/{desk}"
	routeHeldDesk      = "/v1/organizations/{org}/desks/{desk}/document"
	routeDeskStaffings = "/v1/organizations/{org}/desks/{desk}/staffings"
	routeStaffingEnd   = "/v1/organizations/{org}/desks/{desk}/staffings/{id}:end"
	routeOwnStaffings  = "/v1/organizations/{org}/desk-staffings/mine"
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
	// SponsorID is the member who answers for the desk.
	SponsorID string `json:"sponsorId"`
	// ReportsTo is a role in words, or "" for none.
	ReportsTo string `json:"reportsTo,omitempty"`
	// Revision counts the changes of the desk.
	Revision int `json:"revision"`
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
	ID     string `json:"id"`
	DeskID string `json:"deskId"`
	// AgentID is the agent that staffs it, or "" when a member does.
	AgentID   string  `json:"agentId,omitempty"`
	Phase     string  `json:"phase"`
	Trust     string  `json:"trust"`
	StaffedAt APITime `json:"staffedAt"`
	// DoneThrough is what the work is done through, as whoever staffs it said.
	DoneThrough string `json:"doneThrough,omitempty"`
}

// HeldDesk is a desk that the caller staffs, written out for them.
type HeldDesk struct {
	DeskID  string `json:"deskId"`
	Handle  string `json:"handle"`
	Name    string `json:"name"`
	Purpose string `json:"purpose"`
	// Charter is one Markdown text, or "" for a desk that states none.
	Charter string `json:"charter"`
}

// staffDeskInput staffs a desk. It names no agent, which makes the caller the
// one who staffs it.
type staffDeskInput struct {
	Trust       string `json:"trust"`
	DoneThrough string `json:"doneThrough,omitempty"`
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

// ReadHeldDesk reads a desk that the caller staffs. It needs no permission, and any other
// desk is not found.
func (c *Client) ReadHeldDesk(ctx context.Context, orgID, deskID string) (*HeldDesk, error) {
	desk, _, err := do[HeldDesk](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "organizations", orgID, "desks", deskID, "document"},
		op:     routeHeldDesk,
	})

	return desk, err
}

// StaffDesk staffs a desk with the caller. doneThrough may be blank.
func (c *Client) StaffDesk(ctx context.Context, orgID, deskID, doneThrough string) (*Staffing, error) {
	staffing, _, err := do[Staffing](ctx, c, request{
		method: http.MethodPost,
		path:   []string{"v1", "organizations", orgID, "desks", deskID, "staffings"},
		body:   staffDeskInput{Trust: TrustPropose, DoneThrough: doneThrough},
		op:     routeDeskStaffings,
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
		method: http.MethodPost,
		path:   []string{"v1", "organizations", orgID, "desks", deskID, "staffings", staffingID + ":end"},
		op:     routeStaffingEnd,
	})

	return staffing, err
}
