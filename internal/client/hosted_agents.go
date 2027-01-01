package client

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// Stable route templates for managing hosted agents.
const (
	routeHostedAgent          = "/v1/organizations/{org}/hosted-agents/{agent}"
	routeHostedAgentAction    = "/v1/organizations/{org}/hosted-agents/{agent}:{action}"
	routeHostedAgentUsage     = "/v1/organizations/{org}/hosted-agents/{agent}/usage"
	routeHostedAgentCost      = "/v1/organizations/{org}/hosted-agents/{agent}/cost"
	routeHostedAgentTemplates = "/v1/organizations/{org}/hosted-agent-templates"
	routeHostedAgentModels    = "/v1/organizations/{org}/hosted-agent-models"
	routeHostedAgentPrices    = "/v1/hosted-agent-templates"
)

// What can be done to a hosted agent without changing a field of it.
const (
	HostedAgentStop    = "stop"
	HostedAgentResume  = "resume"
	HostedAgentRestart = "restart"
)

// HostedAgentTemplate is one that a hosted agent can be made from.
type HostedAgentTemplate struct {
	ID           string              `json:"id"`
	Slug         string              `json:"slug"`
	Name         string              `json:"name"`
	Harness      HostedAgentHarness  `json:"harness"`
	DefaultModel HostedAgentModelRef `json:"defaultModel"`
}

// HostedAgentModel is a model that a hosted agent may call.
type HostedAgentModel struct {
	HostedAgentModelRef

	// Default marks the one it calls when nobody chooses.
	Default bool `json:"default"`
}

// HostedAgentPrice is what the compute of an agent from a template costs.
type HostedAgentPrice struct {
	Slug         string `json:"slug"`
	CostEstimate *struct {
		// HourlyRate is a decimal number.
		HourlyRate string `json:"hourlyRate"`
		Currency   string `json:"currency"`
		// Complete is false when the rate leaves something out, and is then no price.
		Complete bool `json:"complete"`
	} `json:"costEstimate"`
}

// CreateHostedAgentInput makes a hosted agent. Without a model it gets the default one.
type CreateHostedAgentInput struct {
	TemplateID     string `json:"templateId"`
	Name           string `json:"name"`
	Model          string `json:"model,omitempty"`
	SpendCapMicros int64  `json:"spendCapMicros"`
}

// UpdateHostedAgentInput changes one thing of a hosted agent: the API takes no two at once.
type UpdateHostedAgentInput struct {
	Name           string `json:"name,omitempty"`
	Model          string `json:"model,omitempty"`
	SpendCapMicros int64  `json:"spendCapMicros,omitempty"`
}

// HostedAgentUsage is what a hosted agent's model calls came to.
type HostedAgentUsage struct {
	Totals struct {
		Requests     int64 `json:"requests"`
		InputTokens  int64 `json:"inputTokens"`
		OutputTokens int64 `json:"outputTokens"`
	} `json:"totals"`
	SpendCapMicros       int64 `json:"spendCapMicros"`
	SpentThisMonthMicros int64 `json:"spentThisMonthMicros"`
}

// HostedAgentCost is what a hosted agent cost, in parts that are not to be added together.
type HostedAgentCost struct {
	Since       APITime             `json:"since"`
	Until       APITime             `json:"until"`
	ModelCredit HostedAgentCostPart `json:"modelCredit"`
	Compute     HostedAgentCostPart `json:"compute"`
	Storage     HostedAgentCostPart `json:"storage"`
}

// HostedAgentCostPart is an amount in millionths of its unit: credit, or a currency.
type HostedAgentCostPart struct {
	AmountMicros int64  `json:"amountMicros"`
	Unit         string `json:"unit"`
}

type hostedAgentTemplateList struct {
	Templates []HostedAgentTemplate `json:"templates"`
}

type hostedAgentPriceList struct {
	Templates []HostedAgentPrice `json:"templates"`
}

type hostedAgentModelList struct {
	Models        []HostedAgentModel `json:"models"`
	PrivateModels []HostedAgentModel `json:"privateModels"`
}

// GetHostedAgent reads a hosted agent, one that was deleted too.
func (c *Client) GetHostedAgent(ctx context.Context, orgID, agentID string) (*HostedAgent, error) {
	agent, _, err := do[HostedAgent](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "organizations", orgID, "hosted-agents", agentID},
		op:     routeHostedAgent,
	})

	return agent, err
}

// CreateHostedAgent makes a hosted agent, which then starts.
func (c *Client) CreateHostedAgent(ctx context.Context, orgID string, input CreateHostedAgentInput) (*HostedAgent, error) {
	agent, _, err := do[HostedAgent](ctx, c, request{
		method: http.MethodPost,
		path:   []string{"v1", "organizations", orgID, "hosted-agents"},
		body:   input,
		op:     routeHostedAgents,
	})

	return agent, err
}

// UpdateHostedAgent changes one thing of a hosted agent.
func (c *Client) UpdateHostedAgent(
	ctx context.Context, orgID, agentID string, input UpdateHostedAgentInput,
) (*HostedAgent, error) {
	agent, _, err := do[HostedAgent](ctx, c, request{
		method: http.MethodPatch,
		path:   []string{"v1", "organizations", orgID, "hosted-agents", agentID},
		body:   input,
		op:     routeHostedAgent,
	})

	return agent, err
}

// DeleteHostedAgent deletes a hosted agent with its files, for good.
func (c *Client) DeleteHostedAgent(ctx context.Context, orgID, agentID string) (*HostedAgent, error) {
	agent, _, err := do[HostedAgent](ctx, c, request{
		method: http.MethodDelete,
		path:   []string{"v1", "organizations", orgID, "hosted-agents", agentID},
		op:     routeHostedAgent,
	})

	return agent, err
}

// ActOnHostedAgent stops, resumes or restarts a hosted agent.
func (c *Client) ActOnHostedAgent(ctx context.Context, orgID, agentID, action string) (*HostedAgent, error) {
	agent, _, err := do[HostedAgent](ctx, c, request{
		method: http.MethodPost,
		path:   []string{"v1", "organizations", orgID, "hosted-agents", agentID + ":" + action},
		op:     routeHostedAgentAction,
	})

	return agent, err
}

// GetHostedAgentUsage reads what a hosted agent's model calls came to between two times.
func (c *Client) GetHostedAgentUsage(ctx context.Context, orgID, agentID string, from, until time.Time) (*HostedAgentUsage, error) {
	usage, _, err := do[HostedAgentUsage](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "organizations", orgID, "hosted-agents", agentID, "usage"},
		query:  between(from, until),
		op:     routeHostedAgentUsage,
	})

	return usage, err
}

// GetHostedAgentCost reads what a hosted agent cost between two times.
func (c *Client) GetHostedAgentCost(ctx context.Context, orgID, agentID string, from, until time.Time) (*HostedAgentCost, error) {
	cost, _, err := do[HostedAgentCost](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "organizations", orgID, "hosted-agents", agentID, "cost"},
		query:  between(from, until),
		op:     routeHostedAgentCost,
	})

	return cost, err
}

func between(from, until time.Time) url.Values {
	return url.Values{"from": {from.UTC().Format(time.RFC3339)}, "to": {until.UTC().Format(time.RFC3339)}}
}

// ListHostedAgentTemplates lists what a hosted agent can be made from.
func (c *Client) ListHostedAgentTemplates(ctx context.Context, orgID string) ([]HostedAgentTemplate, error) {
	list, _, err := do[hostedAgentTemplateList](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "organizations", orgID, "hosted-agent-templates"},
		op:     routeHostedAgentTemplates,
	})
	if err != nil {
		return nil, err
	}

	return list.Templates, nil
}

// ListHostedAgentPrices lists what the compute of each template costs.
func (c *Client) ListHostedAgentPrices(ctx context.Context) ([]HostedAgentPrice, error) {
	list, _, err := do[hostedAgentPriceList](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "hosted-agent-templates"},
		op:     routeHostedAgentPrices,
	})
	if err != nil {
		return nil, err
	}

	return list.Templates, nil
}

// ListHostedAgentModels lists the models a hosted agent may call, the organization's own
// last.
func (c *Client) ListHostedAgentModels(ctx context.Context, orgID string) ([]HostedAgentModel, error) {
	list, _, err := do[hostedAgentModelList](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "organizations", orgID, "hosted-agent-models"},
		op:     routeHostedAgentModels,
	})
	if err != nil {
		return nil, err
	}

	return append(list.Models, list.PrivateModels...), nil
}
