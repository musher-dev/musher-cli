package client

import (
	"context"
	"net/http"
)

// Stable route templates for setting a desk up.
const (
	routeDeskDetails  = "/v1/organizations/{org}/desks/{desk}/details"
	routeDeskCharter  = "/v1/organizations/{org}/desks/{desk}/charter"
	routeDeskChannels = "/v1/organizations/{org}/desks/{desk}/channels"
)

// DeskDetails are what a desk is called, what it is for and who answers for it.
type DeskDetails struct {
	Name    string `json:"name"`
	Purpose string `json:"purpose"`
	// SponsorID is the user id of a member.
	SponsorID string `json:"sponsorId"`
	// ReportsTo is a role in words, or "" for none.
	ReportsTo string `json:"reportsTo"`
}

// OpenDeskInput makes a desk. Its handle never changes.
type OpenDeskInput struct {
	Handle    string `json:"handle"`
	Name      string `json:"name"`
	Purpose   string `json:"purpose"`
	SponsorID string `json:"sponsorId"`
	ReportsTo string `json:"reportsTo"`
}

type deskDetailsInput struct {
	Name             string `json:"name"`
	Purpose          string `json:"purpose"`
	SponsorID        string `json:"sponsorId"`
	ReportsTo        string `json:"reportsTo"`
	ExpectedRevision int    `json:"expectedRevision"`
}

type deskCharterInput struct {
	Mission          string   `json:"mission"`
	SuccessCriteria  []string `json:"successCriteria"`
	Owns             string   `json:"owns"`
	DoesNotOwn       string   `json:"doesNotOwn"`
	Priorities       string   `json:"priorities"`
	Never            string   `json:"never"`
	StopsAndAsks     string   `json:"stopsAndAsks"`
	ExpectedRevision int      `json:"expectedRevision"`
}

type deskChannelsInput struct {
	Channels         []DeskChannel `json:"channels"`
	ExpectedRevision int           `json:"expectedRevision"`
}

// OpenDesk makes a desk, with a blank charter.
func (c *Client) OpenDesk(ctx context.Context, orgID string, input *OpenDeskInput) (*Desk, error) {
	desk, _, err := do[Desk](ctx, c, request{
		method: http.MethodPost,
		path:   []string{"v1", "organizations", orgID, "desks"},
		body:   input,
		op:     routeOrgDesks,
	})

	return desk, err
}

// ChangeDeskDetails replaces the details of a desk that is still at a revision.
func (c *Client) ChangeDeskDetails(ctx context.Context, orgID, deskID string, revision int, details *DeskDetails) (*Desk, error) {
	return c.changeDesk(ctx, orgID, deskID, "details", routeDeskDetails, deskDetailsInput{
		Name: details.Name, Purpose: details.Purpose, SponsorID: details.SponsorID, ReportsTo: details.ReportsTo,
		ExpectedRevision: revision,
	})
}

// ChangeDeskCharter replaces the charter of a desk that is still at a revision, every part of it.
func (c *Client) ChangeDeskCharter(ctx context.Context, orgID, deskID string, revision int, charter *DeskCharter) (*Desk, error) {
	return c.changeDesk(ctx, orgID, deskID, "charter", routeDeskCharter, deskCharterInput{
		Mission: charter.Mission, SuccessCriteria: charter.SuccessCriteria, Owns: charter.Owns, DoesNotOwn: charter.DoesNotOwn,
		Priorities: charter.Priorities, Never: charter.Never, StopsAndAsks: charter.StopsAndAsks,
		ExpectedRevision: revision,
	})
}

// ChangeDeskChannels replaces the channels of a desk that is still at a revision.
func (c *Client) ChangeDeskChannels(ctx context.Context, orgID, deskID string, revision int, channels []DeskChannel) (*Desk, error) {
	return c.changeDesk(ctx, orgID, deskID, "channels", routeDeskChannels, deskChannelsInput{channels, revision})
}

func (c *Client) changeDesk(ctx context.Context, orgID, deskID, part, route string, body any) (*Desk, error) {
	desk, _, err := do[Desk](ctx, c, request{
		method: http.MethodPut,
		path:   []string{"v1", "organizations", orgID, "desks", deskID, part},
		body:   body,
		op:     route,
	})

	return desk, err
}
