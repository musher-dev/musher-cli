package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/config"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/oauth"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/terminal"
)

const (
	healthPath = agentsPath + "/mine/health-report"

	baltoConfig = "specVersion: v2\nkind: PROJECT\nmetadata: {slug: balto}\nspec: {}\n"
	baltoSpec   = "specVersion: v2\nkind: AGENT\nmetadata: {slug: balto}\n" +
		"spec:\n  profile:\n    displayName: Balto\n    title: Looks after the platform\n"
)

// newLinkPlatform is an API that takes health reports, with the current folder a
// project that holds the spec, beside a Claude Code.
func newLinkPlatform(t *testing.T, spec string) *agentPlatform {
	t.Helper()
	besideClaude(t)

	fake := newAgentPlatform(t)
	fake.Answers[healthPath] = `{"inForceUntil": "2026-12-27T14:05:00Z", "nextReportAfterSeconds": 60}`

	dir := t.TempDir()
	t.Chdir(dir)

	if spec != "" {
		writeTree(t, dir, map[string]string{".musher/config.yaml": baltoConfig, ".musher/agent.yaml": spec})
	}

	return fake
}

func (p *agentPlatform) wantReports(t *testing.T, want int) {
	t.Helper()

	if got := strings.Count(p.Calls(), healthPath); got != want {
		t.Errorf("sent %d reports, want %d: %s", got, want, p.Calls())
	}
}

// approve runs `musher agent link --once` with a person who answers in a browser.
// The command itself asks one only in a terminal, which a test has not.
func (p *agentPlatform) approve(t *testing.T) (stderr string, err error) {
	t.Helper()

	person := p.Person(t)
	out := output.NewWriter(&strings.Builder{}, person, &terminal.Info{})
	out.NoInput = true
	ctx := config.WithContext(out.WithContext(t.Context()), config.LoadWithOverrides(config.Overrides{}))

	inBrowser := func(ctx context.Context, out *output.Writer, asked *oauth.Agent) (*client.Agent, error) {
		return runBrowserLogin(ctx, out, false, asked)
	}

	err = linkAgent(ctx, &call{Out: out}, &reportFlags{once: true}, inBrowser)

	person.Wait()

	return person.String(), err
}

func TestAFirstLinkSignsTheAgentIn(t *testing.T) {
	fake := newLinkPlatform(t, baltoSpec)

	stderr, err := fake.approve(t)
	if err != nil {
		t.Fatalf("link: %v", err)
	}

	if name, title := fake.Link().Get("agent_name"), fake.Link().Get("agent_title"); name != "Balto" || title != "Looks after the platform" {
		t.Errorf("asked for %q, %q", name, title)
	}

	for _, said := range []string{
		"Read .musher/agent.yaml: Balto, Looks after the platform", "Musher does not receive the spec yet", "Signed in as the agent Balto",
	} {
		if strings.Count(stderr, said) != 1 {
			t.Errorf("stderr = %q, want %q in it once", stderr, said)
		}
	}

	if _, kept := fake.keptSession(); !kept || strings.Contains(stderr, "displayName") {
		t.Errorf("kept %v, stderr = %q", kept, stderr)
	}

	fake.wantReports(t, 1)
}

func TestALinkSaysWhenTheAgentWasRenamed(t *testing.T) {
	fake := newLinkPlatform(t, strings.Replace(baltoSpec, "Balto", "Baldur", 1))

	stderr, err := fake.approve(t)
	if err != nil || !strings.Contains(stderr, "approved as Balto. Make that the displayName") {
		t.Errorf("stderr = %q, %v", stderr, err)
	}

	fake.wantReports(t, 1)
}

func TestARefusedApprovalEndsTheLink(t *testing.T) {
	for name, test := range map[string]struct {
		change func(*agentPlatform)
		want   string
	}{
		"the person says no": {func(fake *agentPlatform) { fake.Declines = true }, "You declined the sign-in"},
		"approved as the person": {
			func(fake *agentPlatform) { fake.Answers[agentsPath] = pageOf(someoneElse) }, "approved to act as a person",
		},
	} {
		t.Run(name, func(t *testing.T) {
			fake := newLinkPlatform(t, baltoSpec)
			test.change(fake)

			_, err := fake.approve(t)
			wantFailure(t, err, clierrors.ExitAuth, test.want, "Run the same command")

			if _, kept := fake.keptSession(); kept {
				t.Error("the sign-in was kept")
			}

			fake.wantReports(t, 0)
		})
	}
}

func TestASpecThatASignInCannotCarry(t *testing.T) {
	long := strings.Repeat("x", 121)

	for field, spec := range map[string]string{
		"displayName": strings.Replace(baltoSpec, "Balto", long, 1),
		"title":       strings.Replace(baltoSpec, "Looks after the platform", long, 1),
	} {
		t.Run(field, func(t *testing.T) {
			fake := newLinkPlatform(t, spec)

			_, err := fake.approve(t)
			wantFailure(t, err, clierrors.ExitInvalidSpec, "cannot sign in with the "+field)

			if fake.Calls() != "" {
				t.Errorf("the API was asked: %s", fake.Calls())
			}
		})
	}
}

func TestALinkWithNobodyThereSaysWhatToDo(t *testing.T) {
	fake := newLinkPlatform(t, baltoSpec)

	_, _, err := fake.run(t, "agent", "link")
	wantFailure(t, err, clierrors.ExitAuth, "nobody can approve", "MUSHER_API_KEY")

	if fake.Calls() != "" {
		t.Errorf("the API was asked: %s", fake.Calls())
	}
}

func TestALinkedAgentGoesStraightOn(t *testing.T) {
	fake := newLinkPlatform(t, baltoSpec)
	fake.signedIn(t)

	stdout, stderr, err := fake.run(t, "agent", "link", "--once")
	if err != nil || stdout != "" || !strings.Contains(stderr, "Signed in already as the agent Balto") {
		t.Errorf("got %q, %q, %v", stdout, stderr, err)
	}

	if fake.Link() != nil {
		t.Errorf("a sign-in was started: %v", fake.Link())
	}

	fake.wantReports(t, 1)
}

// TestALinkLeavesTheSignInOfOthers: a person who links an agent must not find
// themselves signed out.
func TestALinkLeavesTheSignInOfOthers(t *testing.T) {
	const togo = `{"id": "agent-2", "displayName": "Togo", "title": "Answers customers", "isCaller": true, "connections": []}`

	for name, test := range map[string]struct {
		change func(*agentPlatform)
		code   int
		want   []string
	}{
		"a person": {
			func(fake *agentPlatform) { fake.Answers[agentsPath] = pageOf(someoneElse) },
			clierrors.ExitAuth,
			[]string{"acts as a person, not as the agent Balto", "MUSHER_PROFILE=balto"},
		},
		"another agent": {
			func(fake *agentPlatform) { fake.Answers[agentsPath] = pageOf(togo) },
			clierrors.ExitAuth,
			[]string{"acts as the agent Togo, not as the agent Balto", "displayName", "MUSHER_PROFILE=balto"},
		},
		"one that has ended": {
			func(fake *agentPlatform) { fake.Statuses[organizationsPath] = 401 },
			clierrors.ExitAuth,
			[]string{"has ended", "musher auth logout", "MUSHER_PROFILE=balto"},
		},
		"one that cannot be read": {
			func(fake *agentPlatform) { fake.Statuses[agentsPath] = forbidden },
			clierrors.ExitPermission,
			[]string{"Could not check whom"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			fake := newLinkPlatform(t, baltoSpec)
			fake.signedIn(t)
			test.change(fake)

			_, _, err := fake.run(t, "agent", "link")
			wantFailure(t, err, test.code, test.want...)

			if kept, _ := fake.keptSession(); kept.RefreshToken != "refresh" || fake.Link() != nil || fake.Revoked() != "" {
				t.Errorf("the stored sign-in was touched: %q, %v, %q", kept.RefreshToken, fake.Link(), fake.Revoked())
			}

			fake.wantReports(t, 0)
		})
	}
}

func TestALinkUsesAnAPIKeyAsItIs(t *testing.T) {
	fake := newLinkPlatform(t, baltoSpec)
	fake.signedIn(t)
	fake.Answers[agentsPath] = pageOf(someoneElse)

	t.Setenv("MUSHER_API_KEY", wellFormedKey)

	if _, stderr, err := fake.run(t, "agent", "link", "--once"); err != nil || fake.Link() != nil {
		t.Errorf("stderr = %q, %v", stderr, err)
	}

	if calls := strings.Fields(fake.Calls()); slices.Contains(calls, agentsPath) {
		t.Errorf("it looked up the agents: %v", calls)
	}

	fake.wantReports(t, 1)
}

func TestALinkDryRunAsksNobody(t *testing.T) {
	fake := newLinkPlatform(t, baltoSpec)

	stdout, stderr, err := fake.run(t, "agent", "link", "--dry-run")
	if err != nil || strings.Count(stdout, "\n") != 1 || !strings.HasPrefix(stdout, "{") || !strings.Contains(stderr, "Balto") {
		t.Errorf("got %q, %q, %v", stdout, stderr, err)
	}

	if fake.Calls() != "" {
		t.Errorf("the API was asked: %s", fake.Calls())
	}
}

func TestALinkWithoutAGoodSpecSendsNothing(t *testing.T) {
	fake := newLinkPlatform(t, strings.Replace(baltoSpec, "displayName", "name", 1))
	fake.signedIn(t)
	writeTree(t, ".", map[string]string{
		"empty/readme.txt": "",
		"part.yaml":        "specVersion: v2\nkind: COMPONENT\nmetadata: {revision: 1}\nspec: {type: WORKER}\n",
	})

	for name, test := range map[string]struct {
		args []string
		code int
		want string
	}{
		"a bad one":                {nil, clierrors.ExitInvalidSpec, "not valid, so nothing was sent: .musher/agent.yaml"},
		"a folder without one":     {[]string{"empty"}, clierrors.ExitUsage, "no agent's spec at empty"},
		"a missing file":           {[]string{"other.yaml"}, clierrors.ExitUsage, "no agent's spec at other.yaml"},
		"another kind of document": {[]string{"part.yaml"}, clierrors.ExitUsage, "its kind is COMPONENT"},
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := fake.run(t, append([]string{"agent", "link", "--once"}, test.args...)...)
			wantFailure(t, err, test.code, test.want)

			var cliErr *clierrors.CLIError
			if clierrors.As(err, &cliErr) && test.code == clierrors.ExitInvalidSpec &&
				!strings.Contains(strings.Join(cliErr.Details, "\n"), ".musher/agent.yaml:") {
				t.Errorf("details = %q, want the problems", cliErr.Details)
			}
		})
	}

	t.Run("none here", func(t *testing.T) {
		t.Chdir("empty")

		_, _, err := fake.run(t, "agent", "link")
		wantFailure(t, err, clierrors.ExitUsage, ".musher/agent.yaml does not exist")
	})

	if fake.Calls() != "" {
		t.Errorf("the API was asked: %s", fake.Calls())
	}
}

func TestALinkTakesAPath(t *testing.T) {
	fake := newLinkPlatform(t, "")

	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}

	writeTree(t, dir, map[string]string{
		"project/.musher/config.yaml": baltoConfig, "project/.musher/agent.yaml": baltoSpec, "agents/balto/agent.yaml": baltoSpec,
	})

	for path, read := range map[string]string{
		"project": "project/.musher/agent.yaml", "agents/balto": "agents/balto/agent.yaml",
		"project/.musher": "project/.musher/agent.yaml", "agents/balto/agent.yaml": "agents/balto/agent.yaml",
	} {
		_, stderr, err := fake.run(t, "agent", "link", "--dry-run", filepath.FromSlash(path))
		if err != nil || !strings.Contains(stderr, "Read "+read+": Balto") {
			t.Errorf("%s: stderr = %q, %v", path, stderr, err)
		}
	}
}
