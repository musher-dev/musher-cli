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
	// HarnessClaudeCode is the kind of the one harness this CLI reads.
	HarnessClaudeCode = "CLAUDE_CODE"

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

// AgentHealthReport is how an agent that runs elsewhere is, as the CLI beside it
// last read it. A time that is not known is null.
type AgentHealthReport struct {
	Reporter   AgentReporter    `json:"reporter"`
	Harness    AgentHarness     `json:"harness"`
	Working    AgentWorking     `json:"working"`
	Conditions []AgentCondition `json:"conditions"`
	ObservedAt APITime          `json:"observedAt"`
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
