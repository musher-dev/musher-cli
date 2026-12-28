package authtest

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/musher-dev/musher-cli/internal/auth"
	"github.com/musher-dev/musher-cli/internal/config"
	"github.com/musher-dev/musher-cli/internal/testutil"
)

// Where an AgentPlatform answers.
const (
	OrganizationsPath = "/v1/organizations"
	AgentsPath        = "/v1/organizations/org-1/agents"
	MembersPath       = "/v1/organizations/org-1/members"
	RolePath          = "/v1/organizations/org-1/roles/role-1"
)

const balto = `{"id": "agent-1", "displayName": "Balto", "title": "Looks after the platform", "isCaller": true, "connections": [
		{"approvedByUserId": "user-9", "roleId": "role-9", "clientName": "Claude Code", "isConnected": true},
		{"approvedByUserId": "user-1", "roleId": "role-1", "clientName": "Musher CLI", "isConnected": true},
		{"approvedByUserId": "user-9", "roleId": "role-9", "clientName": "Musher CLI", "isConnected": false}]}`

// SomeoneElse is an agent who is not the caller.
const SomeoneElse = `{"id": "agent-2", "displayName": "Togo", "title": "Answers customers", "isCaller": false, "connections": []}`

// PageOf is a page of a list, as the API answers it.
func PageOf(items ...string) string {
	return `{"data": [` + strings.Join(items, ",") + `], "meta": {"hasMore": false, "nextCursor": null}}`
}

// AgentPlatform is an API with an organization and an agent, Balto, who is the caller.
type AgentPlatform struct {
	*testutil.SignInPlatform
}

// NewAgentPlatform starts one, and points this process at it with nobody signed in.
func NewAgentPlatform(t *testing.T) *AgentPlatform {
	t.Helper()

	dir := t.TempDir()
	t.Setenv("MUSHER_DATA_HOME", filepath.Join(dir, "data"))
	t.Setenv("MUSHER_STATE_HOME", filepath.Join(dir, "state"))
	t.Setenv("MUSHER_CONFIG_HOME", filepath.Join(dir, "config"))
	t.Setenv("MUSHER_API_KEY", "")

	fake := &AgentPlatform{testutil.NewSignInPlatform(t)}
	t.Setenv("MUSHER_API_URL", fake.URL)
	t.Cleanup(func() { _ = auth.DeleteSession(fake.URL, config.DefaultProfile) }) //nolint:errcheck // the test may have stored none

	fake.Answers[OrganizationsPath] = PageOf(`{"id": "org-1", "name": "Acme", "handle": "acme"}`)
	fake.Answers[AgentsPath] = PageOf(SomeoneElse, balto)
	fake.Answers[MembersPath] = PageOf(`{"userId": "user-9", "displayName": "Nobody", "email": "n@example.com"}`,
		`{"userId": "user-1", "displayName": "Ada Lovelace", "email": "ada@example.com"}`)
	fake.Answers[RolePath] = `{"id": "role-1", "name": "viewer"}`

	return fake
}

// KeptSession is the sign-in stored for the platform.
func (p *AgentPlatform) KeptSession() (auth.StoredSession, bool) {
	return auth.GetSession(p.URL, config.DefaultProfile)
}

// SignIn keeps a session, as a login would.
func (p *AgentPlatform) SignIn(t *testing.T) {
	t.Helper()

	session := &auth.StoredSession{AccessToken: "access", RefreshToken: "refresh", ExpiresAt: time.Now().Add(time.Hour)}
	if err := auth.StoreSession(p.URL, config.DefaultProfile, session); err != nil {
		t.Fatal(err)
	}
}
