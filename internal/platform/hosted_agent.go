package platform

import (
	"context"
	"strings"
	"time"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// HostedAgentAPI manages the agents that Musher runs. AgentOverviewAPI lists them.
type HostedAgentAPI interface {
	GetHostedAgent(ctx context.Context, orgID, agentID string) (*client.HostedAgent, error)
	CreateHostedAgent(ctx context.Context, orgID string, input client.CreateHostedAgentInput) (*client.HostedAgent, error)
	UpdateHostedAgent(ctx context.Context, orgID, agentID string, input client.UpdateHostedAgentInput) (*client.HostedAgent, error)
	DeleteHostedAgent(ctx context.Context, orgID, agentID string) (*client.HostedAgent, error)
	ActOnHostedAgent(ctx context.Context, orgID, agentID, action string) (*client.HostedAgent, error)
	GetHostedAgentUsage(ctx context.Context, orgID, agentID string, from, until time.Time) (*client.HostedAgentUsage, error)
	GetHostedAgentCost(ctx context.Context, orgID, agentID string, from, until time.Time) (*client.HostedAgentCost, error)
	ListHostedAgentTemplates(ctx context.Context, orgID string) ([]client.HostedAgentTemplate, error)
	ListHostedAgentPrices(ctx context.Context) ([]client.HostedAgentPrice, error)
	ListHostedAgentModels(ctx context.Context, orgID string) ([]client.HostedAgentModel, error)
}

// HostedAgentDetail is a hosted agent with what it used and cost since the month began.
type HostedAgentDetail struct {
	*client.HostedAgent

	Usage *client.HostedAgentUsage `json:"usage"`
	Cost  *client.HostedAgentCost  `json:"cost"`
}

// HostedAgentPlan is a hosted agent that is about to be made, for a person to agree to.
type HostedAgentPlan struct {
	Name           string
	Organization   string
	Template       client.HostedAgentTemplate
	Model          client.HostedAgentModel
	SpendCapMicros int64
	// HourlyRate is what its compute costs, such as 0.072, or "" when that is not known.
	HourlyRate string
	Currency   string

	orgID string
}

// HostedAgentEvents receives the progress of a hosted agent that starts.
type HostedAgentEvents interface {
	// Starting reports that the platform took the request, before the wait.
	Starting(agent *client.HostedAgent)
	// Waits reports what it waits for now, once for each change.
	Waits(at time.Time, message string)
}

// ListHostedAgents lists the hosted agents that the caller may see.
func (s *Service) ListHostedAgents(ctx context.Context, input PageInput) (*client.Page[client.HostedAgent], error) {
	organization, err := s.Organization(ctx)
	if err != nil {
		return nil, err
	}

	page, err := client.Collect(ctx, input.Limit, input.Cursor,
		func(ctx context.Context, limit int, cursor string) (*client.Page[client.HostedAgent], error) {
			return s.api.ListHostedAgents(ctx, organization.ID, limit, cursor)
		})
	if err != nil {
		return nil, hostedFailure("Could not list hosted agents", err)
	}

	return page, nil
}

// FindHostedAgent finds a hosted agent by its name or ID.
func (s *Service) FindHostedAgent(ctx context.Context, wanted string) (*client.HostedAgent, error) {
	return find(ctx, s, wanted, &resource[client.HostedAgent]{
		kind:  "hosted agent",
		read:  s.api.GetHostedAgent,
		owner: func(*client.HostedAgent) string { return "" },
		list: func(ctx context.Context, orgID, _ string) ([]client.HostedAgent, error) {
			return all(ctx, func(ctx context.Context, limit int, cursor string) (*client.Page[client.HostedAgent], error) {
				return s.api.ListHostedAgents(ctx, orgID, limit, cursor)
			})
		},
		describe: func(agent *client.HostedAgent) named { return named{id: agent.ID, names: []string{agent.DisplayName}} },
		hint:     "See what exists with 'musher hosted-agent list'",
	})
}

// GetHostedAgent reads a hosted agent, with what it used and cost since the month began.
func (s *Service) GetHostedAgent(ctx context.Context, wanted string, now time.Time) (*HostedAgentDetail, error) {
	agent, err := s.FindHostedAgent(ctx, wanted)
	if err != nil {
		return nil, err
	}

	now = now.UTC()
	month := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)

	usage, err := s.api.GetHostedAgentUsage(ctx, s.organization.ID, agent.ID, month, now)
	if err != nil {
		return nil, Failure("Could not read what "+agent.DisplayName+" used", err)
	}

	cost, err := s.api.GetHostedAgentCost(ctx, s.organization.ID, agent.ID, month, now)
	if err != nil {
		return nil, Failure("Could not read what "+agent.DisplayName+" cost", err)
	}

	return &HostedAgentDetail{HostedAgent: agent, Usage: usage, Cost: cost}, nil
}

// PlanHostedAgent finds the template and the model of an agent to make, and what its
// compute costs. Without a model it takes the default one.
func (s *Service) PlanHostedAgent(ctx context.Context, name, template, model string, spendCapMicros int64) (*HostedAgentPlan, error) {
	organization, err := s.Organization(ctx)
	if err != nil {
		return nil, err
	}

	templates, err := s.api.ListHostedAgentTemplates(ctx, organization.ID)
	if err != nil {
		return nil, hostedFailure("Could not list the templates", err)
	}

	made, err := choose("template", template, templates, func(t *client.HostedAgentTemplate) named {
		return named{id: t.ID, names: []string{t.Slug, t.Name}}
	})
	if err != nil {
		return nil, err
	}

	chosen, err := s.chooseAgentModel(ctx, organization.ID, model)
	if err != nil {
		return nil, err
	}

	plan := &HostedAgentPlan{
		Name: name, Organization: organization.Label(), Template: *made, Model: *chosen, SpendCapMicros: spendCapMicros,
		orgID: organization.ID,
	}

	prices, err := s.api.ListHostedAgentPrices(ctx)
	if err != nil {
		return nil, Failure("Could not read what the agent's compute costs", err)
	}

	for index := range prices {
		// A rate that leaves something out must not be shown as the price.
		if rate := prices[index].CostEstimate; prices[index].Slug == made.Slug && rate != nil && rate.Complete {
			plan.HourlyRate, plan.Currency = rate.HourlyRate, rate.Currency
		}
	}

	return plan, nil
}

func (s *Service) chooseAgentModel(ctx context.Context, orgID, wanted string) (*client.HostedAgentModel, error) {
	models, err := s.api.ListHostedAgentModels(ctx, orgID)
	if err != nil {
		return nil, hostedFailure("Could not list the models", err)
	}

	if wanted == "" {
		for index := range models {
			if models[index].Default {
				return &models[index], nil
			}
		}
	}

	return choose("model", wanted, models, func(m *client.HostedAgentModel) named {
		return named{id: m.Name, names: []string{m.Name, m.DisplayName}}
	})
}

// choose is lookup for what a flag names. Its error lists what there is.
func choose[T any](flag, wanted string, items []T, describe func(*T) named) (*T, error) {
	if wanted != "" {
		if found, err := lookup(flag, wanted, items, describe); err != nil || found != nil {
			return found, err
		}
	}

	names := make([]string, 0, len(items))
	for index := range items {
		names = append(names, describe(&items[index]).names[0])
	}

	if len(names) == 0 {
		return nil, &clierrors.CLIError{
			Message: "There is no " + flag + " to make a hosted agent with in this organization",
			Code:    clierrors.ExitNotFound,
		}
	}

	message := "No " + flag + " is named " + wanted
	if wanted == "" {
		message = "Which " + flag + "? Name one with --" + flag
	}

	return nil, clierrors.UsageFailure(message, "There is: "+strings.Join(names, ", "))
}

// CreateHostedAgent makes the agent that was planned, and waits until it is up.
func (s *Service) CreateHostedAgent(
	ctx context.Context, plan *HostedAgentPlan, opts WaitOptions, events HostedAgentEvents,
) (*client.HostedAgent, error) {
	agent, err := s.api.CreateHostedAgent(ctx, plan.orgID, client.CreateHostedAgentInput{
		TemplateID: plan.Template.ID, Name: plan.Name, Model: plan.Model.Name, SpendCapMicros: plan.SpendCapMicros,
	})
	if err != nil {
		return nil, Failure("Could not create the hosted agent "+plan.Name, err)
	}

	return s.followHostedAgent(ctx, agent, opts, events)
}

// ResumeHostedAgent starts a stopped hosted agent again, and waits until it is up.
func (s *Service) ResumeHostedAgent(
	ctx context.Context, agent *client.HostedAgent, opts WaitOptions, events HostedAgentEvents,
) (*client.HostedAgent, error) {
	resumed, err := s.ActOnHostedAgent(ctx, agent, client.HostedAgentResume)
	if err != nil {
		return nil, err
	}

	return s.followHostedAgent(ctx, resumed, opts, events)
}

// ActOnHostedAgent stops, resumes or restarts a hosted agent, and does not wait.
func (s *Service) ActOnHostedAgent(ctx context.Context, agent *client.HostedAgent, action string) (*client.HostedAgent, error) {
	done, err := s.api.ActOnHostedAgent(ctx, s.organization.ID, agent.ID, action)
	if err != nil {
		return nil, Failure("Could not "+action+" "+agent.DisplayName, err)
	}

	return done, nil
}

// UpdateHostedAgent changes the name, the model or the spend cap of a hosted agent.
func (s *Service) UpdateHostedAgent(
	ctx context.Context, wanted string, input client.UpdateHostedAgentInput,
) (*client.HostedAgent, error) {
	agent, err := s.FindHostedAgent(ctx, wanted)
	if err != nil {
		return nil, err
	}

	if input.Model != "" {
		model, modelErr := s.chooseAgentModel(ctx, s.organization.ID, input.Model)
		if modelErr != nil {
			return nil, modelErr
		}

		input.Model = model.Name
	}

	changed, err := s.api.UpdateHostedAgent(ctx, s.organization.ID, agent.ID, input)
	if err != nil {
		return nil, Failure("Could not update "+agent.DisplayName, err)
	}

	return changed, nil
}

// DeleteHostedAgent deletes a hosted agent with its files, for good.
func (s *Service) DeleteHostedAgent(ctx context.Context, agent *client.HostedAgent) (*client.HostedAgent, error) {
	deleted, err := s.api.DeleteHostedAgent(ctx, s.organization.ID, agent.ID)
	if err != nil {
		return nil, Failure("Could not delete "+agent.DisplayName, err)
	}

	return deleted, nil
}

// isUp reports whether a hosted agent runs and nothing says that it cannot answer.
func isUp(agent *client.HostedAgent) bool {
	return agent.Phase == client.HostedRunning && (agent.Readiness == nil || agent.Readiness.Status != client.HostedNotReady)
}

func (s *Service) followHostedAgent(
	ctx context.Context, agent *client.HostedAgent, opts WaitOptions, events HostedAgentEvents,
) (*client.HostedAgent, error) {
	if opts.Detach || isUp(agent) {
		return agent, nil
	}

	events.Starting(agent)

	said := ""

	last, err := poll(ctx, opts,
		func(now *client.HostedAgent) bool {
			return isUp(now) || now.Phase == client.HostedFailed || now.Phase == client.HostedStopped || now.Phase == client.HostedRetired
		},
		func(ctx context.Context) (*client.HostedAgent, error) {
			now, readErr := s.api.GetHostedAgent(ctx, s.organization.ID, agent.ID)
			if readErr != nil {
				return nil, Failure("Could not read how "+agent.DisplayName+" does", readErr)
			}

			if message := HostedAgentNote(now); message != "" && message != said {
				said = message
				events.Waits(time.Now(), message)
			}

			return now, nil
		})

	switch {
	case err != nil:
		return nil, err
	case isUp(last):
		return last, nil
	case last.Phase == client.HostedFailed, last.Phase == client.HostedStopped, last.Phase == client.HostedRetired:
		return nil, &clierrors.CLIError{
			Message:   last.DisplayName + " did not start. It is " + strings.ToLower(last.Phase),
			Hint:      "See how it is with 'musher hosted-agent get " + last.ID + "'",
			Code:      clierrors.ExitGeneral,
			ErrorCode: "ERR-HOSTED-AGENT-FAILED",
		}
	default:
		message := "Timed out waiting for " + last.DisplayName
		if note := HostedAgentNote(last); note != "" {
			message += ": " + note
		}

		return nil, &clierrors.CLIError{
			Message:   message,
			Hint:      "It goes on without this command. Look with 'musher hosted-agent get " + last.ID + "'",
			Code:      clierrors.ExitTimeout,
			ErrorCode: "ERR-HOSTED-AGENT-TIMEOUT",
		}
	}
}

// HostedAgentNote is Musher's sentence on what is wrong with a hosted agent, or on what it
// waits for, or "".
func HostedAgentNote(agent *client.HostedAgent) string {
	switch {
	case agent.Attention != nil:
		return agent.Attention.Message
	case agent.Progress != nil:
		return agent.Progress.Message
	case agent.Readiness != nil && agent.Readiness.Status == client.HostedNotReady:
		return agent.Readiness.Message
	default:
		return ""
	}
}

// hostedFailure is what an error of a list of hosted agents, templates or models means. A
// 404 is that hosted agents are switched off for the organization.
func hostedFailure(message string, err error) error {
	if !IsNotFound(err) {
		return Failure(message, err)
	}

	return &clierrors.CLIError{
		Message: "This organization has no hosted agents",
		Hint:    "They may not be turned on for it. Choose another organization with --org",
		Code:    clierrors.ExitNotFound,
		Cause:   err,
	}
}
