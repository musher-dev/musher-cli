package client

import (
	"context"
	"net/http"
)

// Stable route templates for the specs of agents.
const (
	routeOwnSpec            = "/v1/organizations/{org}/agents/mine/spec"
	routeAgentSpec          = "/v1/organizations/{org}/agents/{agent}/spec"
	routeAgentSpecRevisions = "/v1/organizations/{org}/agents/{agent}/spec/revisions"
)

// Problem slugs about the metadata.slug of a spec: it is not the one its agent has, or it is
// another agent's.
const (
	SlugAgentSlugMismatch = "agent-slug-mismatch"
	SlugAgentSlugTaken    = "agent-slug-taken"
)

// AgentSpecRevision is one agent.yaml that an agent sent, without its text.
type AgentSpecRevision struct {
	Revision int `json:"revision"`
	// SHA256 is the digest of the text's bytes, in lowercase hex.
	SHA256 string `json:"sha256"`
}

// AgentSpecSent is the revision that holds what an agent sent.
type AgentSpecSent struct {
	Revision int `json:"revision"`
	// IsNew is false when the newest revision held the same text already.
	IsNew bool `json:"isNew"`
}

// SpecManagedByMusher is the home of a spec that is changed in Musher, and nowhere else.
const SpecManagedByMusher = "MUSHER"

// AgentSpec is the newest agent.yaml of an agent.
type AgentSpec struct {
	// ManagedBy is where the spec is changed, or "" for an agent that has none.
	ManagedBy string `json:"managedBy"`
	// Spec is nil for an agent that has none.
	Spec *AgentSpecDocument `json:"spec"`
}

// AgentSpecDocument is one revision of an agent's spec, with its text.
type AgentSpecDocument struct {
	AgentSpecRevision

	Document string `json:"document"`
}

type sendAgentSpecInput struct {
	Document string `json:"document"`
}

// SendAgentSpec sends the text of the agent.yaml that the calling agent runs with. It is
// tried once: the same text is safe to send again, and whoever sends it does so later.
func (c *Client) SendAgentSpec(ctx context.Context, orgID, text string) (*AgentSpecSent, error) {
	sent, _, err := do[AgentSpecSent](ctx, c, request{
		method: http.MethodPut,
		path:   []string{"v1", "organizations", orgID, "agents", "mine", "spec"},
		body:   sendAgentSpecInput{Document: text},
		op:     routeOwnSpec,
		once:   true,
	})

	return sent, err
}

// GetAgentSpec returns an agent's newest spec. An agent signed in as itself reads only its
// own, and an agent's key none.
func (c *Client) GetAgentSpec(ctx context.Context, orgID, agentID string) (*AgentSpec, error) {
	spec, _, err := do[AgentSpec](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "organizations", orgID, "agents", agentID, "spec"},
		op:     routeAgentSpec,
	})

	return spec, err
}

// ListAgentSpecRevisions returns one page of what an agent sent, the newest first. An
// agent signed in as itself reads only its own, and an agent's key none.
func (c *Client) ListAgentSpecRevisions(
	ctx context.Context, orgID, agentID string, limit int, cursor string,
) (*Page[AgentSpecRevision], error) {
	page, _, err := do[Page[AgentSpecRevision]](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "organizations", orgID, "agents", agentID, "spec", "revisions"},
		query:  pageQuery(limit, cursor),
		op:     routeAgentSpecRevisions,
		once:   true,
	})

	return page, err
}
