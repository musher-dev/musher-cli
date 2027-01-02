package client

import (
	"context"
	"net/http"

	"github.com/musher-dev/musher-cli/internal/healthreport"
)

// Stable route templates for how an agent is and what it does.
const (
	routeAgentHealth   = "/v1/organizations/{org}/agents/{agent}/health-report"
	routeAgentStaffing = "/v1/organizations/{org}/desks/staffed-by/{agent}"
	routeHostedAgents  = "/v1/organizations/{org}/hosted-agents"
)

// Whether an agent reports how it is, and whether it can sign in.
const (
	AgentReports       = "REPORTING"
	AgentReportsNoMore = "NOT_REPORTING"
	AgentNeverReported = "NEVER_REPORTED"

	AgentConnected = "CONNECTED"
)

// Where a hosted agent stands, and whether it can answer.
const (
	HostedRunning = "RUNNING"
	HostedStopped = "STOPPED"
	HostedFailed  = "FAILED"
	HostedRetired = "RETIRED"

	HostedReady    = "READY"
	HostedNotReady = "NOT_READY"
)

// HostedAgent is what Musher keeps running for an agent, or for one person.
type HostedAgent struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
	// BacksTeammateID is the agent it runs as, or "" for one that is nobody's.
	BacksTeammateID string `json:"backsTeammateId,omitempty"`
	// Personal marks the own agent of the member who commissioned it.
	Personal     bool   `json:"personal"`
	DeploymentID string `json:"deploymentId"`
	Phase        string `json:"phase"`
	// StopReason is "" unless it is stopped.
	StopReason string `json:"stopReason,omitempty"`
	// Readiness is null unless it is running, and the next two unless it is starting.
	Readiness *HostedAgentNote `json:"readiness"`
	Progress  *HostedAgentStep `json:"progress"`
	Attention *HostedAgentStep `json:"attention"`
	CreatedAt APITime          `json:"createdAt"`

	Template HostedAgentTemplateRef `json:"template"`
	Harness  HostedAgentHarness     `json:"harness"`
	Model    HostedAgentModelRef    `json:"model"`
	// SpendCapMicros is what its model calls may cost in a month, in millionths of a dollar.
	SpendCapMicros int64 `json:"spendCapMicros"`
}

// HostedAgentTemplateRef is the template a hosted agent was made from.
type HostedAgentTemplateRef struct {
	Slug     string `json:"slug"`
	Name     string `json:"name"`
	Revision int    `json:"revision"`
}

// HostedAgentHarness is the program that runs a hosted agent, under its maker's name.
type HostedAgentHarness struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// HostedAgentModelRef is a model by what requests call it, and by what people do.
type HostedAgentModelRef struct {
	Name        string `json:"name"`
	DisplayName string `json:"displayName"`
}

// HostedAgentNote is whether a running hosted agent can answer, with a sentence on why.
type HostedAgentNote struct {
	Status  string  `json:"status"`
	Message string  `json:"message"`
	Since   APITime `json:"since"`
}

// HostedAgentStep is a sentence about a hosted agent that is starting.
type HostedAgentStep struct {
	Reason  string  `json:"reason"`
	Message string  `json:"message"`
	Since   APITime `json:"since"`
}

// hostedAgentPage is a page of hosted agents as the API spells it. Another one follows
// when it has a cursor.
type hostedAgentPage struct {
	HostedAgents []HostedAgent `json:"hostedAgents"`
	Meta         struct {
		NextCursor string `json:"nextCursor"`
	} `json:"meta"`
}

// AgentHealth is the last report of a self-hosted agent. Once it reports no more,
// all of it but Reporting is how the agent was.
type AgentHealth struct {
	Reporting  AgentReporting            `json:"reporting"`
	Harness    healthreport.AgentHarness `json:"harness"`
	Working    healthreport.AgentWorking `json:"working"`
	Conditions []AgentHealthCheck        `json:"conditions"`
	ObservedAt APITime                   `json:"observedAt"`
}

// AgentHealthCheck is an AgentCondition with Musher's own sentence about it.
type AgentHealthCheck struct {
	healthreport.AgentCondition

	Message string `json:"message"`
}

// ListHostedAgents returns one page of the organization's hosted agents that are not
// retired. A caller sees only those it may.
func (c *Client) ListHostedAgents(ctx context.Context, orgID string, limit int, cursor string) (*Page[HostedAgent], error) {
	page, _, err := do[hostedAgentPage](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "organizations", orgID, "hosted-agents"},
		query:  pageQuery(limit, cursor),
		op:     routeHostedAgents,
	})
	if err != nil {
		return nil, err
	}

	return &Page[HostedAgent]{
		Data: page.HostedAgents,
		Meta: PageMeta{HasMore: page.Meta.NextCursor != "", NextCursor: page.Meta.NextCursor},
	}, nil
}

// GetAgentHealth reads the last report of an agent. It is a 404 for one that never
// reported, and for one that Musher runs.
func (c *Client) GetAgentHealth(ctx context.Context, orgID, agentID string) (*AgentHealth, error) {
	health, _, err := do[AgentHealth](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "organizations", orgID, "agents", agentID, "health-report"},
		op:     routeAgentHealth,
	})

	return health, err
}

// GetAgentStaffing reads which desk an agent staffs. It is a 404 when it staffs none.
func (c *Client) GetAgentStaffing(ctx context.Context, orgID, agentID string) (*Staffing, error) {
	staffing, _, err := do[Staffing](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "organizations", orgID, "desks", "staffed-by", agentID},
		op:     routeAgentStaffing,
	})

	return staffing, err
}
