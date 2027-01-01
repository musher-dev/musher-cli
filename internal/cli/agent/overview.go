package agent

import (
	"context"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/harness"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/platform"
	"github.com/musher-dev/musher-cli/internal/wording"
)

var findsAgent = []string{"list_organizations", "list_organization_agents", "list_hosted_agents"}

func newAgentListCmd(factory kit.Factory) *cobra.Command {
	hidden := false

	return kit.NewListCmd(factory, &kit.ListSpec[platform.AgentEntry]{
		Use:   "list",
		Short: "List the organization's agents, and how each is",
		Long: `List the organization's agents: those Musher hosts, and those that run elsewhere.

An agent that runs elsewhere says itself how it is. One that is not reporting may
still be working. Members' own agents are listed when you may see them.`,
		Example: `  musher agent list
  musher agent list --json | jq -r '.data[] | select(.isHosted) | .displayName'`,
		Operations: findsAgent,
		Things:     "agents",
		Whole:      true,
		Empty:      "No agents yet. Add one in the Console, or start one here with 'musher agent run'.",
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
				out.Muted("You may not see hosted agents here, so some can be missing and the state of others is not known.")
			}
		},
	})
}

func newAgentGetCmd(factory kit.Factory) *cobra.Command {
	return kit.NewGetCmd(factory, &kit.GetSpec[*platform.AgentOverview]{
		Use:   "get <agent>",
		Short: "Get how an agent is and which desk it staffs",
		Long: `Get an agent: what runs it, how it is and which desk it staffs.

Name the agent by its slug, its name or its id.`,
		Example: `  musher agent get atlas
  musher agent get atlas --json | jq '.health.conditions'`,
		Operations: kit.Also(findsAgent, "get_agent_health_report", "get_agent_staffing", "get_desk"),
		Fetch: func(ctx context.Context, c *kit.Call) (*platform.AgentOverview, error) {
			return c.GetAgent(ctx, c.Name)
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

	return "elsewhere"
}

// agentState says in a few words how an agent is, or "" when that is not known.
func agentState(entry *platform.AgentEntry, now time.Time) string {
	switch {
	case entry.HostedAgent != nil:
		return hostedState(entry.HostedAgent)
	case entry.IsHosted:
		return ""
	case entry.Agent.Reporting != nil:
		return reportingState(entry.Agent.Reporting, now)
	default:
		return wording.Phrase(entry.Agent.ConnectionStatus)
	}
}

func hostedState(hosted *client.HostedAgent) string {
	state := wording.Phrase(hosted.Phase)

	switch {
	case hosted.Attention != nil:
		return state + ", needs a look"
	case hosted.Readiness != nil && hosted.Readiness.Status == client.HostedNotReady:
		return state + ", cannot answer"
	case hosted.StopReason != "":
		return state + " (" + wording.Phrase(hosted.StopReason) + ")"
	default:
		return state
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

	kit.WriteFields(out, fields)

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

func harnessOf(reported *client.AgentHarness) string {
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
		switch {
		case hosted.Attention != nil:
			notes = append(notes, hosted.Attention.Message)
		case hosted.Progress != nil:
			notes = append(notes, hosted.Progress.Message)
		case hosted.Readiness != nil && hosted.Readiness.Status == client.HostedNotReady:
			notes = append(notes, hosted.Readiness.Message)
		}
	}

	if agent.Health != nil {
		for index := range agent.Health.Conditions {
			if check := &agent.Health.Conditions[index]; check.Status == client.ConditionFalse {
				notes = append(notes, check.Message)
			}
		}
	}

	return notes
}
