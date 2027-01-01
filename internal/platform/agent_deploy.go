package platform

import (
	"context"
	"slices"
	"strings"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// AgentDeployAPI puts the spec of an agent in force for a person.
type AgentDeployAPI interface {
	AddAgent(ctx context.Context, orgID string, input client.AddAgentInput) (*client.Agent, error)
	ImportAgentSpec(ctx context.Context, orgID, agentID, text string) (*client.AgentSpecSent, error)
	GetAgentSetup(ctx context.Context, orgID, agentID string) (*client.AgentSetup, error)
	GetOrganizationFeatures(ctx context.Context, orgID string) (*client.OrganizationFeatures, error)
}

// AgentTarget is the agent that a spec is for.
type AgentTarget struct {
	// Organization is its name.
	Organization string
	// Agent is the one there is, or nil when the organization has none of that slug or name.
	Agent *client.Agent
}

// AgentDeployed is what came of deploying an agent's spec.
type AgentDeployed struct {
	Agent *client.Agent
	// IsNewAgent says that this added it.
	IsNewAgent bool
	Sent       *client.AgentSpecSent
	// Setup is nil where Musher does not say what is left, and SetupTrouble then says why, if
	// that is anything but that it is not turned on or not the caller's to see.
	Setup        *client.AgentSetup
	SetupTrouble error
}

// AgentToDeploy finds the agent that a spec is for. Its slug says which it is, whatever the
// agent is called now. One that has no slug yet is found by its name, and has the spec's slug
// from then on. So a run that added the agent and then failed is repeated without a second one.
// An organization that takes no specs is refused before it gets an agent that could have none.
func (s *Service) AgentToDeploy(ctx context.Context, slug, name string) (*AgentTarget, error) {
	organization, err := s.Organization(ctx)
	if err != nil {
		return nil, err
	}

	agents, err := all(ctx, func(ctx context.Context, limit int, cursor string) (*client.Page[client.Agent], error) {
		return s.api.ListAgents(ctx, organization.ID, limit, cursor)
	})

	switch {
	case IsNotFound(err):
		return nil, clierrors.New(clierrors.ExitNotFound, "Agents are not turned on for the organization "+organization.Name).
			WithHint("Choose another organization with --org")
	case err != nil:
		return nil, Failure("Could not look for the agent", err)
	}

	target := &AgentTarget{Organization: organization.Name}

	for index := range agents {
		switch agent := &agents[index]; {
		case agent.Slug == slug:
			target.Agent = agent

			return target, nil
		case agent.Slug == "" && strings.EqualFold(agent.DisplayName, name):
			target.Agent = agent
		}
	}

	if target.Agent == nil && s.takesNoSpecs(ctx, organization.ID) {
		return nil, specsAreOff(organization.Name)
	}

	return target, nil
}

// takesNoSpecs is whether Musher says that the organization takes no agent's spec. Where it
// does not say, the spec itself is answered.
func (s *Service) takesNoSpecs(ctx context.Context, organizationID string) bool {
	features, err := s.api.GetOrganizationFeatures(ctx, organizationID)

	return err == nil && !slices.Contains(features.LineupOfferingIDs, client.OfferingAgentSpecs)
}

func specsAreOff(organization string) *clierrors.CLIError {
	return clierrors.New(clierrors.ExitNotFound, "Musher takes no agent's spec from a person in the organization "+organization+" yet").
		WithHint("Ask Musher to turn it on. Until then the agent sends its own with 'musher agent link'")
}

// DeployAgent puts a spec in force for the agent that AgentToDeploy found, or for a new one
// with this name and title. A person does that, and never the agent itself.
//
// What Musher answers about the spec is not repeated, as SendAgentSpec says.
func (s *Service) DeployAgent(
	ctx context.Context, target *AgentTarget, spec *AgentSpec, named client.AddAgentInput,
) (*AgentDeployed, error) {
	organization, err := s.Organization(ctx)
	if err != nil {
		return nil, err
	}

	deployed := &AgentDeployed{Agent: target.Agent}

	if deployed.Agent == nil {
		if deployed.Agent, err = s.api.AddAgent(ctx, organization.ID, named); err != nil {
			return nil, agentNotAdded(err)
		}

		deployed.IsNewAgent = true
	}

	deployed.Sent, err = s.api.ImportAgentSpec(ctx, organization.ID, deployed.Agent.ID, spec.Text)
	if err != nil {
		return nil, withoutSpec(importRefused(err, spec, organization.Name), deployed.IsNewAgent)
	}

	setup, err := s.api.GetAgentSetup(ctx, organization.ID, deployed.Agent.ID)

	switch {
	case err == nil:
		deployed.Setup = setup
	case !IsNotFound(err) && statusOf(err) != statusForbidden:
		deployed.SetupTrouble = Failure("Could not read what is left to set up", err)
	}

	return deployed, nil
}

func agentNotAdded(err error) error {
	failure := Failure("Could not add the agent", err)

	var said *clierrors.CLIError
	if statusOf(err) != statusForbidden || !clierrors.As(failure, &said) {
		return failure
	}

	said.Message = "The organization has no such agent yet, and this sign-in may not add one"
	said.Hint = "Ask an admin to deploy it once. Or connect it with 'musher agent link', which any member may approve, and deploy it then"

	return said
}

// withoutSpec says that the agent is there and has no spec, when this run added it.
func withoutSpec(refusal error, isNewAgent bool) error {
	var said *clierrors.CLIError
	if isNewAgent && clierrors.As(refusal, &said) {
		said.Message += ". The agent was added, and has no spec yet"
	}

	return refusal
}

// importRefused is what an answer about a person's file means to them. What it has in common
// with the answer to an agent's own is said as there.
func importRefused(err error, spec *AgentSpec, organization string) error {
	said := &clierrors.CLIError{Code: clierrors.ExitConflict}

	switch client.ProblemOf(err).Slug() {
	case client.SlugManagementLocked:
		said.Message = "The agent's spec is kept in Musher, which takes no file for it"
		said.Hint = "Change it on the agent's page in the Console. Musher never moves a spec back to a file"

		return said
	case client.SlugAgentNameTaken:
		said.Message = "Another agent of the organization has the displayName in the spec"
		said.Hint = "Give this agent a name of its own"

		return said
	}

	switch statusOf(err) {
	case statusNotFound:
		return specsAreOff(organization)
	case statusForbidden:
		return &clierrors.CLIError{
			Message: "This sign-in may not deploy the agent",
			Hint: "Its sponsor or an admin may, signed in with 'musher auth login', and so may an API key whose role may change " +
				"every agent. An agent never deploys its own spec",
			Code: clierrors.ExitPermission,
		}
	}

	return specNotTaken(err, spec)
}
