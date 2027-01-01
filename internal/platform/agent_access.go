package platform

import (
	"context"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// AgentAccessAPI sends what an agent says it reaches.
type AgentAccessAPI interface {
	ReportAgentAccess(ctx context.Context, orgID string, report *client.AgentAccessReport) (*client.AgentAccessReceipt, error)
}

// ReportAgentAccess says what the agent that is signed in reaches, in place of everything it
// said before. place says where in the file a JSON Pointer leads.
//
// Musher says where a report breaks a rule and never repeats the text there, which may be a
// credential. Its words are shown because of that.
func (s *Service) ReportAgentAccess(
	ctx context.Context, report *client.AgentAccessReport, place func(pointer string) string,
) (*client.AgentAccessReceipt, error) {
	organization, err := s.Organization(ctx)
	if err != nil {
		return nil, err
	}

	receipt, err := s.api.ReportAgentAccess(ctx, organization.ID, report)
	if err == nil {
		return receipt, nil
	}

	failure := Failure("Musher did not take the report, and kept the one it had", err)

	var cliErr *clierrors.CLIError
	if !clierrors.As(failure, &cliErr) {
		return nil, failure
	}

	if problem := client.ProblemOf(err); problem != nil {
		for index := range problem.Errors {
			item := &problem.Errors[index]
			cliErr.Details = append(cliErr.Details, place(item.Pointer)+": "+item.Text())
		}
	}

	switch statusOf(err) {
	case statusInvalid:
		cliErr.Hint = "Fix what is listed above. If one of them was a real credential, replace it, since it was sent"
	case statusForbidden:
		cliErr.Hint = "Only the agent itself can report. Sign in as the agent with 'musher auth login --agent <name>', or give its own key in MUSHER_API_KEY"
	case statusNotFound:
		cliErr.Hint = "Access reports may not be turned on for this organization yet"
	default:
	}

	return nil, cliErr
}
