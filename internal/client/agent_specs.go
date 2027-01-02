package client

import (
	"context"
	"net/http"
)

// Stable route templates for the specs of agents.
const (
	routeOwnSpec         = "/v1/organizations/{org}/agents/mine/spec"
	routeAgentSpec       = "/v1/organizations/{org}/agents/{agent}/spec"
	routeAgentSpecImport = "/v1/organizations/{org}/agents/{agent}/spec:import"
	routeAgentSetup      = "/v1/organizations/{org}/agents/{agent}/setup"
	routeFeatures        = "/v1/organizations/{org}/features"
)

// Problem slugs about the metadata.slug of a spec, which is not the one its agent has, or is
// another agent's, and about its displayName, which is another agent's.
const (
	SlugAgentSlugMismatch = "agent-slug-mismatch"
	SlugAgentSlugTaken    = "agent-slug-taken"
	SlugAgentNameTaken    = "teammate-name-taken"
	// SlugHostedAgentNameTaken is another agent that Musher runs under the same name.
	SlugHostedAgentNameTaken = "hosted-agent-name-taken"
)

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
	Revision int `json:"revision"`
	// SHA256 is the digest of the text's bytes, in lowercase hex.
	SHA256   string `json:"sha256"`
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

// ImportAgentSpec puts the text of an agent's agent.yaml in force, as a person: the agent
// then has the name, the title and the charter that it says. The same text again adds no
// revision. Musher refuses it from an agent.
func (c *Client) ImportAgentSpec(ctx context.Context, orgID, agentID, text string) (*AgentSpecSent, error) {
	kept, _, err := do[AgentSpecSent](ctx, c, request{
		method: http.MethodPost,
		path:   []string{"v1", "organizations", orgID, "agents", agentID, "spec:import"},
		body:   sendAgentSpecInput{Document: text},
		op:     routeAgentSpecImport,
	})

	return kept, err
}

// OfferingAgentSpecs is the Lineup offering of agents' specs. An organization that does not
// have it takes none.
const OfferingAgentSpecs = "FT-108"

// OrganizationFeatures is what is turned on for an organization.
type OrganizationFeatures struct {
	LineupOfferingIDs []string `json:"lineupOfferingIds"`
}

// GetOrganizationFeatures reads which offerings are turned on for an organization.
func (c *Client) GetOrganizationFeatures(ctx context.Context, orgID string) (*OrganizationFeatures, error) {
	features, _, err := do[OrganizationFeatures](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "organizations", orgID, "features"},
		op:     routeFeatures,
	})

	return features, err
}

// What a setup step asks a person to do.
const (
	SetupCredential    = "CREDENTIAL"
	SetupActsAsRequest = "ACTS_AS_REQUEST"
	SetupChannel       = "CHANNEL"
)

// Whether a setup step is done. NOT_KNOWN is a step that nobody told Musher about.
const (
	SetupToDo       = "TO_DO"
	SetupDone       = "DONE"
	SetupNotWorking = "NOT_WORKING"
	SetupNotKnown   = "NOT_KNOWN"
)

// AgentSetup is what an agent's spec asks a person to do before the agent can do its job.
type AgentSetup struct {
	// Revision is the one the steps are read from, or null for an agent with no spec.
	Revision          *int             `json:"revision"`
	Steps             []AgentSetupStep `json:"steps"`
	RequiredCount     int              `json:"requiredCount"`
	RequiredDoneCount int              `json:"requiredDoneCount"`
}

// AgentSetupStep is one of them. Its texts are the spec's own.
type AgentSetupStep struct {
	Kind string `json:"kind"`
	// Subject is the name of the credential, the address of the channel or, for the request,
	// SPONSOR.
	Subject    string  `json:"subject"`
	System     *string `json:"system"`
	Purpose    *string `json:"purpose"`
	IsRequired bool    `json:"isRequired"`
	Status     string  `json:"status"`
}

// GetAgentSetup reads what is left of an agent's setup.
func (c *Client) GetAgentSetup(ctx context.Context, orgID, agentID string) (*AgentSetup, error) {
	setup, _, err := do[AgentSetup](ctx, c, request{
		method: http.MethodGet,
		path:   []string{"v1", "organizations", orgID, "agents", agentID, "setup"},
		op:     routeAgentSetup,
	})

	return setup, err
}
