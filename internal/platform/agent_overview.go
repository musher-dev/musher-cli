package platform

import (
	"context"
	"strings"
	"time"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// AgentOverviewAPI reads which agents there are, and how each is.
type AgentOverviewAPI interface {
	ListAgents(ctx context.Context, orgID string, limit int, cursor string) (*client.Page[client.Agent], error)
	ListHostedAgents(ctx context.Context, orgID string, limit int, cursor string) (*client.Page[client.HostedAgent], error)
	GetAgentHealth(ctx context.Context, orgID, agentID string) (*client.AgentHealth, error)
	GetAgentStaffing(ctx context.Context, orgID, agentID string) (*client.Staffing, error)
	GetHostedAgentUsage(ctx context.Context, orgID, agentID string, from, until time.Time) (*client.HostedAgentUsage, error)
	GetHostedAgentCost(ctx context.Context, orgID, agentID string, from, until time.Time) (*client.HostedAgentCost, error)
}

// AgentEntry is one agent with what runs it. Agent is null for a hosted agent that runs as
// nobody, such as a member's own. HostedAgent is null for an agent that runs elsewhere, and
// for one whose hosted agent the caller may not see.
type AgentEntry struct {
	DisplayName string              `json:"displayName"`
	IsHosted    bool                `json:"isHosted"`
	Agent       *client.Agent       `json:"agent"`
	HostedAgent *client.HostedAgent `json:"hostedAgent"`
}

// AgentOverview is an agent with how it last said it is, and its desk.
type AgentOverview struct {
	AgentEntry

	// Health is null for an agent that never reported, and for one that Musher runs.
	Health *client.AgentHealth `json:"health"`
	// Desk is null for an agent that staffs none, and when DeskHidden.
	Desk *AgentDesk `json:"desk"`
	// DeskHidden says that the caller may not see which desk it staffs.
	DeskHidden bool `json:"deskHidden"`
	// Usage and Cost are since the month began. Each is null for an agent that runs
	// elsewhere, and when the caller may not read it.
	Usage *client.HostedAgentUsage `json:"usage"`
	Cost  *client.HostedAgentCost  `json:"cost"`
}

// AgentDesk is the desk that an agent staffs. Its names are "" when the caller may not
// read the desk.
type AgentDesk struct {
	ID        string         `json:"id"`
	Handle    string         `json:"handle,omitempty"`
	Name      string         `json:"name,omitempty"`
	StaffedAt client.APITime `json:"staffedAt"`
}

// ListAgents lists every agent of the organization, and the hosted agents that run as none
// of them behind. hidden says that the caller may not see hosted agents.
func (s *Service) ListAgents(ctx context.Context) (entries []AgentEntry, hidden bool, err error) {
	organization, err := s.Organization(ctx)
	if err != nil {
		return nil, false, err
	}

	agents, agentsErr := all(ctx, func(ctx context.Context, limit int, cursor string) (*client.Page[client.Agent], error) {
		return s.api.ListAgents(ctx, organization.ID, limit, cursor)
	})
	if agentsErr != nil && !IsNotFound(agentsErr) {
		return nil, false, Failure("Could not list agents", agentsErr)
	}

	hosted, hostedErr := all(ctx, func(ctx context.Context, limit int, cursor string) (*client.Page[client.HostedAgent], error) {
		return s.api.ListHostedAgents(ctx, organization.ID, limit, cursor)
	})
	hidden = statusOf(hostedErr) == statusForbidden

	switch {
	case hostedErr == nil || hidden:
	case !IsNotFound(hostedErr):
		return nil, false, Failure("Could not list the agents that Musher runs", hostedErr)
	case agentsErr != nil:
		// Each is a 404 while it is switched off for the organization.
		return nil, false, &clierrors.CLIError{
			Message: "This organization has no agents to show",
			Hint:    "Agents may not be turned on for it. Choose another organization with --org",
			Code:    clierrors.ExitNotFound,
			Cause:   agentsErr,
		}
	}

	return joinAgents(agents, hosted), hidden, nil
}

func joinAgents(agents []client.Agent, hosted []client.HostedAgent) []AgentEntry {
	entries := make([]AgentEntry, 0, len(agents)+len(hosted))
	joined := map[string]bool{}

	for index := range agents {
		agent := &agents[index]
		entry := AgentEntry{DisplayName: agent.DisplayName, IsHosted: agent.RunsOnHostedAgentID != "", Agent: agent}

		for at := range hosted {
			if hosted[at].ID == agent.RunsOnHostedAgentID || hosted[at].BacksTeammateID == agent.ID {
				entry.IsHosted, entry.HostedAgent = true, &hosted[at]
				joined[hosted[at].ID] = true
			}
		}

		entries = append(entries, entry)
	}

	for index := range hosted {
		if !joined[hosted[index].ID] {
			entries = append(entries, AgentEntry{DisplayName: hosted[index].DisplayName, IsHosted: true, HostedAgent: &hosted[index]})
		}
	}

	return entries
}

// GetAgent reads one agent, found by its slug, its name, or the ID of it or of what runs
// it. For one that Musher runs it also reads what it used and cost since the month began.
func (s *Service) GetAgent(ctx context.Context, wanted string, now time.Time) (*AgentOverview, error) {
	entry, err := s.findAgent(ctx, strings.TrimSpace(wanted))
	if err != nil {
		return nil, err
	}

	overview := &AgentOverview{AgentEntry: *entry}
	if err := s.addHosting(ctx, overview, now.UTC()); err != nil {
		return nil, err
	}

	if entry.Agent == nil {
		return overview, nil
	}

	if !entry.IsHosted {
		health, healthErr := s.api.GetAgentHealth(ctx, s.organization.ID, entry.Agent.ID)
		if healthErr != nil && !IsNotFound(healthErr) {
			return nil, Failure("Could not read how the agent is", healthErr)
		}

		if healthErr == nil {
			overview.Health = health
		}
	}

	return overview, s.addDesk(ctx, overview)
}

// addHosting says what an agent that Musher runs used and cost since the month began. Who may
// see the agent and not its bill gets the rest.
func (s *Service) addHosting(ctx context.Context, overview *AgentOverview, now time.Time) error {
	if overview.HostedAgent == nil {
		return nil
	}

	id, month := overview.HostedAgent.ID, time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	unseen := func(err error) bool { return IsNotFound(err) || statusOf(err) == statusForbidden }

	usage, err := s.api.GetHostedAgentUsage(ctx, s.organization.ID, id, month, now)
	if err != nil && !unseen(err) {
		return Failure("Could not read what "+overview.DisplayName+" used", err)
	}

	cost, err := s.api.GetHostedAgentCost(ctx, s.organization.ID, id, month, now)
	if err != nil && !unseen(err) {
		return Failure("Could not read what "+overview.DisplayName+" cost", err)
	}

	overview.Usage, overview.Cost = usage, cost

	return nil
}

func (s *Service) findAgent(ctx context.Context, wanted string) (*AgentEntry, error) {
	entries, _, err := s.ListAgents(ctx)
	if err != nil {
		return nil, err
	}

	for index := range entries {
		if hosted := entries[index].HostedAgent; hosted != nil && strings.EqualFold(hosted.ID, wanted) {
			return &entries[index], nil
		}
	}

	found, err := lookup("agent", wanted, entries, func(entry *AgentEntry) named {
		if entry.Agent == nil {
			return named{id: entry.HostedAgent.ID, names: []string{entry.DisplayName}}
		}

		known := named{id: entry.Agent.ID, names: []string{entry.DisplayName}}
		if entry.Agent.Slug != "" {
			known.names = append(known.names, entry.Agent.Slug)
		}

		if hosted := entry.HostedAgent; hosted != nil && hosted.DisplayName != entry.DisplayName {
			known.names = append(known.names, hosted.DisplayName)
		}

		return known
	})
	if err != nil || found != nil {
		return found, err
	}

	return nil, &clierrors.CLIError{
		Message: "No agent with the slug, name or id " + wanted,
		Hint:    "See what exists with 'musher agent list'",
		Code:    clierrors.ExitNotFound,
	}
}

// addDesk says which desk the agent staffs.
func (s *Service) addDesk(ctx context.Context, overview *AgentOverview) error {
	staffing, err := s.api.GetAgentStaffing(ctx, s.organization.ID, overview.Agent.ID)

	switch {
	case err == nil:
	case IsNotFound(err):
		return nil
	case statusOf(err) == statusForbidden:
		overview.DeskHidden = true

		return nil
	default:
		return Failure("Could not read which desk the agent staffs", err)
	}

	overview.Desk = &AgentDesk{ID: staffing.DeskID, StaffedAt: staffing.StaffedAt}

	desk, err := s.api.GetDesk(ctx, s.organization.ID, staffing.DeskID)

	switch {
	case err == nil:
		overview.Desk.Handle, overview.Desk.Name = desk.Handle, desk.Name
	case !IsNotFound(err) && statusOf(err) != statusForbidden:
		return Failure("Could not read the agent's desk", err)
	}

	return nil
}
