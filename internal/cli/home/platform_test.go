package home

import (
	"context"
	"errors"
	"io"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/client/stream"
	"github.com/musher-dev/musher-cli/internal/platform"
	"github.com/musher-dev/musher-cli/internal/testutil/projecttest"
	"github.com/musher-dev/musher-cli/internal/tui"
)

// unscripted has every route, one level below what a fake scripts.
type unscripted struct{ platform.API }

// fakePlatformAPI is a fakeReader plus the detail and action routes.
type fakePlatformAPI struct {
	unscripted
	*fakeReader

	deployment *client.Deployment
	getErr     error
	activity   []client.Activity
	actionErr  error
	actions    []string
	minter     stream.Minter
	opener     stream.Opener
}

func (f *fakePlatformAPI) GetDeployment(context.Context, string) (*client.Deployment, error) {
	return f.deployment, f.getErr
}

func (f *fakePlatformAPI) ListActivity(context.Context, string, int, string) (*client.Page[client.Activity], error) {
	return &client.Page[client.Activity]{Data: f.activity}, nil
}

func (f *fakePlatformAPI) RollNodes(_ context.Context, id, action, _ string, _ []string) (*client.Deployment, error) {
	f.actions = append(f.actions, id+":"+action)

	return nil, f.actionErr
}

func (f *fakePlatformAPI) DeploymentLogs(string) (stream.Minter, stream.Opener) {
	return f.minter, f.opener
}

func tuiPlatformOf(api platform.API) *tuiPlatform {
	return &tuiPlatform{service: platform.New(api, platform.Scope{})}
}

func newFakePlatform() *fakePlatformAPI {
	return &fakePlatformAPI{
		fakeReader: &fakeReader{
			orgs:         oneOrg(),
			environments: []client.Environment{{ID: "env-1", Slug: "production", Name: "Production"}},
			deployments: []client.Deployment{
				{
					Metadata: client.DeploymentMetadata{ID: "d1", Name: "web"}, Spec: client.DeploymentSpec{EnvironmentID: "env-1"},
					Status: client.DeploymentStatus{Phase: "ACTIVE"},
				},
				{Metadata: client.DeploymentMetadata{ID: "d2", Name: "old"}, Status: client.DeploymentStatus{Phase: platform.PhaseDeleted}},
			},
			endpoints: projecttest.LiveEndpoint(),
			replicas:  []client.ReplicaGroup{{Node: "web", Desired: 1, Ready: 1}},
			logs: []client.LogEntry{
				{ID: "2", Message: "second"},
				{ID: "1", Message: "first"},
			},
		},
		deployment: &client.Deployment{
			Metadata: client.DeploymentMetadata{ID: "d1", Name: "web"},
			Spec:     client.DeploymentSpec{EnvironmentID: "env-1"},
			Status: client.DeploymentStatus{Phase: "ACTIVE", Reason: "ok", AllowedActions: client.AllowedActions{
				{Action: "REDEPLOY", IsAllowed: false, Reason: "suspended"},
			}},
		},
		activity: []client.Activity{{EventKind: "deployment.became_active"}},
	}
}

func TestTUIPlatformListAndDetail(t *testing.T) {
	t.Parallel()

	api := newFakePlatform()
	adapter := tuiPlatformOf(api)

	rows, err := adapter.ListDeployments(t.Context())
	if err != nil {
		t.Fatalf("ListDeployments() error = %v", err)
	}

	if len(rows) != 1 || rows[0].Name != "web" || rows[0].Environment != "Production" {
		t.Errorf("rows = %+v, want web in Production without the deleted one", rows)
	}

	detail, err := adapter.GetDeployment(t.Context(), "d1")
	if err != nil {
		t.Fatalf("GetDeployment() error = %v", err)
	}

	if detail.Summary.URL != "https://api.acme.dev" || len(detail.Replicas) != 1 || len(detail.Activity) != 1 ||
		detail.Reason != "ok" || detail.RedeployBlocked != "suspended" {
		t.Errorf("detail = %+v", detail)
	}

	if err := adapter.Redeploy(t.Context(), "d1"); err != nil || api.actions[0] != "d1:"+client.ActionRedeploy {
		t.Errorf("Redeploy() = %v, actions = %v", err, api.actions)
	}

	api.actionErr = errors.New("nope")

	if err := adapter.Redeploy(t.Context(), "d1"); err == nil {
		t.Error("a failed redeploy should be reported")
	}
}

func TestTUIPlatformUnauthenticated(t *testing.T) {
	t.Parallel()

	api := newFakePlatform()
	api.orgsErr = client.ErrUnauthenticated

	_, err := tuiPlatformOf(api).ListDeployments(t.Context())
	if !errors.Is(err, tui.ErrNotAuthenticated) {
		t.Errorf("error = %v, want tui.ErrNotAuthenticated", err)
	}

	api = newFakePlatform()
	api.getErr = client.ErrUnauthenticated

	if _, err := tuiPlatformOf(api).GetDeployment(t.Context(), "d1"); !errors.Is(err, tui.ErrNotAuthenticated) {
		t.Errorf("error = %v, want tui.ErrNotAuthenticated", err)
	}

	api = newFakePlatform()
	api.listErr = errors.New("down")

	if _, err := tuiPlatformOf(api).ListDeployments(t.Context()); err == nil || errors.Is(err, tui.ErrNotAuthenticated) {
		t.Errorf("error = %v, want a plain failure", err)
	}
}

func TestRedeployBlocked(t *testing.T) {
	t.Parallel()

	if got := redeployBlocked(nil); got != "" {
		t.Errorf("no permission set should allow, got %q", got)
	}

	if got := redeployBlocked(client.AllowedActions{{Action: "redeploy", IsAllowed: true}}); got != "" {
		t.Errorf("allowed = %q", got)
	}

	if got := redeployBlocked(client.AllowedActions{{Action: "REDEPLOY"}}); got == "" {
		t.Error("a refused redeploy without a reason still needs one")
	}
}

func TestTUIPlatformRecentLogsOldestFirst(t *testing.T) {
	t.Parallel()

	entries, err := tuiPlatformOf(newFakePlatform()).RecentLogs(t.Context(), "d1", "RUNTIME", 10)
	if err != nil || len(entries) != 2 || entries[0].Message != "first" {
		t.Errorf("RecentLogs() = %+v, %v", entries, err)
	}

	api := newFakePlatform()
	api.logsErr = client.ErrUnauthenticated

	if _, err := tuiPlatformOf(api).RecentLogs(t.Context(), "d1", "", 1); !errors.Is(err, tui.ErrNotAuthenticated) {
		t.Errorf("error = %v", err)
	}
}

// sseSource serves one SSE body per open, minting a fresh ticket each time.
type sseSource struct {
	mu      sync.Mutex
	mints   int
	tickets []string
	query   url.Values
	body    string
}

func (s *sseSource) MintTicket(context.Context) (string, time.Duration, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.mints++

	return "ticket-" + string(rune('0'+s.mints)), 10 * time.Second, nil
}

func (s *sseSource) Open(ctx context.Context, ticket, _ string, query url.Values) (io.ReadCloser, error) {
	s.mu.Lock()
	s.tickets = append(s.tickets, ticket)
	s.query = query
	s.mu.Unlock()

	reader, writer := io.Pipe()

	go func() {
		_, _ = io.WriteString(writer, s.body)

		<-ctx.Done()
		writer.Close()
	}()

	return reader, nil
}

func TestTUIPlatformTailLogs(t *testing.T) {
	t.Parallel()

	source := &sseSource{body: ": ping\n\ndata: {\"id\":\"1\",\"message\":\"hello\"}\n\ndata: not-json\n\n"}
	api := newFakePlatform()
	api.minter, api.opener = source, source

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	var got []string

	err := tuiPlatformOf(api).TailLogs(ctx, "d1", "system", func(entry client.LogEntry) {
		got = append(got, entry.Message)

		cancel()
	})
	if err != nil {
		t.Fatalf("TailLogs() error = %v, want nil on cancel", err)
	}

	if len(got) != 1 || got[0] != "hello" {
		t.Errorf("lines = %v", got)
	}

	if source.query.Get("stream") != "SYSTEM" || source.tickets[0] != "ticket-1" {
		t.Errorf("query = %v, tickets = %v", source.query, source.tickets)
	}

	// No stream source is a failure, not a hang.
	if err := tuiPlatformOf(newFakePlatform()).TailLogs(t.Context(), "d1", "", func(client.LogEntry) {}); err == nil {
		t.Error("a missing stream source should be reported")
	}
}
