package client

import (
	"context"
	"net/http"
)

// The desk work routes of a platform-api before 52.0.0, which has no worklists.
// Remove this file, and internal/platform/work_records.go, once production runs
// 52.0.0 or later.
const (
	routeWorkRecords   = "/v1/organizations/{org}/desks/{desk}/work"
	routeWorkRecordEnd = "/v1/organizations/{org}/desks/{desk}/work/{id}:end"
)

// WorkRecord is one piece of work taken at a desk.
type WorkRecord struct {
	ID               string      `json:"id"`
	DeskID           string      `json:"deskId"`
	Title            string      `json:"title"`
	WorkLink         string      `json:"workLink"`
	Phase            string      `json:"phase"`
	UnfinishedReason string      `json:"unfinishedReason,omitempty"`
	Summary          string      `json:"summary,omitempty"`
	ResultLinks      []string    `json:"resultLinks"`
	Holder           *DeskHolder `json:"holder,omitempty"`
	TakenAt          APITime     `json:"takenAt"`
	EndedAt          APITime     `json:"endedAt,omitzero"`
}

// TakeWorkRecordInput names a piece of work and where it lives.
type TakeWorkRecordInput struct {
	Title    string `json:"title"`
	WorkLink string `json:"workLink"`
}

// EndWorkRecordInput says how a piece of work ended.
type EndWorkRecordInput struct {
	EndsAs           string   `json:"endsAs"`
	UnfinishedReason string   `json:"unfinishedReason,omitempty"`
	Summary          string   `json:"summary,omitempty"`
	ResultLinks      []string `json:"resultLinks,omitempty"`
}

// ListWorkRecords returns one page of a desk's work, in progress first.
func (c *Client) ListWorkRecords(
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
		op:     routeWorkRecords,
	})

	return page, err
}

// TakeWorkRecord records that the caller took a piece of work.
func (c *Client) TakeWorkRecord(
	ctx context.Context, orgID, deskID string, input TakeWorkRecordInput,
) (*WorkRecord, error) {
	record, _, err := do[WorkRecord](ctx, c, request{
		method: http.MethodPost,
		path:   []string{"v1", "organizations", orgID, "desks", deskID, "work"},
		body:   input,
		op:     routeWorkRecords,
	})

	return record, err
}

// EndWorkRecord ends a piece of work the caller took.
func (c *Client) EndWorkRecord(
	ctx context.Context, orgID, deskID, recordID string, input *EndWorkRecordInput,
) (*WorkRecord, error) {
	record, _, err := do[WorkRecord](ctx, c, request{
		method: http.MethodPost,
		path:   []string{"v1", "organizations", orgID, "desks", deskID, "work", recordID + ":end"},
		body:   input,
		op:     routeWorkRecordEnd,
	})

	return record, err
}
