package client

import (
	"context"
	"net/http"
)

// routeOwnHealthReport is the stable route template of the report an agent sends
// about itself.
const routeOwnHealthReport = "/v1/organizations/{org}/agents/mine/health-report"

// The words of an agent health report. It has no others: a report never holds
// text that somebody wrote.
const (
	// These are the kinds of the harnesses this CLI reads.
	HarnessClaudeCode = "CLAUDE_CODE"
	HarnessCodex      = "CODEX"
	// HarnessOpenClaw is one that the platform takes no reports of yet.
	HarnessOpenClaw = "OPENCLAW"
	// HarnessHermes is another.
	HarnessHermes = "HERMES"

	SystemLinux   = "LINUX"
	SystemMacOS   = "MACOS"
	SystemWindows = "WINDOWS"

	AgentWorks   = "WORKING"
	AgentWaits   = "WAITING"
	AgentIdle    = "IDLE"
	AgentUnknown = "UNKNOWN"

	// A condition is true when all is well.
	ConditionTrue    = "TRUE"
	ConditionFalse   = "FALSE"
	ConditionUnknown = "UNKNOWN"
)

// What the conditions of an agent health report are about.
const (
	HarnessReady     = "HARNESS_READY"
	HarnessSignedIn  = "HARNESS_SIGNED_IN"
	WithinUsageLimit = "WITHIN_USAGE_LIMIT"
	MachineHealthy   = "MACHINE_HEALTHY"
	ChannelConnected = "CHANNEL_CONNECTED"
	WorkBackedUp     = "WORK_BACKED_UP"
)

// Why a condition of an agent health report is false.
const (
	ReasonNotInstalled  = "NotInstalled"
	ReasonNotAnswering  = "NotAnswering"
	ReasonSignedOut     = "SignedOut"
	ReasonSignInExpired = "SignInExpired"
	ReasonLimitReached  = "LimitReached"
	ReasonDiskLow       = "DiskLow"
	ReasonMemoryLow     = "MemoryLow"
	ReasonDisconnected  = "Disconnected"
	ReasonOverdue       = "Overdue"
)

// TakesReportsOf reports whether the platform takes a report from an agent on a kind of
// harness. It refuses the whole report for a kind it does not have. contract_test.go holds
// this to the released API, so a kind joins here with the contract that has it.
func TakesReportsOf(kind string) bool {
	return kind == HarnessClaudeCode || kind == HarnessCodex
}

// AgentHealthReport is how an agent that runs elsewhere is, as the CLI beside it
// last read it. A time that is not known is null.
type AgentHealthReport struct {
	Reporter   AgentReporter    `json:"reporter"`
	Harness    AgentHarness     `json:"harness"`
	Working    AgentWorking     `json:"working"`
	Conditions []AgentCondition `json:"conditions"`
	// Computer is null when nothing was read of it.
	Computer   *AgentComputer `json:"computer"`
	ObservedAt APITime        `json:"observedAt"`
}

// The most of each that the platform takes. It refuses the whole report for a figure
// above, and for more in use than there is.
const (
	AgentMostVCPUs = 4096
	AgentMostBytes = 1 << 50
)

// AgentComputer is how much the agent has of its computer, and uses. What was not read
// is null.
type AgentComputer struct {
	VCPUs            *float64 `json:"vcpus"`
	CPUUsedPercent   *float64 `json:"cpuUsedPercent"`
	MemoryTotalBytes *int64   `json:"memoryTotalBytes"`
	MemoryUsedBytes  *int64   `json:"memoryUsedBytes"`
	DiskTotalBytes   *int64   `json:"diskTotalBytes"`
	DiskUsedBytes    *int64   `json:"diskUsedBytes"`
}

// AgentReporter is the running copy of this CLI that reports.
type AgentReporter struct {
	ReporterID      string  `json:"reporterId"`
	StartedAt       APITime `json:"startedAt"`
	Version         string  `json:"version"`
	OperatingSystem string  `json:"operatingSystem"`
}

// AgentHarness is the program that runs the agent's conversations.
type AgentHarness struct {
	Kind string `json:"kind"`
	// Version is null when the harness did not say.
	Version         *string `json:"version"`
	SignInExpiresAt APITime `json:"signInExpiresAt"`
}

// AgentWorking is what the agent's conversations are doing, taken together.
type AgentWorking struct {
	State                string  `json:"state"`
	Since                APITime `json:"since"`
	ConversationsWorking int     `json:"conversationsWorking"`
	ConversationsWaiting int     `json:"conversationsWaiting"`
	ConversationsIdle    int     `json:"conversationsIdle"`
}

// AgentCondition is one thing that was checked beside the agent.
type AgentCondition struct {
	Type   string `json:"type"`
	Status string `json:"status"`
	// Reason is null unless Status is ConditionFalse, and may be null then too.
	Reason   *string `json:"reason"`
	Since    APITime `json:"since"`
	ResetsAt APITime `json:"resetsAt"`
}

// AgentHealthReceipt says how long a report stands, and when to send the next.
type AgentHealthReceipt struct {
	InForceUntil           APITime `json:"inForceUntil"`
	NextReportAfterSeconds int     `json:"nextReportAfterSeconds"`
}

// ReportAgentHealth says how the agent that calls is, in place of its last report.
// It is tried once: whoever reports does so again soon, with something newer.
func (c *Client) ReportAgentHealth(
	ctx context.Context, orgID string, report *AgentHealthReport,
) (*AgentHealthReceipt, error) {
	receipt, _, err := do[AgentHealthReceipt](ctx, c, request{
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
	// RunsOnHostedAgentID is the hosted agent it runs on, or "" for one that runs elsewhere.
	RunsOnHostedAgentID string `json:"runsOnHostedAgentId,omitempty"`
	// Reporting is null for an agent that Musher runs, and where reports are switched off.
	Reporting *AgentReporting `json:"reporting"`
}

// AgentReporting is whether an agent that runs elsewhere says how it is. One that does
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
