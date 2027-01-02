// Package agentoverview makes `musher agent list` and `musher agent get`, which say which agents
// the organization has, and how each is.
package agentoverview

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/buildinfo"
	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/harness"
	"github.com/musher-dev/musher-cli/internal/healthreport"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/platform"
	"github.com/musher-dev/musher-cli/internal/wording"
)

var findsAgent = []string{"list_organizations", "list_organization_agents", "list_hosted_agents"}

// Commands are the two, for `musher agent`.
func Commands(factory kit.Factory) []*cobra.Command {
	return []*cobra.Command{newAgentListCmd(factory), newAgentGetCmd(factory)}
}

func newAgentListCmd(factory kit.Factory) *cobra.Command {
	hidden := false

	return kit.NewListCmd(factory, &kit.ListSpec[platform.AgentEntry]{
		Use:   "list",
		Short: "List the organization's agents, and how each is",
		Long: `List the organization's agents: those Musher runs, and self-hosted ones.

A self-hosted agent runs on a machine of your own and says itself how it is. One
that is not reporting may still be working. Members' own agents are listed when you may see them.`,
		Example: `  musher agent list
  musher agent list --json | jq -r '.data[] | select(.isHosted) | .displayName'`,
		Operations: findsAgent,
		Things:     "agents",
		Whole:      true,
		Empty: "No agents yet. " + buildinfo.ByEdition("Create one with 'musher agent create'", "Create one in the Console") +
			", or start one here with 'musher agent run'.",
		Columns: []kit.Column[platform.AgentEntry]{
			{Title: "NAME", Value: func(e *platform.AgentEntry) string { return wording.OneLine(e.DisplayName) }},
			{Title: "SLUG", Value: slugOf},
			{Title: "RUNS ON", Value: runsOn},
			{Title: "STATE", Value: func(e *platform.AgentEntry) string { return agentState(e, time.Now()) }},
			{Title: "DOES", Value: titleOf},
		},
		Fetch: func(ctx context.Context, c *kit.Call, _ platform.PageInput) (*client.Page[platform.AgentEntry], error) {
			entries, some, err := c.ListAgents(ctx)
			hidden = some

			return &client.Page[platform.AgentEntry]{Data: entries}, err //nolint:wrapcheck // the use case says what failed
		},
		After: func(out *output.Writer) {
			if hidden {
				out.Muted("You may not see the agents that Musher runs here, so some can be missing and the state of others is not known.")
			}
		},
	})
}

func newAgentGetCmd(factory kit.Factory) *cobra.Command {
	return kit.NewGetCmd(factory, &kit.GetSpec[*platform.AgentOverview]{
		Use:   "get <agent>",
		Short: "Get how an agent is and which desk it staffs",
		Long: `Get an agent: what runs it, how it is and which desk it staffs. Name it by its
slug, its name or its id.

For an agent that Musher runs, it also says what the agent used and cost since the
month began, in UTC. The spend cap counts only what its model calls cost. Compute
and storage are billed beside that, and the hour that is still running is not in
them yet.`,
		Example: `  musher agent get atlas
  musher agent get atlas --json | jq '.health.conditions'`,
		Operations: kit.Also(findsAgent, "get_agent_health_report", "get_agent_staffing", "get_desk",
			"get_hosted_agent_usage", "get_hosted_agent_cost"),
		Fetch: func(ctx context.Context, c *kit.Call) (*platform.AgentOverview, error) {
			return c.GetAgent(ctx, c.Name, time.Now())
		},
		Text: func(out *output.Writer, agent *platform.AgentOverview) { renderAgent(out, agent, time.Now()) },
	})
}

func slugOf(entry *platform.AgentEntry) string {
	if entry.Agent == nil {
		return ""
	}

	return entry.Agent.Slug
}

func titleOf(entry *platform.AgentEntry) string {
	if entry.Agent == nil {
		if entry.HostedAgent.Personal {
			return "A member's own agent"
		}

		return ""
	}

	return wording.OneLine(entry.Agent.Title)
}

func runsOn(entry *platform.AgentEntry) string {
	if entry.IsHosted {
		return "Musher"
	}

	return "self-hosted"
}

// agentState says in a few words how an agent is, or "" when that is not known.
func agentState(entry *platform.AgentEntry, now time.Time) string {
	switch {
	case entry.HostedAgent != nil:
		return kit.HostedState(entry.HostedAgent)
	case entry.IsHosted:
		return ""
	case entry.Agent.Reporting != nil:
		return reportingState(entry.Agent.Reporting, now)
	default:
		return wording.Phrase(entry.Agent.ConnectionStatus)
	}
}

func reportingState(reporting *client.AgentReporting, now time.Time) string {
	if reporting.Status == client.AgentReportsNoMore && !reporting.LastReportedAt.IsZero() {
		return "not reporting for " + wording.RelativeAge(reporting.LastReportedAt.Time, now)
	}

	return wording.Phrase(reporting.Status)
}

// renderAgent writes an agent to stdout, for a person or an agent to read.
func renderAgent(out *output.Writer, agent *platform.AgentOverview, now time.Time) {
	entry := &agent.AgentEntry
	fields := [][2]string{
		{"Name", wording.OneLine(entry.DisplayName)},
		{"Slug", slugOf(entry)},
		{"Does", titleOf(entry)},
		{"Runs on", runsOn(entry)},
		{"State", agentState(entry, now)},
	}

	if entry.Agent != nil {
		fields = append(fields, [2]string{"Desk", deskOf(agent)})

		if entry.Agent.ConnectionStatus != "" {
			fields = append(fields, [2]string{"Sign-in", wording.Phrase(entry.Agent.ConnectionStatus)})
		}
	}

	if health := agent.Health; health != nil {
		fields = append(fields, [2]string{"Harness", harnessOf(&health.Harness)}, [2]string{"Work", workOf(health)})
	}

	kit.WriteFields(out, append(fields, hostingOf(agent)...))

	notes := notesOn(agent)
	if len(notes) == 0 {
		return
	}

	heading := "Needs a look:"
	if agent.Health != nil && agent.Health.Reporting.Status != client.AgentReports {
		heading = "In its last report:"
	}

	fmt.Fprintln(out.Out, "\n"+heading)

	for _, note := range notes {
		fmt.Fprintln(out.Out, "- "+wording.OneLine(note))
	}
}

// hostingOf says what an agent that Musher runs is made of, and what it used and cost.
func hostingOf(agent *platform.AgentOverview) [][2]string {
	hosted := agent.HostedAgent
	if hosted == nil {
		return nil
	}

	fields := [][2]string{
		{"ID", hosted.ID},
		{"Template", hosted.Template.Slug},
		{"Harness", hosted.Harness.Name + " " + hosted.Harness.Version},
		{"Model", hosted.Model.DisplayName + " (" + hosted.Model.Name + ")"},
	}

	if usage := agent.Usage; usage != nil {
		fields = append(fields,
			[2]string{"Model calls", fmt.Sprintf("%s of %s this month", kit.Dollars(usage.SpentThisMonthMicros), kit.Dollars(hosted.SpendCapMicros))},
			[2]string{"Requests", strconv.FormatInt(usage.Totals.Requests, 10) + " this month"})
	}

	if cost := agent.Cost; cost != nil {
		fields = append(fields,
			[2]string{"Compute", kit.HostedCost(cost.Compute) + " this month"},
			[2]string{"Storage", kit.HostedCost(cost.Storage) + " this month"})
	}

	return fields
}

func deskOf(agent *platform.AgentOverview) string {
	switch {
	case agent.DeskHidden:
		return "you may not see it"
	case agent.Desk == nil:
		return "none"
	case agent.Desk.Handle == "":
		return agent.Desk.ID
	default:
		return wording.OneLine(agent.Desk.Name) + " (" + agent.Desk.Handle + ")"
	}
}

func harnessOf(reported *healthreport.AgentHarness) string {
	name := wording.Phrase(reported.Kind)

	for _, known := range harness.All() {
		if wording.Phrase(known.Name()) == name {
			name = known.Product()
		}
	}

	if reported.Version != nil {
		name += " " + wording.OneLine(*reported.Version)
	}

	return name
}

// workOf is what the agent's conversations do, or did when it was last heard.
func workOf(health *client.AgentHealth) string {
	state := wording.Phrase(health.Working.State)
	if health.Reporting.Status != client.AgentReports {
		return state + ", when it last reported"
	}

	return state
}

// notesOn are Musher's sentences on what is wrong with an agent, or on what it waits for.
func notesOn(agent *platform.AgentOverview) []string {
	var notes []string

	if hosted := agent.HostedAgent; hosted != nil {
		if note := platform.HostedAgentNote(hosted); note != "" {
			notes = append(notes, note)
		}
	}

	if agent.Health != nil {
		for index := range agent.Health.Conditions {
			if check := &agent.Health.Conditions[index]; check.Status == healthreport.ConditionFalse {
				notes = append(notes, check.Message)
			}
		}
	}

	return notes
}
