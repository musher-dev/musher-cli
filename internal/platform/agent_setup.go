package platform

import (
	"context"
	"strings"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// AgentSetupAPI gives the agents that Musher runs their keys. AgentDeployAPI reads what is left.
type AgentSetupAPI interface {
	ListAgentKeys(ctx context.Context, orgID, agentID string) ([]client.AgentKey, error)
	AddAgentKey(ctx context.Context, orgID, agentID string, key client.StartingKey) (*client.AgentKey, error)
	ReplaceAgentKey(ctx context.Context, orgID, agentID, keyID, value string) (*client.AgentKey, error)
}

// AgentSetupPlan is what is left before an agent can do its job, and the keys it is about to get.
type AgentSetupPlan struct {
	KeyPlan

	Name string
	// IsHosted is whether Musher runs it. Only then does Musher keep its keys.
	IsHosted bool
	// Setup is what its spec asks for. Its Revision is nil for an agent with no spec.
	Setup *client.AgentSetup

	orgID, agentID string
	// hosted is what runs it, or nil for a self-hosted one and one the caller may not see.
	hosted *client.HostedAgent
}

// PlanAgentSetup finds an agent, and what its spec asks a person to do.
func (s *Service) PlanAgentSetup(ctx context.Context, wanted string) (*AgentSetupPlan, error) {
	entry, err := s.findAgent(ctx, strings.TrimSpace(wanted))

	switch {
	case err != nil:
		return nil, err
	case entry.Agent == nil:
		return nil, clierrors.New(clierrors.ExitNotFound, entry.DisplayName+" has no spec, so nothing says what it needs").
			WithHint("Give it keys on its Access tab in the Console")
	}

	plan := &AgentSetupPlan{
		of: entry.DisplayName, Name: entry.DisplayName, IsHosted: entry.IsHosted,
		orgID: s.organization.ID, agentID: entry.Agent.ID, hosted: entry.HostedAgent,
	}

	return plan, s.readSetup(ctx, plan)
}

func (s *Service) readSetup(ctx context.Context, plan *AgentSetupPlan) error {
	setup, err := s.api.GetAgentSetup(ctx, plan.orgID, plan.agentID)

	switch {
	case IsNotFound(err):
		return &clierrors.CLIError{
			Message: "Musher doesn't say what an agent of this organization needs yet",
			Hint:    "It may not be turned on for it. See what its spec asks for on the agent's page in the Console",
			Code:    clierrors.ExitNotFound,
			Cause:   err,
		}
	case err != nil:
		return Failure("Could not read what "+plan.Name+" needs", err)
	}

	plan.Setup, plan.hasSpec, plan.Asks = setup, setup.Revision != nil, askedIn(setup)

	return nil
}

// TakesKeys is whether Musher can give the agent a key.
func (p *AgentSetupPlan) TakesKeys() bool {
	return p.hosted != nil && p.hosted.Phase != client.HostedRetired
}

// Restarts is whether the agent restarts for each key that it is given.
func (p *AgentSetupPlan) Restarts() bool {
	return p.TakesKeys() && p.hosted.Phase == client.HostedRunning
}

// CheckKey refuses a key that the agent can't be given here, or that its spec does not ask for.
func (p *AgentSetupPlan) CheckKey(name string) error {
	switch {
	case !p.IsHosted:
		return clierrors.UsageFailure(p.Name+" is self-hosted, so Musher can't give it a key", "Give it the key where it runs")
	case !p.TakesKeys():
		return clierrors.New(clierrors.ExitPermission, "You can't give "+p.Name+" a key").
			WithHint("The member who answers for it can, or an admin")
	default:
		return p.KeyPlan.CheckKey(name)
	}
}

// GiveAgentKeys gives the agent the keys that were planned, one after the other, and reads again
// what is left. A key that it holds already gets the new value.
func (s *Service) GiveAgentKeys(ctx context.Context, plan *AgentSetupPlan) (*client.AgentSetup, error) {
	if len(plan.keys) == 0 {
		return plan.Setup, nil
	}

	held, err := s.api.ListAgentKeys(ctx, plan.orgID, plan.hosted.ID)
	if err != nil {
		return nil, notGiven(plan, 0, err)
	}

	ids := make(map[string]string, len(held))
	for _, key := range held {
		ids[key.EnvironmentVariable] = key.ID
	}

	for index, key := range plan.keys {
		if id := ids[key.EnvironmentVariable]; id != "" {
			_, err = s.api.ReplaceAgentKey(ctx, plan.orgID, plan.hosted.ID, id, key.Value)
		} else {
			_, err = s.api.AddAgentKey(ctx, plan.orgID, plan.hosted.ID, key)
		}

		if err != nil {
			return nil, notGiven(plan, index, err)
		}
	}

	err = s.readSetup(ctx, plan)

	return plan.Setup, err
}

// notGiven is what a refusal means. The agent has the first given of the keys, and they stay.
func notGiven(plan *AgentSetupPlan, given int, err error) error {
	names := plan.Given()
	failure := Failure("Could not give "+plan.Name+" "+names[given], err)

	var said *clierrors.CLIError
	if !clierrors.As(failure, &said) {
		return failure
	}

	switch {
	case IsNotFound(err):
		said.Message = "Musher can't give an agent of this organization keys yet"
		said.Hint = "It may not be turned on for it"
	case statusOf(err) == statusForbidden:
		said.Hint = "The member who answers for " + plan.Name + " can give it a key, or an admin"
	}

	if given > 0 {
		said.Hint = after(said.Hint, plan.Name+" has "+strings.Join(names[:given], ", ")+" now. Run this again for the rest")
	}

	return said
}
