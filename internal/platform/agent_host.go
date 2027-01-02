package platform

import (
	"context"
	"slices"
	"strings"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/wording"
)

// AgentHostAPI has Musher run an agent that is there.
type AgentHostAPI interface {
	GetAgentActions(ctx context.Context, orgID, agentID string) (*client.AgentActions, error)
	RunAgentOnMusher(ctx context.Context, orgID, agentID string, input *client.RunAgentOnMusherInput) (*client.HostedAgent, error)
}

// AgentHostPlan is an agent that Musher is about to run, for a person to agree to.
type AgentHostPlan struct {
	HostedAgentPlan

	// Asks are the keys that the agent's spec asks for, the ones its job needs first.
	Asks []KeyAsk

	agentID string
	// hasSpec is whether it has one. An agent without takes any key.
	hasSpec bool
	keys    []client.StartingKey
}

// KeyAsk is a key that an agent's spec asks for. Its texts are the spec's own.
type KeyAsk struct {
	// Name is what the agent reads the key as.
	Name string
	// System is the service it is for, or "".
	System string
	// Purpose is why, or "".
	Purpose    string
	IsRequired bool
}

// PlanAgentHosting finds an agent that is self-hosted, and what having Musher run it takes.
// It refuses an agent that Musher runs already, and a caller who may not.
func (s *Service) PlanAgentHosting(
	ctx context.Context, wanted, template, model string, spendCapMicros int64,
) (*AgentHostPlan, error) {
	entry, err := s.findAgent(ctx, strings.TrimSpace(wanted))

	switch {
	case err != nil:
		return nil, err
	case entry.IsHosted:
		return nil, clierrors.New(clierrors.ExitConflict, "Musher runs "+entry.DisplayName+" already").
			WithHint("See how it is with 'musher agent get " + wanted + "'")
	}

	if refused := s.mayHost(ctx, entry.Agent); refused != nil {
		return nil, refused
	}

	made, err := s.PlanHostedAgent(ctx, entry.DisplayName, template, model, spendCapMicros)
	if err != nil {
		return nil, err
	}

	plan := &AgentHostPlan{HostedAgentPlan: *made, agentID: entry.Agent.ID}

	return plan, s.addAsks(ctx, plan)
}

func (s *Service) mayHost(ctx context.Context, agent *client.Agent) error {
	allowed, err := s.api.GetAgentActions(ctx, s.organization.ID, agent.ID)

	switch {
	case err != nil:
		return Failure("Could not read what you may do with "+agent.DisplayName, err)
	case slices.Contains(allowed.AllowedActions, client.AgentRunOnMusher):
		return nil
	default:
		return clierrors.New(clierrors.ExitPermission, "You can't have Musher run "+agent.DisplayName).
			WithHint("Its sponsor or an admin can, where Musher has turned this on for the organization and the agent acts as itself")
	}
}

// addAsks reads the keys that the agent's spec asks for. Where Musher does not say, or the
// caller may not see it, the plan has none and takes what it is given.
func (s *Service) addAsks(ctx context.Context, plan *AgentHostPlan) error {
	setup, err := s.api.GetAgentSetup(ctx, s.organization.ID, plan.agentID)

	switch {
	case IsNotFound(err) || statusOf(err) == statusForbidden:
		return nil
	case err != nil:
		return Failure("Could not read which keys "+plan.Name+" needs", err)
	}

	plan.hasSpec = setup.Revision != nil

	for _, step := range setup.Steps {
		if step.Kind == client.SetupCredential {
			plan.Asks = append(plan.Asks, KeyAsk{
				Name: step.Subject, System: orEmpty(step.System), Purpose: orEmpty(step.Purpose), IsRequired: step.IsRequired,
			})
		}
	}

	slices.SortStableFunc(plan.Asks, func(one, other KeyAsk) int {
		switch {
		case one.IsRequired == other.IsRequired:
			return 0
		case one.IsRequired:
			return -1
		default:
			return 1
		}
	})

	return nil
}

func orEmpty(text *string) string {
	if text == nil {
		return ""
	}

	return *text
}

// CheckKey refuses a key that this start could not give the agent: one of a template that
// takes none, or one that the agent's spec does not ask for, which is most likely misspelled.
func (p *AgentHostPlan) CheckKey(name string) error {
	if !p.Template.TakesServiceTokens {
		return clierrors.UsageFailure("An agent can't be given keys on "+p.Template.Name, "Leave the keys out, or choose another --template")
	}

	if !p.hasSpec || slices.ContainsFunc(p.Asks, func(ask KeyAsk) bool { return ask.Name == name }) {
		return nil
	}

	names := make([]string, 0, len(p.Asks))
	for index := range p.Asks {
		names = append(names, wording.Printable(p.Asks[index].Name))
	}

	hint := "Its spec asks for no key"
	if len(names) > 0 {
		hint = "It asks for: " + strings.Join(names, ", ")
	}

	return clierrors.UsageFailure(p.Name+"'s spec asks for no key named "+name, hint)
}

// Give has the agent start with a key. An empty one is as good as none.
func (p *AgentHostPlan) Give(name, value string) {
	if value == "" {
		return
	}

	key := client.StartingKey{EnvironmentVariable: name, Value: value}

	for index := range p.Asks {
		if p.Asks[index].Name == name {
			key.Service = p.Asks[index].System
		}
	}

	p.keys = append(p.keys, key)
}

// Given are the names of the keys it starts with.
func (p *AgentHostPlan) Given() []string {
	names := make([]string, 0, len(p.keys))
	for index := range p.keys {
		names = append(names, p.keys[index].EnvironmentVariable)
	}

	return names
}

// Missing are the keys that its job needs and that it would start without.
func (p *AgentHostPlan) Missing() []string {
	var names []string

	given := p.Given()

	for index := range p.Asks {
		if ask := &p.Asks[index]; ask.IsRequired && !slices.Contains(given, ask.Name) {
			names = append(names, wording.Printable(ask.Name))
		}
	}

	return names
}

// LosesSpec is whether the agent would start without the instructions in its spec.
func (p *AgentHostPlan) LosesSpec() bool { return p.hasSpec && !p.Template.TakesSpec }

// HostAgent has Musher run the agent that was planned, and waits until it is up.
func (s *Service) HostAgent(
	ctx context.Context, plan *AgentHostPlan, opts WaitOptions, events HostedAgentEvents,
) (*client.HostedAgent, error) {
	agent, err := s.api.RunAgentOnMusher(ctx, plan.orgID, plan.agentID, &client.RunAgentOnMusherInput{
		TemplateID: plan.Template.ID, Model: plan.Model.Name, SpendCapMicros: plan.SpendCapMicros, ServiceTokens: plan.keys,
	})
	if err != nil {
		return nil, notHosted(plan, err)
	}

	return s.followHostedAgent(ctx, agent, opts, events)
}

// notHosted is what a refusal means. Nothing was started, and no key was kept.
func notHosted(plan *AgentHostPlan, err error) error {
	failure := Failure("Could not have Musher run "+plan.Name, err)

	var said *clierrors.CLIError
	if !clierrors.As(failure, &said) {
		return failure
	}

	switch {
	case IsNotFound(err) && len(plan.keys) > 0:
		said.Message = "Musher can't give an agent of this organization keys yet, so " + plan.Name + " was not started"
		said.Hint = "Run this again without the keys, and give them on the agent's Access tab once you can"
	case client.ProblemOf(err).Slug() == client.SlugHostedAgentNameTaken:
		said.Message = "Musher runs another agent named " + plan.Name + " already"
		said.Hint = "Rename one of the two first"
	}

	return said
}
