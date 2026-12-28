package platform_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/client/stream"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/platform"
)

// fakeAPI scripts the routes the use cases call. A route a test does not script
// is the embedded nil interface, and calling it panics.
type fakeAPI struct {
	platform.API

	organizations []client.Organization
	orgsErr       error
	environments  []client.Environment
	envErr        error
	deployments   []client.Deployment
	listErr       error
	filter        client.DeploymentFilter
	// states is served one entry per read by name, the last one again and again.
	states     []*client.Deployment
	readErr    error
	partsErr   error
	logs       []client.LogEntry
	logsErr    error
	actionErr  error
	minter     stream.Minter
	opener     stream.Opener
	orgLookups int
	reads      int
	logStream  string
	action     string
}

func (f *fakeAPI) ListOrganizations(context.Context) ([]client.Organization, error) {
	f.orgLookups++

	return f.organizations, f.orgsErr
}

func (f *fakeAPI) ListEnvironments(context.Context, string, string) ([]client.Environment, error) {
	return f.environments, f.envErr
}

func (f *fakeAPI) ListDeployments(
	_ context.Context, _ string, filter client.DeploymentFilter, _ int, _ string,
) (*client.Page[client.Deployment], error) {
	f.filter = filter

	return &client.Page[client.Deployment]{Data: f.deployments}, f.listErr
}

// GetDeploymentByName answers as the platform does: without the parts of the status
// that it works out only for a read by ID.
func (f *fakeAPI) GetDeploymentByName(context.Context, string, string) (*client.Deployment, error) {
	if f.readErr != nil {
		return nil, f.readErr
	}

	lean := *f.states[0]
	lean.Status = client.DeploymentStatus{Phase: lean.Status.Phase}

	return &lean, nil
}

func (f *fakeAPI) GetDeployment(context.Context, string) (*client.Deployment, error) {
	if f.readErr != nil {
		return nil, f.readErr
	}

	f.reads++

	return f.states[min(f.reads, len(f.states))-1], nil
}

func (f *fakeAPI) ListEndpoints(context.Context, string, string) ([]client.Endpoint, error) {
	return []client.Endpoint{{PublicURL: "https://api.acme.dev"}}, f.partsErr
}

func (f *fakeAPI) ListReplicas(context.Context, string) ([]client.ReplicaGroup, error) {
	return []client.ReplicaGroup{{Node: "api"}}, f.partsErr
}

func (f *fakeAPI) ListActivity(context.Context, string, int, string) (*client.Page[client.Activity], error) {
	return &client.Page[client.Activity]{Data: []client.Activity{{EventKind: "created"}}}, f.partsErr
}

func (f *fakeAPI) RollNodes(_ context.Context, deploymentID, action, reason string, _ []string) (*client.Deployment, error) {
	f.action = strings.Join([]string{deploymentID, action, reason}, " ")

	return nil, f.actionErr
}

func (f *fakeAPI) ListLogEntries(_ context.Context, _, logStream string, _ int) (*client.Page[client.LogEntry], error) {
	f.logStream = logStream

	return &client.Page[client.LogEntry]{Data: f.logs}, f.logsErr
}

func (f *fakeAPI) DeploymentLogs(string) (stream.Minter, stream.Opener) { return f.minter, f.opener }

func acme() []client.Organization {
	return []client.Organization{{ID: "org-1", Name: "Acme", Handle: "acme"}}
}

func seen(phase, readiness string) *client.Deployment {
	return &client.Deployment{
		Metadata: client.DeploymentMetadata{ID: "dep-1", Name: "api"},
		Spec:     client.DeploymentSpec{EnvironmentID: "env-1"},
		Status:   client.DeploymentStatus{Phase: phase, Readiness: readiness},
	}
}

func wantCode(t *testing.T, err error, code int) *clierrors.CLIError {
	t.Helper()

	var cliErr *clierrors.CLIError
	if !clierrors.As(err, &cliErr) || cliErr.Code != code {
		t.Fatalf("err = %v, want exit code %d", err, code)
	}

	return cliErr
}

func TestResolveOrganization(t *testing.T) {
	t.Parallel()

	api := &fakeAPI{organizations: []client.Organization{
		{ID: "org-1", Name: "Acme", Handle: "acme"},
		{ID: "org-2", Name: "Other", Handle: "other"},
		{ID: "org-3", Name: "acme"},
		{ID: "org-4", Name: "Twin", Handle: "twin-a"},
		{ID: "org-5", Name: "Twin", Handle: "twin-b"},
	}}

	tests := map[string]string{
		"":       "org-1",
		"org-2":  "org-2",
		"other":  "org-2",
		"OTHER":  "org-2",
		"Acme":   "org-1",
		"twin-b": "org-5",
	}

	for wanted, want := range tests {
		t.Run(wanted, func(t *testing.T) {
			t.Parallel()

			found, err := platform.ResolveOrganization(t.Context(), &fakeAPI{organizations: api.organizations}, wanted)
			if err != nil || found.ID != want {
				t.Fatalf("ResolveOrganization(%q) = %+v, %v, want %s", wanted, found, err, want)
			}
		})
	}

	for _, wanted := range []string{"Twin", "acme"} {
		_, err := platform.ResolveOrganization(t.Context(), api, wanted)
		if cliErr := wantCode(t, err, clierrors.ExitUsage); !strings.Contains(cliErr.Message, "org-") {
			t.Errorf("message = %q, want the matches listed", cliErr.Message)
		}
	}

	_, err := platform.ResolveOrganization(t.Context(), api, "missing")
	wantCode(t, err, clierrors.ExitNotFound)
}

func TestResolveOrganizationFailures(t *testing.T) {
	t.Parallel()

	_, err := platform.ResolveOrganization(t.Context(), &fakeAPI{}, "")
	wantCode(t, err, clierrors.ExitPermission)

	refused := &fakeAPI{orgsErr: &client.HTTPStatusError{Operation: "test", Status: 401}}
	_, err = platform.ResolveOrganization(t.Context(), refused, "")
	wantCode(t, err, clierrors.ExitAuth)
}

func TestServiceLooksItsOrganizationUpOnce(t *testing.T) {
	t.Parallel()

	api := &fakeAPI{organizations: acme()}
	service := platform.New(api, platform.Scope{Organization: "acme"})

	for range 2 {
		if organization, err := service.Organization(t.Context()); err != nil || organization.ID != "org-1" {
			t.Fatalf("Organization() = %+v, %v", organization, err)
		}
	}

	if api.orgLookups != 1 {
		t.Errorf("lookups = %d, want 1", api.orgLookups)
	}
}

func TestEnvironment(t *testing.T) {
	t.Parallel()

	environments := []client.Environment{
		{ID: "env-1", Slug: "preview", Name: "Preview"},
		{ID: "env-2", Slug: "production", Name: "Production", IsDefault: true},
	}

	for wanted, want := range map[string]string{"": "env-2", "preview": "env-1", "env-2": "env-2", "PRODUCTION": "env-2"} {
		service := platform.New(
			&fakeAPI{organizations: acme(), environments: environments}, platform.Scope{Environment: wanted})

		if found, err := service.Environment(t.Context()); err != nil || found.ID != want {
			t.Errorf("Environment(%q) = %+v, %v, want %s", wanted, found, err, want)
		}
	}

	_, err := platform.ResolveEnvironment(t.Context(), &fakeAPI{environments: environments}, "org-1", "missing")
	if cliErr := wantCode(t, err, clierrors.ExitNotFound); !strings.Contains(cliErr.Hint, "Preview, Production") {
		t.Errorf("hint = %q, want what there is", cliErr.Hint)
	}

	_, err = platform.ResolveEnvironment(t.Context(), &fakeAPI{environments: environments[:1]}, "org-1", "")
	wantCode(t, err, clierrors.ExitUsage)

	_, err = platform.ResolveEnvironment(t.Context(), &fakeAPI{envErr: &client.HTTPStatusError{Status: 403}}, "org-1", "")
	wantCode(t, err, clierrors.ExitPermission)
}

func TestListDeployments(t *testing.T) {
	t.Parallel()

	created := time.Date(2026, 4, 1, 10, 0, 0, 0, time.UTC)
	gone := *seen(platform.PhaseDeleted, "")
	orphan := *seen("", "")
	orphan.Spec.EnvironmentID = "env-missing"

	live := *seen(platform.PhaseActive, platform.ReadinessReady)
	live.Metadata.CreatedAt = client.APITime{Time: created}

	api := &fakeAPI{
		organizations: acme(),
		environments:  []client.Environment{{ID: "env-1", Name: "Production"}},
		deployments:   []client.Deployment{live, gone, orphan},
	}
	service := platform.New(api, platform.Scope{})

	page, err := service.ListDeployments(t.Context(), platform.ListDeploymentsInput{})
	if err != nil || len(page.Data) != 2 {
		t.Fatalf("ListDeployments() = %+v, %v, want the deleted one hidden", page, err)
	}

	first := page.Data[0]
	if first.Environment != "Production" || !first.UpdatedAt.Equal(created) || page.Data[1].Environment != "" {
		t.Errorf("rows = %+v", page.Data)
	}

	api.envErr = clierrors.Errorf("boom")
	if page, err = service.ListDeployments(t.Context(), platform.ListDeploymentsInput{}); err != nil || len(page.Data) != 2 {
		t.Errorf("rows = %+v, %v, want the list to survive without environments", page, err)
	}

	api.listErr = &client.HTTPStatusError{Status: 403}
	_, err = service.ListDeployments(t.Context(), platform.ListDeploymentsInput{})
	wantCode(t, err, clierrors.ExitPermission)
}

func TestGetDeployment(t *testing.T) {
	t.Parallel()

	api := &fakeAPI{organizations: acme(), readErr: &client.HTTPStatusError{Status: 404}}
	service := platform.New(api, platform.Scope{})

	_, err := service.GetDeployment(t.Context(), "api")
	if cliErr := wantCode(t, err, clierrors.ExitNotFound); !strings.Contains(cliErr.Hint, "musher deployment list") {
		t.Errorf("hint = %q, want a pointer to musher deployment list", cliErr.Hint)
	}

	api.readErr = &client.HTTPStatusError{Status: 403}
	_, err = service.GetDeployment(t.Context(), "api")
	wantCode(t, err, clierrors.ExitPermission)

	_, err = service.GetDeploymentByID(t.Context(), "dep-1")
	wantCode(t, err, clierrors.ExitPermission)
}

// A name finds a deployment, and how it does comes from a read by its ID.
func TestGetDeploymentByNameKnowsHowItDoes(t *testing.T) {
	t.Parallel()

	failed := seen(platform.PhaseActive, platform.ReadinessNotReady)
	failed.Status.Health = "DEGRADED"
	failed.Status.Standing = &client.DeploymentStanding{IsFailed: true}

	service := platform.New(&fakeAPI{organizations: acme(), states: []*client.Deployment{failed}}, platform.Scope{})

	deployment, err := service.GetDeployment(t.Context(), "api")
	if err != nil {
		t.Fatalf("GetDeployment() error = %v", err)
	}

	status := &deployment.Status
	if status.Health != "DEGRADED" || status.Readiness != platform.ReadinessNotReady || status.Standing == nil || !status.Standing.IsFailed {
		t.Errorf("status = %+v, want its health, readiness and standing", status)
	}
}

func TestDescribeDeployment(t *testing.T) {
	t.Parallel()

	api := &fakeAPI{organizations: acme(), environments: []client.Environment{{ID: "env-1", Name: "Production"}}}
	service := platform.New(api, platform.Scope{})
	everything := platform.DetailOptions{Environment: true, Replicas: true, Activity: 5}

	detail, err := service.DescribeDeployment(t.Context(), seen(platform.PhaseActive, ""), everything)
	if err != nil || detail.Summary.Environment != "Production" ||
		len(detail.Endpoints) != 1 || len(detail.Replicas) != 1 || len(detail.Activity) != 1 {
		t.Fatalf("DescribeDeployment() = %+v, %v", detail, err)
	}

	api.partsErr = clierrors.Errorf("boom")

	detail, err = service.DescribeDeployment(t.Context(), seen(platform.PhaseActive, ""), everything)
	if err != nil || detail.Endpoints != nil || detail.Replicas != nil || detail.Activity != nil {
		t.Errorf("DescribeDeployment() = %+v, %v, want it to survive the parts it cannot read", detail, err)
	}
}

// phases records the phases a watch reports.
type phases []string

func (p *phases) PhaseChanged(_ time.Time, phase string) { *p = append(*p, phase) }

func TestWatchDeployment(t *testing.T) {
	t.Parallel()

	starting := seen(platform.PhaseProvisioning, platform.ReadinessNotReady)
	api := &fakeAPI{organizations: acme(), states: []*client.Deployment{
		starting, seen(platform.PhaseActive, platform.ReadinessReady),
	}}
	service := platform.New(api, platform.Scope{})
	quick := platform.WatchOptions{Interval: time.Millisecond}

	var reported phases

	last, outcome, err := service.WatchDeployment(t.Context(), starting, quick, &reported)
	if err != nil || outcome != platform.OutcomeSucceeded || last.Status.Phase != platform.PhaseActive {
		t.Fatalf("WatchDeployment() = %+v, %v, %v", last, outcome, err)
	}

	if want := []string{platform.PhaseProvisioning, platform.PhaseActive}; !slices.Equal(reported, want) {
		t.Errorf("phases = %v, want each change once: %v", reported, want)
	}

	api.readErr = &client.HTTPStatusError{Status: 403}
	_, _, err = service.WatchDeployment(t.Context(), starting, quick, platform.NopEvents{})
	wantCode(t, err, clierrors.ExitPermission)
}

func TestWatchDeploymentStopsWhenTheCallerLeaves(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	starting := seen(platform.PhaseProvisioning, "")

	last, outcome, err := platform.New(&fakeAPI{organizations: acme()}, platform.Scope{}).
		WatchDeployment(ctx, starting, platform.WatchOptions{}, platform.NopEvents{})
	if err != nil || outcome != platform.OutcomePending || last != starting {
		t.Fatalf("WatchDeployment() = %+v, %v, %v, want how it was last seen", last, outcome, err)
	}
}

func TestRedeployDeployment(t *testing.T) {
	t.Parallel()

	api := &fakeAPI{}
	service := platform.New(api, platform.Scope{})

	if err := service.RedeployDeployment(t.Context(), "dep-1", "why"); err != nil || api.action != "dep-1 redeploy why" {
		t.Errorf("action = %q, %v", api.action, err)
	}

	api.actionErr = &client.HTTPStatusError{Status: 403}

	wantCode(t, service.RedeployDeployment(t.Context(), "dep-1", ""), clierrors.ExitPermission)
}

func line(message, severity, replica string) client.LogEntry {
	return client.LogEntry{Message: message, Severity: severity, ReplicaID: replica}
}

func TestRecentLogs(t *testing.T) {
	t.Parallel()

	newestFirst := []client.LogEntry{
		line("fourth", "AUDIT", "r1"), line("third", "ERROR", "r2"), line("second", "WARNING", "r1"), line("first", "INFO", "r1"),
	}

	tests := []struct {
		name  string
		query platform.LogQuery
		want  string
	}{
		{name: "everything reads forwards", want: "first second third fourth"},
		{name: "one replica", query: platform.LogQuery{Replica: "R1"}, want: "first second fourth"},
		{
			name:  "a severity floor never hides an unknown severity",
			query: platform.LogQuery{Severity: "warn"}, want: "second third fourth",
		},
		{name: "above the platform's word for warn", query: platform.LogQuery{Severity: "error"}, want: "third fourth"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			api := &fakeAPI{logs: newestFirst}

			entries, err := platform.New(api, platform.Scope{}).RecentLogs(t.Context(), "dep-1", tt.query, 10)
			if err != nil {
				t.Fatalf("RecentLogs() error = %v", err)
			}

			messages := make([]string, 0, len(entries))
			for index := range entries {
				messages = append(messages, entries[index].Message)
			}

			if got := strings.Join(messages, " "); got != tt.want || api.logStream != client.LogStreamRuntime {
				t.Errorf("lines = %q of %s, want %q of RUNTIME", got, api.logStream, tt.want)
			}
		})
	}

	_, err := platform.New(&fakeAPI{logsErr: &client.HTTPStatusError{Status: 403}}, platform.Scope{}).
		RecentLogs(t.Context(), "dep-1", platform.LogQuery{}, 10)
	wantCode(t, err, clierrors.ExitPermission)
}

// oneStream is a log stream that serves its frames and completes.
type oneStream struct {
	frames string
	query  url.Values
}

func (o *oneStream) MintTicket(context.Context) (string, time.Duration, error) {
	return "ticket", time.Minute, nil
}

func (o *oneStream) Open(_ context.Context, _, _ string, query url.Values) (io.ReadCloser, error) {
	o.query = query

	return io.NopCloser(strings.NewReader(o.frames)), nil
}

func TestTailLogs(t *testing.T) {
	t.Parallel()

	wanted, err := json.Marshal(map[string]string{"message": "hello", "severity": "ERROR"})
	if err != nil {
		t.Fatal(err)
	}

	source := &oneStream{frames: "id: 1\nevent: log\ndata: not json\n\n" +
		"id: 2\nevent: log\ndata: {\"message\":\"quiet\",\"severity\":\"INFO\"}\n\n" +
		"id: 3\nevent: log\ndata: " + string(wanted) + "\n\nevent: stream.complete\ndata: {}\n\n"}
	service := platform.New(&fakeAPI{minter: source, opener: source}, platform.Scope{})

	var lines []string

	err = service.TailLogs(t.Context(), "dep-1", platform.LogQuery{Stream: "build", Severity: "ERROR"},
		func(entry *client.LogEntry) { lines = append(lines, entry.Message) })
	if err != nil || !slices.Equal(lines, []string{"hello"}) || source.query.Get("stream") != "BUILD" {
		t.Errorf("lines = %v of %v, %v, want the one that matches", lines, source.query, err)
	}

	err = platform.New(&fakeAPI{}, platform.Scope{}).
		TailLogs(t.Context(), "dep-1", platform.LogQuery{}, func(*client.LogEntry) {})
	wantCode(t, err, clierrors.ExitNetwork)
}

func TestFailure(t *testing.T) {
	t.Parallel()

	refused := platform.Failure("Could not list deployments", &client.HTTPStatusError{
		Status:  403,
		Problem: &client.Problem{Type: "https://api.musher.dev/errors/entitlement-required", Status: 403},
	})

	cliErr := wantCode(t, refused, clierrors.ExitEntitlement)
	if cliErr.ErrorCode != "ERR-API-ENTITLEMENT-REQUIRED" || cliErr.Message != "Could not list deployments" {
		t.Errorf("err = %+v", cliErr)
	}

	if again := platform.Failure("Deploy failed", refused); !errors.Is(again, cliErr) || !strings.HasPrefix(again.Error(), cliErr.Message) {
		t.Errorf("err = %v, want an error that already says what failed kept as it is", again)
	}

	wantCode(t, platform.Failure("Could not decode", clierrors.Errorf("unexpected end")), clierrors.ExitGeneral)

	for cause, code := range map[error]int{
		errors.New("dial tcp: refused"): clierrors.ExitNetwork,
		context.DeadlineExceeded:        clierrors.ExitTimeout,
		context.Canceled:                clierrors.ExitGeneral,
	} {
		wantCode(t, platform.Failure("Could not list", &client.RequestError{Operation: "http request", Cause: cause}), code)
	}
}

// TestFailureSaysHowLongToWait: a request that was asked to wait too long fails at
// once, and the hint is what tells a person when to come back.
func TestFailureSaysHowLongToWait(t *testing.T) {
	t.Parallel()

	busy := func(after time.Duration) error {
		return platform.Failure("Could not list deployments", &client.HTTPStatusError{Status: 429, RetryAfter: after})
	}

	if got, want := wantCode(t, busy(5*time.Minute), clierrors.ExitRateLimited).Hint, "Musher asked for 5m0s before another try"; got != want {
		t.Errorf("hint = %q, want %q", got, want)
	}

	// Part of a second is never rounded to earlier.
	if got := wantCode(t, busy(90*time.Second+time.Millisecond), clierrors.ExitRateLimited).Hint; !strings.Contains(got, "1m31s") {
		t.Errorf("hint = %q, want 1m31s", got)
	}

	// It is kept beside a hint of the command's own.
	api := &fakeWorklist{refuse: map[string]error{"take": &client.HTTPStatusError{Status: 429, RetryAfter: 5 * time.Minute}}}
	if _, err := take(t, api); !strings.Contains(wantCode(t, err, clierrors.ExitRateLimited).Hint, "5m0s before another try. It is safe") {
		t.Errorf("err = %v", err)
	}

	if got := wantCode(t, busy(0), clierrors.ExitRateLimited).Hint; got != "" {
		t.Errorf("hint = %q, want none", got)
	}
}

func TestListDeploymentsOfOneEnvironment(t *testing.T) {
	t.Parallel()

	api := &fakeAPI{
		organizations: []client.Organization{{ID: "org-1"}},
		environments:  []client.Environment{{ID: "env-1", Slug: "staging"}},
	}

	// The environment of the scope is where a deployment goes, and hides nothing.
	service := platform.New(api, platform.Scope{Environment: "staging"})

	if _, err := service.ListDeployments(t.Context(), platform.ListDeploymentsInput{}); err != nil || api.filter.EnvironmentID != "" {
		t.Errorf("filter = %+v, %v, want none", api.filter, err)
	}

	_, err := service.ListDeployments(t.Context(), platform.ListDeploymentsInput{Environment: "staging"})
	if err != nil || api.filter.EnvironmentID != "env-1" {
		t.Errorf("filter = %+v, %v, want the environment's ID", api.filter, err)
	}

	_, err = service.ListDeployments(t.Context(), platform.ListDeploymentsInput{Environment: "nowhere"})
	wantCode(t, err, clierrors.ExitNotFound)
}
