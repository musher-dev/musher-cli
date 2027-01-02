package client_test

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/healthreport"
)

// The example of the wire contract, member by member.
const healthReportJSON = `{"reporter":{"reporterId":"3f0f7b1e-6f0a-4c55-9a35-0a8a7f7d2c11","startedAt":"2026-12-26T14:00:00Z",` +
	`"version":"0.8.0","operatingSystem":"LINUX"},` +
	`"harness":{"kind":"CLAUDE_CODE","version":"2.1.354","signInExpiresAt":null},` +
	`"working":{"state":"WAITING","since":"2026-12-26T14:05:00Z","conversationsWorking":0,"conversationsWaiting":1,"conversationsIdle":0},` +
	`"conditions":[{"type":"MACHINE_HEALTHY","status":"FALSE","reason":"DiskLow","since":"2026-12-26T14:05:00Z","resetsAt":null}],` +
	`"computer":{"vcpus":1.5,"cpuUsedPercent":null,"memoryTotalBytes":2147483648,"memoryUsedBytes":0,"diskTotalBytes":null,"diskUsedBytes":null},` +
	`"observedAt":"2026-12-26T14:06:00Z"}`

func healthReport() *healthreport.AgentHealthReport {
	version, reason := "2.1.354", healthreport.ReasonDiskLow
	vcpus, memory, used := 1.5, int64(2<<30), int64(0)
	at := func(minute int) client.APITime {
		return client.APITime{Time: time.Date(2026, 12, 26, 14, minute, 0, 0, time.UTC)}
	}

	return &healthreport.AgentHealthReport{
		Reporter: healthreport.AgentReporter{
			ReporterID: "3f0f7b1e-6f0a-4c55-9a35-0a8a7f7d2c11", StartedAt: at(0), Version: "0.8.0",
			OperatingSystem: healthreport.SystemLinux,
		},
		Harness: healthreport.AgentHarness{Kind: healthreport.HarnessClaudeCode, Version: &version},
		Working: healthreport.AgentWorking{State: healthreport.AgentWaits, Since: at(5), ConversationsWaiting: 1},
		Conditions: []healthreport.AgentCondition{
			{Type: healthreport.MachineHealthy, Status: healthreport.ConditionFalse, Reason: &reason, Since: at(5)},
		},
		Computer:   &healthreport.AgentComputer{VCPUs: &vcpus, MemoryTotalBytes: &memory, MemoryUsedBytes: &used},
		ObservedAt: at(6),
	}
}

func TestReportAgentHealth(t *testing.T) {
	t.Parallel()

	api, seen := recordingMock(t, http.StatusOK,
		`{"inForceUntil": "2026-12-26T14:11:00Z", "nextReportAfterSeconds": 60, "somethingNew": true}`)

	receipt, err := api.ReportAgentHealth(t.Context(), "org-1", healthReport())
	if err != nil {
		t.Fatalf("ReportAgentHealth() error = %v", err)
	}

	if receipt.NextReportAfterSeconds != 60 || receipt.InForceUntil.IsZero() {
		t.Errorf("receipt = %+v", receipt)
	}

	if seen.method != http.MethodPut || seen.path != "/v1/organizations/org-1/agents/mine/health-report" || seen.body != healthReportJSON {
		t.Errorf("request = %+v", seen)
	}
}

// TestReportAgentHealthIsTriedOnce: the next report replaces this one, so neither
// is it repeated nor does it name a key to repeat it under.
func TestReportAgentHealthIsTriedOnce(t *testing.T) {
	t.Parallel()

	var keys []string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		keys = append(keys, r.Header.Get("Idempotency-Key"))

		w.Header().Set("Retry-After", "120")
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	api, slept := retryClient(srv.URL, 4)

	_, err := api.ReportAgentHealth(t.Context(), "org-1", healthReport())

	var statusErr *client.HTTPStatusError
	if !errors.As(err, &statusErr) || statusErr.RetryAfter != 2*time.Minute {
		t.Errorf("error = %v, want one that says when to come back", err)
	}

	if len(keys) != 1 || keys[0] != "" || len(slept.recorded()) != 0 {
		t.Errorf("keys = %q, slept %v", keys, slept.recorded())
	}
}

// TestConflictsOfAHealthReportAreToldApart: both answers are a 409, and only the
// type of the problem says which one it is.
func TestConflictsOfAHealthReportAreToldApart(t *testing.T) {
	t.Parallel()

	for _, slug := range []string{client.SlugReporterSuperseded, client.SlugResourceConflict} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusConflict)
			fmt.Fprintf(w, `{"type": "https://api.musher.dev/errors/%s", "status": 409, "detail": "x"}`, slug)
		}))

		api, _ := retryClient(srv.URL, 4)

		_, err := api.ReportAgentHealth(t.Context(), "org-1", healthReport())
		if got := client.ProblemOf(err).Slug(); got != slug {
			t.Errorf("slug = %q, want %q", got, slug)
		}

		srv.Close()
	}
}
