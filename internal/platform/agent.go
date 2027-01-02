package platform

import (
	"context"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/healthreport"
)

// AgentAPI sends what an agent says about itself.
type AgentAPI interface {
	ReportAgentHealth(ctx context.Context, orgID string, report *healthreport.AgentHealthReport) (*healthreport.AgentHealthReceipt, error)
}

// ReportAgentHealth says how the agent that is signed in is, in place of its last
// report. Its error has the exit code clierrors.ExitSuperseded when a reporter of
// the same agent that started later is in force, and only then.
func (s *Service) ReportAgentHealth(
	ctx context.Context, report *healthreport.AgentHealthReport,
) (*healthreport.AgentHealthReceipt, error) {
	organization, err := s.Organization(ctx)
	if err != nil {
		return nil, err
	}

	receipt, err := s.api.ReportAgentHealth(ctx, organization.ID, report)
	if err == nil {
		return receipt, nil
	}

	if client.ProblemOf(err).Slug() == client.SlugReporterSuperseded {
		return nil, &clierrors.CLIError{
			Message: "Another reporter that started later reports for this agent now",
			Hint:    "One reporter speaks for an agent. If it should be this one, stop the other and start this one again",
			Code:    clierrors.ExitSuperseded,
			Cause:   err,
		}
	}

	failure := Failure("Musher did not take the report", err)

	var cliErr *clierrors.CLIError
	if !clierrors.As(failure, &cliErr) {
		return nil, failure
	}

	switch cliErr.Code {
	case clierrors.ExitPermission:
		cliErr.Hint = "Only the agent itself can report. Give this command the agent's own key in MUSHER_API_KEY"
	case clierrors.ExitNotFound:
		cliErr.Hint = "Agent health reports may not be turned on for this organization yet"
	default:
	}

	return nil, cliErr
}
