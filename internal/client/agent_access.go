package client

import (
	"context"
	"net/http"
)

// routeOwnAccessReport is the stable route template of what an agent says it reaches.
const routeOwnAccessReport = "/v1/organizations/{org}/agents/mine/access-report"

// AgentAccessReport is what an agent says it reaches, and the access it would like. Musher
// says what is wrong with an entry, and where, so the entries go out as they were written.
type AgentAccessReport struct {
	Services    []any `json:"services"`
	Suggestions []any `json:"suggestions,omitempty"`
}

// AgentAccessReceipt says when Musher kept a report.
type AgentAccessReceipt struct {
	ReportedAt APITime `json:"reportedAt"`
}

// ReportAgentAccess says what the agent that calls reaches, in place of everything it said
// before.
func (c *Client) ReportAgentAccess(ctx context.Context, orgID string, report *AgentAccessReport) (*AgentAccessReceipt, error) {
	receipt, _, err := do[AgentAccessReceipt](ctx, c, request{
		method: http.MethodPut,
		path:   []string{"v1", "organizations", orgID, "agents", "mine", "access-report"},
		body:   report,
		op:     routeOwnAccessReport,
	})

	return receipt, err
}
