package platform_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/healthreport"
	"github.com/musher-dev/musher-cli/internal/platform"
)

// fakeAgents takes health reports, or refuses them with err.
type fakeAgents struct {
	platform.API

	err  error
	sent []string
}

func (*fakeAgents) ListOrganizations(context.Context) ([]client.Organization, error) {
	return acme(), nil
}

func (f *fakeAgents) ReportAgentHealth(
	_ context.Context, orgID string, report *healthreport.AgentHealthReport,
) (*healthreport.AgentHealthReceipt, error) {
	f.sent = append(f.sent, orgID+" "+report.Working.State)

	return &healthreport.AgentHealthReceipt{NextReportAfterSeconds: 60}, f.err
}

func reportOnce(t *testing.T, refused error) (*healthreport.AgentHealthReceipt, *clierrors.CLIError) {
	t.Helper()

	api := &fakeAgents{err: refused}
	report := &healthreport.AgentHealthReport{Working: healthreport.AgentWorking{State: healthreport.AgentIdle}}

	receipt, err := platform.New(api, platform.Scope{}).ReportAgentHealth(t.Context(), report)

	if len(api.sent) != 1 || api.sent[0] != "org-1 IDLE" {
		t.Errorf("sent = %q", api.sent)
	}

	var cliErr *clierrors.CLIError
	if err != nil && !clierrors.As(err, &cliErr) {
		t.Fatalf("error = %v, want a CLIError", err)
	}

	return receipt, cliErr
}

func TestReportAgentHealth(t *testing.T) {
	t.Parallel()

	receipt, err := reportOnce(t, nil)
	if err != nil || receipt == nil || receipt.NextReportAfterSeconds != 60 {
		t.Errorf("got %+v, %v", receipt, err)
	}
}

// TestOnlyOneConflictMeansSuperseded: the exit code that ends a reporter for good
// belongs to one type of problem, and not to every 409.
func TestOnlyOneConflictMeansSuperseded(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		refused error
		code    int
		hint    string
	}{
		"a later reporter took over": {
			refusal(http.StatusConflict, "agent-reporter-superseded", nil), clierrors.ExitSuperseded, "stop the other",
		},
		"the agent runs on Musher": {refusal(http.StatusConflict, "resource-conflict", nil), clierrors.ExitConflict, ""},
		"a conflict of no type":    {&client.HTTPStatusError{Status: http.StatusConflict}, clierrors.ExitConflict, ""},
		"not the agent's own key":  {refusal(http.StatusForbidden, "forbidden", nil), clierrors.ExitPermission, "the agent's own key"},
		"not offered yet":          {refusal(http.StatusNotFound, "not-found", nil), clierrors.ExitNotFound, "not be turned on"},
		"refused as it is":         {refusal(http.StatusUnprocessableEntity, "validation-error", nil), clierrors.ExitInvalidSpec, ""},
		"signed out":               {refusal(http.StatusUnauthorized, "unauthorized", nil), clierrors.ExitAuth, ""},
		"no answer":                {&client.RequestError{Cause: errors.New("refused")}, clierrors.ExitNetwork, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := reportOnce(t, test.refused)
			if err == nil || err.Code != test.code || !strings.Contains(err.Hint, test.hint) {
				t.Errorf("got %+v, want exit code %d", err, test.code)
			}
		})
	}
}
