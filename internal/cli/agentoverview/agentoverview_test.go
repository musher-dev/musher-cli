package agentoverview

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/healthreport"
	"github.com/musher-dev/musher-cli/internal/platform"
)

var runOverview = clitest.Against(func(service clitest.Service) []*cobra.Command {
	return []*cobra.Command{kit.NewNounCmd("agent", "", "", Commands(kit.Factory{Service: service})...)}
})

// staffRoom is an organization with a self-hosted agent, one that Musher runs, and
// a member's own.
type staffRoom struct {
	clitest.Acme

	agentsErr, hostedErr, healthErr, staffingErr, deskErr, billErr error
}

const (
	atlasID  = "01a29d08-cc0f-7d82-bd1e-59cf81f97126"
	hostedID = "01a29d08-cc0f-7d82-bd1e-59cf81f97127"
)

func refused(status int) error { return &client.HTTPStatusError{Status: status} }

func (s *staffRoom) ListAgents(context.Context, string, int, string) (*client.Page[client.Agent], error) {
	if s.agentsErr != nil {
		return nil, s.agentsErr
	}

	return &client.Page[client.Agent]{Data: []client.Agent{
		{
			ID: atlasID, Slug: "atlas", DisplayName: "Atlas", Title: "Answers tickets", ConnectionStatus: client.AgentConnected,
			Reporting: &client.AgentReporting{
				Status: client.AgentReportsNoMore, LastReportedAt: client.APITime{Time: time.Now().Add(-3 * time.Hour)},
			},
		},
		{ID: "agent-2", DisplayName: "Balto", Title: "Keeps the lights on", RunsOnHostedAgentID: hostedID},
	}}, nil
}

func (s *staffRoom) ListHostedAgents(context.Context, string, int, string) (*client.Page[client.HostedAgent], error) {
	if s.hostedErr != nil {
		return nil, s.hostedErr
	}

	return &client.Page[client.HostedAgent]{Data: []client.HostedAgent{
		{
			ID: hostedID, DisplayName: "Balto the second", BacksTeammateID: "agent-2", Phase: client.HostedRunning,
			SpendCapMicros: 20 * kit.Micros,
			Harness:        client.HostedAgentHarness{Name: "OpenClaw", Version: "1.2"},
			Model:          client.HostedAgentModelRef{Name: "anthropic/small", DisplayName: "Small"},
			Readiness:      &client.HostedAgentNote{Status: client.HostedNotReady, Message: "It waits for a machine with room."},
		},
		{ID: "hosted-2", DisplayName: "Sam's agent", Personal: true, Phase: client.HostedStopped, StopReason: "SPEND_CAP"},
	}}, nil
}

func (s *staffRoom) GetHostedAgentUsage(_ context.Context, _, _ string, from, _ time.Time) (*client.HostedAgentUsage, error) {
	if s.billErr != nil {
		return nil, s.billErr
	}

	if from.Day() != 1 || from.Hour() != 0 || from.Location() != time.UTC {
		return nil, errors.New("the month does not begin there")
	}

	usage := &client.HostedAgentUsage{SpentThisMonthMicros: 1_500_000}
	usage.Totals.Requests = 42

	return usage, nil
}

func (s *staffRoom) GetHostedAgentCost(context.Context, string, string, time.Time, time.Time) (*client.HostedAgentCost, error) {
	if s.billErr != nil {
		return nil, s.billErr
	}

	return &client.HostedAgentCost{
		Compute: client.HostedAgentCostPart{AmountMicros: 3_000_000, Unit: "usd"},
		Storage: client.HostedAgentCostPart{AmountMicros: 900, Unit: "usd"},
	}, nil
}

func (s *staffRoom) GetAgentHealth(_ context.Context, _, agentID string) (*client.AgentHealth, error) {
	if s.healthErr != nil {
		return nil, s.healthErr
	}

	if agentID != atlasID {
		return nil, refused(500)
	}

	version := "2.1.0"

	return &client.AgentHealth{
		Reporting: client.AgentReporting{Status: client.AgentReportsNoMore},
		Harness:   healthreport.AgentHarness{Kind: healthreport.HarnessClaudeCode, Version: &version},
		Working:   healthreport.AgentWorking{State: healthreport.AgentWaits},
		Conditions: []client.AgentHealthCheck{
			{Status: healthreport.ConditionTrue, Message: "Its disk has room."},
			{Status: healthreport.ConditionFalse, Message: "It is signed out of Claude Code."},
		},
	}, nil
}

func (s *staffRoom) GetAgentStaffing(context.Context, string, string) (*client.Staffing, error) {
	if s.staffingErr != nil {
		return nil, s.staffingErr
	}

	return &client.Staffing{ID: "staffing-1", DeskID: "desk-1"}, nil
}

func (s *staffRoom) GetDesk(context.Context, string, string) (*client.Desk, error) {
	if s.deskErr != nil {
		return nil, s.deskErr
	}

	return &client.Desk{ID: "desk-1", Handle: "support", Name: "Support"}, nil
}

// row is the line of a table that starts with a name, with single spaces.
func row(table, name string) string {
	for line := range strings.Lines(table) {
		if strings.HasPrefix(line, name) {
			return strings.Join(strings.Fields(line), " ")
		}
	}

	return ""
}

func TestAgentListSaysWhatRunsEachAndHowItIs(t *testing.T) {
	t.Parallel()

	stdout, _, err := runOverview(t, &staffRoom{}, "agent", "list")
	if err != nil {
		t.Fatal(err)
	}

	for name, want := range map[string]string{
		"Atlas": "Atlas atlas self-hosted not reporting for 3h Answers tickets",
		"Balto": "Balto - Musher running, cannot answer Keeps the lights on",
		"Sam's": "Sam's agent - Musher stopped (spend cap) A member's own agent",
	} {
		if got := row(stdout, name); got != want {
			t.Errorf("row = %q, want %q", got, want)
		}
	}

	if got := strings.Count(stdout, "Balto"); got != 1 {
		t.Errorf("Balto is listed %d times, want once", got)
	}
}

func TestAgentListWithoutHostedAgents(t *testing.T) {
	t.Parallel()

	stdout, stderr, err := runOverview(t, &staffRoom{hostedErr: refused(403)}, "agent", "list")
	if err != nil {
		t.Fatal(err)
	}

	if got, want := row(stdout, "Balto"), "Balto - Musher - Keeps the lights on"; got != want {
		t.Errorf("row = %q, want %q", got, want)
	}

	if !strings.Contains(stderr, "may not see the agents that Musher runs") {
		t.Errorf("stderr = %q, want why some are missing", stderr)
	}

	// Switched off is nothing to tell.
	_, stderr, err = runOverview(t, &staffRoom{hostedErr: refused(404)}, "agent", "list")
	if err != nil || strings.Contains(stderr, "may not see") {
		t.Errorf("stderr = %q, err = %v, want neither", stderr, err)
	}

	_, _, err = runOverview(t, &staffRoom{agentsErr: refused(404), hostedErr: refused(404)}, "agent", "list")
	clitest.WantExit(t, err, clierrors.ExitNotFound, "")

	_, _, err = runOverview(t, &staffRoom{agentsErr: refused(403)}, "agent", "list")
	clitest.WantExit(t, err, clierrors.ExitPermission, "")
}

func TestAgentGet(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		wanted string
		api    staffRoom
		want   []string
		none   []string
	}{
		"a self-hosted one": {
			wanted: "atlas",
			want: []string{
				"self-hosted", "Support (support)", "Claude Code 2.1.0", "waiting, when it last reported",
				"In its last report:\n- It is signed out of Claude Code.",
			},
			none: []string{"Its disk has room", "Template", "this month"},
		},
		"one that Musher runs": {
			wanted: "Balto",
			want: []string{
				"running, cannot answer", "Needs a look:\n- It waits for a machine with room.", "OpenClaw 1.2", "Small (anthropic/small)",
				"$1.50 of $20.00 this month", "42 this month", "$3.00 this month", "less than $0.01 this month",
			},
		},
		"by the name of what runs it": {wanted: "balto the second", want: []string{"OpenClaw 1.2"}},
		"a hidden bill": {
			wanted: "Balto", api: staffRoom{billErr: refused(403)},
			want: []string{"OpenClaw 1.2"}, none: []string{"this month"},
		},
		"by what runs it":    {wanted: hostedID, want: []string{"Balto"}},
		"a member's own":     {wanted: "Sam's agent", want: []string{"stopped (spend cap)"}, none: []string{"Desk"}},
		"one that says none": {wanted: "atlas", api: staffRoom{healthErr: refused(404), staffingErr: refused(404)}, want: []string{"none"}},
		"a hidden staffing":  {wanted: "atlas", api: staffRoom{staffingErr: refused(403)}, want: []string{"you may not see it"}},
		"a hidden desk":      {wanted: "atlas", api: staffRoom{deskErr: refused(403)}, want: []string{"desk-1"}},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			stdout, _, err := runOverview(t, &test.api, "agent", "get", test.wanted)
			if err != nil {
				t.Fatal(err)
			}

			for _, want := range test.want {
				if !strings.Contains(stdout, want) {
					t.Errorf("stdout = %q, want %q", stdout, want)
				}
			}

			clitest.WantNone(t, stdout, test.none...)
		})
	}

	_, _, err := runOverview(t, &staffRoom{}, "agent", "get", "nobody")
	clitest.WantExit(t, err, clierrors.ExitNotFound, "")
}

func TestAgentGetAsJSON(t *testing.T) {
	t.Parallel()

	stdout, _, err := runOverview(t, &staffRoom{}, "agent", "get", "atlas", "--json")
	if err != nil {
		t.Fatal(err)
	}

	var got platform.AgentOverview
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatal(err)
	}

	if got.IsHosted || got.Agent.ID != atlasID || got.Desk.Handle != "support" || len(got.Health.Conditions) != 2 {
		t.Errorf("agent = %+v, want Atlas with its desk and both conditions", got)
	}
}
