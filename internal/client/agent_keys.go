package client

import (
	"context"
	"net/http"
)

// The routes of the keys that a hosted agent holds.
const (
	routeAgentKeys = "/v1/organizations/{org}/hosted-agents/{agent}/service-tokens"
	routeAgentKey  = "/v1/organizations/{org}/hosted-agents/{agent}/service-tokens/{key}"
)

// AgentKey is a key that a hosted agent holds, without its value, which Musher never answers.
type AgentKey struct {
	ID string `json:"id"`
	// EnvironmentVariable is the name that the agent reads it under. No two of an agent's are
	// the same.
	EnvironmentVariable string `json:"environmentVariable"`
}

type agentKeyList struct {
	Keys []AgentKey `json:"serviceTokens"`
}

type replaceAgentKeyInput struct {
	Value string `json:"value"`
}

// ListAgentKeys lists the keys that a hosted agent holds.
func (c *Client) ListAgentKeys(ctx context.Context, orgID, agentID string) ([]AgentKey, error) {
	list, _, err := do[agentKeyList](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "organizations", orgID, "hosted-agents", agentID, "service-tokens"},
		op:     routeAgentKeys,
	})
	if err != nil {
		return nil, err
	}

	return list.Keys, nil
}

// AddAgentKey gives a hosted agent a key. One that runs restarts to read it.
func (c *Client) AddAgentKey(ctx context.Context, orgID, agentID string, key StartingKey) (*AgentKey, error) {
	added, _, err := do[AgentKey](ctx, c, request{
		method: http.MethodPost,
		path:   []string{"v1", "organizations", orgID, "hosted-agents", agentID, "service-tokens"},
		body:   key,
		op:     routeAgentKeys,
	})

	return added, err
}

// ReplaceAgentKey puts a new value in the place of a key's, which is then gone. An agent that
// runs restarts to read it.
func (c *Client) ReplaceAgentKey(ctx context.Context, orgID, agentID, keyID, value string) (*AgentKey, error) {
	replaced, _, err := do[AgentKey](ctx, c, request{
		method: http.MethodPut,
		path:   []string{"v1", "organizations", orgID, "hosted-agents", agentID, "service-tokens", keyID},
		body:   replaceAgentKeyInput{Value: value},
		op:     routeAgentKey,
	})

	return replaced, err
}
