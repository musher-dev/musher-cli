package client

import (
	"context"
	"encoding/json"
	"net/http"

	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
)

// Stable route templates for the desk operations.
const (
	routeOrgDesks      = "/v1/organizations/{org}/desks"
	routeDesk          = "/v1/organizations/{org}/desks/{desk}"
	routeDeskStaffings = "/v1/organizations/{org}/desks/{desk}/staffings"
	routeStaffingEnd   = "/v1/organizations/{org}/desks/{desk}/staffings/{id}:end"
	routeOwnStaffings  = "/v1/organizations/{org}/desk-staffings/mine"
	routeDeskWork      = "/v1/organizations/{org}/desks/{desk}/work"
	routeDeskWorkOne   = "/v1/organizations/{org}/desks/{desk}/work/{id}"
	routeDeskWorkEnd   = "/v1/organizations/{org}/desks/{desk}/work/{id}:end"
	routeWorkChecks    = "/v1/organizations/{org}/desks/{desk}/work/{id}/checks"
	routeWorkCheckMeet = "/v1/organizations/{org}/desks/{desk}/work/{id}/checks/{check}:meet"
	routeWorkCheckDrop = "/v1/organizations/{org}/desks/{desk}/work/{id}/checks/{check}:drop"
)

// The states a work record can be in.
const (
	WorkShaping    = "SHAPING"
	WorkShaped     = "SHAPED"
	WorkInProgress = "IN_PROGRESS"
	WorkDone       = "DONE"
	WorkUnfinished = "UNFINISHED"
)

// The states a check on work can be in.
const (
	CheckOpen    = "OPEN"
	CheckMet     = "MET"
	CheckDropped = "DROPPED"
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
	// DoneThrough is what the work is done through, as whoever staffs it said.
	DoneThrough string `json:"doneThrough,omitempty"`
}

// WorkLink is where a piece of work, or something about it, lives.
type WorkLink struct {
	Label   string `json:"label"`
	Address string `json:"address"`
}

// WorkCheck is one sentence that says when a piece of work is done, as the
// desk's staff report it.
type WorkCheck struct {
	ID             string `json:"id"`
	Sentence       string `json:"sentence"`
	Status         string `json:"status"`
	HowChecked     string `json:"howChecked,omitempty"`
	EvidenceLink   string `json:"evidenceLink,omitempty"`
	DroppedBecause string `json:"droppedBecause,omitempty"`
}

// WorkRecord is one piece of work at a desk, as its staff reported it. TakenAt
// is zero while nobody has taken it. Checks is nil from a platform that does not
// keep checks yet.
type WorkRecord struct {
	ID               string      `json:"id"`
	DeskID           string      `json:"deskId"`
	Title            string      `json:"title"`
	Links            []WorkLink  `json:"links"`
	Checks           []WorkCheck `json:"checks"`
	Phase            string      `json:"phase"`
	UnfinishedReason string      `json:"unfinishedReason,omitempty"`
	Summary          string      `json:"summary,omitempty"`
	ResultLinks      []string    `json:"resultLinks"`
	TakenAt          APITime     `json:"takenAt,omitzero"`
	EndedAt          APITime     `json:"endedAt,omitzero"`
}

// UnmarshalJSON also reads the record of a platform from before links and
// checks, which has one workLink. The CLI ships before that platform is replaced.
func (r *WorkRecord) UnmarshalJSON(data []byte) error {
	type plain WorkRecord

	var before struct {
		WorkLink string `json:"workLink"`
	}

	if err := json.Unmarshal(data, (*plain)(r)); err != nil {
		return repoerrors.Errorf("read a work record: %w", err)
	}

	if err := json.Unmarshal(data, &before); err != nil {
		return repoerrors.Errorf("read a work record's link: %w", err)
	}

	if r.Links == nil && before.WorkLink != "" {
		r.Links = []WorkLink{{Label: "Where the work lives", Address: before.WorkLink}}
	}

	return nil
}

// staffDeskInput staffs a desk. It names no agent, which makes the caller the
// one who staffs it.
type staffDeskInput struct {
	Trust       string `json:"trust"`
	DoneThrough string `json:"doneThrough,omitempty"`
}

// TakeWorkInput names a piece of work and where it lives.
type TakeWorkInput struct {
	Title    string `json:"title"`
	WorkLink string `json:"workLink,omitempty"`
}

// addWorkCheckInput says what must be true for the work to be done.
type addWorkCheckInput struct {
	Sentence string `json:"sentence"`
}

// MeetWorkCheckInput says how a check was found to be met. One of the two is
// needed.
type MeetWorkCheckInput struct {
	HowChecked   string `json:"howChecked,omitempty"`
	EvidenceLink string `json:"evidenceLink,omitempty"`
}

// dropWorkCheckInput says why a check no longer applies.
type dropWorkCheckInput struct {
	Reason string `json:"reason"`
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
func (c *Client) TakeWork(
	ctx context.Context, orgID, deskID string, input TakeWorkInput,
) (*WorkRecord, error) {
	record, _, err := do[WorkRecord](ctx, c, request{
		method: http.MethodPost,
		path:   []string{"v1", "organizations", orgID, "desks", deskID, "work"},
		body:   input,
		op:     routeDeskWork,
	})

	return record, err
}

// EndWork ends a piece of work the caller took.
func (c *Client) EndWork(
	ctx context.Context, orgID, deskID, workID string, input *EndWorkInput,
) (*WorkRecord, error) {
	record, _, err := do[WorkRecord](ctx, c, request{
		method: http.MethodPost,
		path:   []string{"v1", "organizations", orgID, "desks", deskID, "work", workID + ":end"},
		body:   input,
		op:     routeDeskWorkEnd,
	})

	return record, err
}

// GetWork reads one piece of a desk's work, with its checks.
func (c *Client) GetWork(ctx context.Context, orgID, deskID, workID string) (*WorkRecord, error) {
	record, _, err := do[WorkRecord](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "organizations", orgID, "desks", deskID, "work", workID},
		op:     routeDeskWorkOne,
	})

	return record, err
}

// AddWorkCheck adds a check to a piece of work. The answer has it last.
func (c *Client) AddWorkCheck(ctx context.Context, orgID, deskID, workID, sentence string) (*WorkRecord, error) {
	record, _, err := do[WorkRecord](ctx, c, request{
		method: http.MethodPost,
		path:   []string{"v1", "organizations", orgID, "desks", deskID, "work", workID, "checks"},
		body:   addWorkCheckInput{Sentence: sentence},
		op:     routeWorkChecks,
	})

	return record, err
}

// MeetWorkCheck says that a check is met.
func (c *Client) MeetWorkCheck(
	ctx context.Context, orgID, deskID, workID, checkID string, input MeetWorkCheckInput,
) (*WorkRecord, error) {
	record, _, err := do[WorkRecord](ctx, c, request{
		method: http.MethodPost,
		path:   []string{"v1", "organizations", orgID, "desks", deskID, "work", workID, "checks", checkID + ":meet"},
		body:   input,
		op:     routeWorkCheckMeet,
	})

	return record, err
}

// DropWorkCheck says why a check no longer applies.
func (c *Client) DropWorkCheck(
	ctx context.Context, orgID, deskID, workID, checkID, reason string,
) (*WorkRecord, error) {
	record, _, err := do[WorkRecord](ctx, c, request{
		method: http.MethodPost,
		path:   []string{"v1", "organizations", orgID, "desks", deskID, "work", workID, "checks", checkID + ":drop"},
		body:   dropWorkCheckInput{Reason: reason},
		op:     routeWorkCheckDrop,
	})

	return record, err
}
