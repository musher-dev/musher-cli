package client

import (
	"context"
	"net/http"

	"github.com/musher-dev/musher-cli/internal/healthreport"
)

// routeOwnHealthReport is the stable route template of the report an agent sends
// about itself.
const routeOwnHealthReport = "/v1/organizations/{org}/agents/mine/health-report"

// ReportAgentHealth says how the agent that calls is, in place of its last report.
// It is tried once: whoever reports does so again soon, with something newer.
func (c *Client) ReportAgentHealth(
	ctx context.Context, orgID string, report *healthreport.AgentHealthReport,
) (*healthreport.AgentHealthReceipt, error) {
	receipt, _, err := do[healthreport.AgentHealthReceipt](ctx, c, request{
		method: http.MethodPut,
		path:   []string{"v1", "organizations", orgID, "agents", "mine", "health-report"},
		body:   report,
		op:     routeOwnHealthReport,
		once:   true,
	})

	return receipt, err
}

// Stable route templates for who a credential is and who let it in.
const (
	routeOrgAgents  = "/v1/organizations/{org}/agents"
	routeOrgMembers = "/v1/organizations/{org}/members"
	routeOrgRole    = "/v1/organizations/{org}/roles/{role}"
)

// Agent is one agent of an organization. IsCaller marks the one this credential
// acts as. An API that does not know agents that sign themselves in sends neither
// it nor the connections.
type Agent struct {
	ID string `json:"id"`
	// Slug is the metadata.slug of the agent's spec, which never changes, or "" for an
	// agent that has none yet.
	Slug        string            `json:"slug,omitempty"`
	DisplayName string            `json:"displayName"`
	Title       string            `json:"title"`
	IsCaller    bool              `json:"isCaller"`
	Connections []AgentConnection `json:"connections"`
	// ConnectionStatus is AgentConnected while one of the connections lets the agent in, and
	// "" for an agent that nobody signed in.
	ConnectionStatus string `json:"connectionStatus,omitempty"`
	// RunsOnHostedAgentID is the hosted agent it runs on, or "" for a self-hosted one.
	RunsOnHostedAgentID string `json:"runsOnHostedAgentId,omitempty"`
	// Reporting is null for an agent that Musher runs, and where reports are switched off.
	Reporting *AgentReporting `json:"reporting"`
}

// AgentReporting is whether a self-hosted agent says how it is. One that does
// not may still be working.
type AgentReporting struct {
	Status         string  `json:"status"`
	LastReportedAt APITime `json:"lastReportedAt"`
}

// AgentConnection is one sign-in that a member approved for an agent.
type AgentConnection struct {
	ApprovedByUserID string `json:"approvedByUserId"`
	// RoleID is the most the agent can do through it.
	RoleID string `json:"roleId"`
	// ClientName is what the program that signed in calls itself, if anything.
	ClientName  string `json:"clientName,omitempty"`
	IsConnected bool   `json:"isConnected"`
}

// Member is a person in an organization.
type Member struct {
	UserID      string `json:"userId"`
	DisplayName string `json:"displayName,omitempty"`
	Email       string `json:"email"`
}

// Role is a named set of permissions in an organization.
type Role struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ListAgents returns one page of the organization's agents.
func (c *Client) ListAgents(ctx context.Context, orgID string, limit int, cursor string) (*Page[Agent], error) {
	page, _, err := do[Page[Agent]](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "organizations", orgID, "agents"},
		query:  pageQuery(limit, cursor),
		op:     routeOrgAgents,
	})

	return page, err
}

// AddAgentInput is an agent that the organization does not have yet.
type AddAgentInput struct {
	DisplayName string `json:"displayName"`
	Title       string `json:"title"`
}

// AddAgent adds an agent that runs nowhere yet. It has no slug until its spec gives it one.
func (c *Client) AddAgent(ctx context.Context, orgID string, input AddAgentInput) (*Agent, error) {
	agent, _, err := do[Agent](ctx, c, request{
		method: http.MethodPost,
		path:   []string{"v1", "organizations", orgID, "agents"},
		body:   input,
		op:     routeOrgAgents,
	})

	return agent, err
}

// ListMembers returns one page of the organization's members.
func (c *Client) ListMembers(ctx context.Context, orgID string, limit int, cursor string) (*Page[Member], error) {
	page, _, err := do[Page[Member]](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "organizations", orgID, "members"},
		query:  pageQuery(limit, cursor),
		op:     routeOrgMembers,
	})

	return page, err
}

// GetRole reads one of the organization's roles by id.
func (c *Client) GetRole(ctx context.Context, orgID, roleID string) (*Role, error) {
	role, _, err := do[Role](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "organizations", orgID, "roles", roleID},
		op:     routeOrgRole,
	})

	return role, err
}
