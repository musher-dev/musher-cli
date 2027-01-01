package agent

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/cli/signin"
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/config"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/oauth"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/terminal"
	"github.com/musher-dev/musher-cli/internal/testutil"
	"github.com/musher-dev/musher-cli/internal/testutil/authtest"
)

const (
	healthPath = authtest.AgentsPath + "/mine/health-report"

	baltoConfig = "specVersion: v2\nkind: PROJECT\nmetadata: {slug: balto}\nspec: {}\n"
	baltoSpec   = "specVersion: v2\nkind: AGENT\nmetadata: {slug: balto}\n" +
		"spec:\n  profile:\n    displayName: Balto\n    title: Looks after the platform\n"
)

// newLinkPlatform is an API that takes health reports, with the current folder a
// project that holds the spec, beside a Claude Code.
func newLinkPlatform(t *testing.T, spec string) *authtest.AgentPlatform {
	t.Helper()
	besideClaude(t)

	fake := authtest.NewAgentPlatform(t)
	fake.Answers[healthPath] = `{"inForceUntil": "2026-12-27T14:05:00Z", "nextReportAfterSeconds": 60}`

	dir := t.TempDir()
	t.Chdir(dir)

	if spec != "" {
		testutil.WriteTree(t, dir, map[string]string{".musher/config.yaml": baltoConfig, ".musher/agent.yaml": spec})
	}

	return fake
}

func wantReports(t *testing.T, fake *authtest.AgentPlatform, want int) {
	t.Helper()

	if got := strings.Count(fake.Calls(), healthPath); got != want {
		t.Errorf("sent %d reports, want %d: %s", got, want, fake.Calls())
	}
}

// approve runs `musher agent link --once` with a person who answers in a browser.
// The command itself asks one only in a terminal, which a test has not.
func approve(t *testing.T, fake *authtest.AgentPlatform) (stderr string, err error) {
	t.Helper()

	person := fake.Person(t)
	out := output.NewWriter(&strings.Builder{}, person, &terminal.Info{})
	out.NoInput = true
	ctx := config.WithContext(out.WithContext(t.Context()), config.LoadWithOverrides(config.Overrides{}))

	inBrowser := func(ctx context.Context, out *output.Writer, asked *oauth.Agent) (*client.Agent, error) {
		return signin.InBrowser(ctx, out, false, asked)
	}

	err = linkAgent(ctx, kit.SignedIn, &kit.Call{Out: out}, &reportFlags{once: true}, inBrowser)

	person.Wait()

	return person.String(), err
}

// run runs a command line with a person who opens the link it shows.
func run(t *testing.T, fake *authtest.AgentPlatform, args ...string) (stdout, stderr string, err error) {
	t.Helper()

	person := fake.Person(t)
	stdout, err = clitest.ExecuteOnline(t, New(kit.Factory{Service: kit.SignedIn}, nil), person, args...)

	person.Wait()

	return stdout, person.String(), err
}

func TestAFirstLinkSignsTheAgentIn(t *testing.T) {
	fake := newLinkPlatform(t, baltoSpec)

	stderr, err := approve(t, fake)
	if err != nil {
		t.Fatalf("link: %v", err)
	}

	if name, title := fake.Link().Get("agent_name"), fake.Link().Get("agent_title"); name != "Balto" || title != "Looks after the platform" {
		t.Errorf("asked for %q, %q", name, title)
	}

	if slug := fake.Link().Get("agent_slug"); slug != "balto" {
		t.Errorf("asked for the slug %q", slug)
	}

	for _, said := range []string{
		"Read .musher/agent.yaml: Balto, Looks after the platform", "Musher keeps a copy of the whole file", "Signed in as the agent Balto",
	} {
		if strings.Count(stderr, said) != 1 {
			t.Errorf("stderr = %q, want %q in it once", stderr, said)
		}
	}

	if _, kept := fake.KeptSession(); !kept || strings.Contains(stderr, "displayName") {
		t.Errorf("kept %v, stderr = %q", kept, stderr)
	}

	wantReports(t, fake, 1)
}

// TestALinkOnlyReadsActsAs holds a link to asking for the same approval, and saying the
// same, whatever the spec's actsAs asks for: the platform does not take it.
func TestALinkOnlyReadsActsAs(t *testing.T) {
	link := func(t *testing.T, spec string) (asked []string, said string) {
		t.Helper()

		fake := newLinkPlatform(t, spec)

		said, err := approve(t, fake)
		if err != nil {
			t.Fatalf("link: %v", err)
		}

		wantReports(t, fake, 1)

		return slices.Sorted(maps.Keys(fake.Link())), said
	}

	asked, said := link(t, baltoSpec)

	for _, whom := range []string{"SPONSOR", "ITSELF"} {
		t.Run(whom, func(t *testing.T) {
			gotAsked, gotSaid := link(t, baltoSpec+"  actsAs: "+whom+"\n")

			if !slices.Equal(gotAsked, asked) {
				t.Errorf("asked for the approval with %v, want %v", gotAsked, asked)
			}

			if strings.Contains(gotSaid, whom) || strings.Count(gotSaid, "\n") != strings.Count(said, "\n") {
				t.Errorf("stderr = %q, want what a spec without actsAs gets: %q", gotSaid, said)
			}
		})
	}
}

func TestALinkSaysWhenTheAgentWasRenamed(t *testing.T) {
	fake := newLinkPlatform(t, strings.Replace(baltoSpec, "Balto", "Baldur", 1))

	stderr, err := approve(t, fake)
	if err != nil || !strings.Contains(stderr, "approved as Balto. Make that the displayName") {
		t.Errorf("stderr = %q, %v", stderr, err)
	}

	wantReports(t, fake, 1)
}

func TestARefusedApprovalEndsTheLink(t *testing.T) {
	for name, test := range map[string]struct {
		change func(*authtest.AgentPlatform)
		want   string
	}{
		"the person says no": {func(fake *authtest.AgentPlatform) { fake.Declines = true }, "You declined the sign-in"},
		"approved as the person": {
			func(fake *authtest.AgentPlatform) {
				fake.Answers[authtest.AgentsPath] = authtest.PageOf(authtest.SomeoneElse)
			}, "approved to act as a person",
		},
	} {
		t.Run(name, func(t *testing.T) {
			fake := newLinkPlatform(t, baltoSpec)
			test.change(fake)

			_, err := approve(t, fake)
			clitest.WantCLIError(t, err, clierrors.ExitAuth, test.want, "Run the same command")

			if _, kept := fake.KeptSession(); kept {
				t.Error("the sign-in was kept")
			}

			wantReports(t, fake, 0)
		})
	}
}

func TestASpecThatASignInCannotCarry(t *testing.T) {
	const hidden = "Bal\u200bto"

	for field, spec := range map[string]string{
		"displayName": strings.Replace(baltoSpec, "Balto", hidden, 1),
		"title":       strings.Replace(baltoSpec, "Looks after the platform", hidden, 1),
	} {
		t.Run(field, func(t *testing.T) {
			fake := newLinkPlatform(t, spec)

			_, err := approve(t, fake)
			clitest.WantCLIError(t, err, clierrors.ExitInvalidSpec, "cannot sign in with the "+field)

			if fake.Calls() != "" {
				t.Errorf("the API was asked: %s", fake.Calls())
			}
		})
	}
}

func TestALinkWithNobodyThereSaysWhatToDo(t *testing.T) {
	fake := newLinkPlatform(t, baltoSpec)

	_, _, err := run(t, fake, "agent", "link")
	clitest.WantCLIError(t, err, clierrors.ExitAuth, "nobody can approve", "MUSHER_API_KEY")

	if fake.Calls() != "" {
		t.Errorf("the API was asked: %s", fake.Calls())
	}
}

func TestALinkedAgentGoesStraightOn(t *testing.T) {
	fake := newLinkPlatform(t, baltoSpec)
	fake.SignIn(t)

	stdout, stderr, err := run(t, fake, "agent", "link", "--once")
	if err != nil || stdout != "" || !strings.Contains(stderr, "Signed in already as the agent Balto") {
		t.Errorf("got %q, %q, %v", stdout, stderr, err)
	}

	if fake.Link() != nil {
		t.Errorf("a sign-in was started: %v", fake.Link())
	}

	wantReports(t, fake, 1)
}

// TestALinkLeavesTheSignInOfOthers: a person who links an agent must not find
// themselves signed out.
func TestALinkLeavesTheSignInOfOthers(t *testing.T) {
	const togo = `{"id": "agent-2", "displayName": "Togo", "title": "Answers customers", "isCaller": true, "connections": []}`

	for name, test := range map[string]struct {
		change func(*authtest.AgentPlatform)
		code   int
		want   []string
	}{
		"a person": {
			func(fake *authtest.AgentPlatform) {
				fake.Answers[authtest.AgentsPath] = authtest.PageOf(authtest.SomeoneElse)
			},
			clierrors.ExitAuth,
			[]string{"acts as a person, not as the agent Balto", "MUSHER_PROFILE=balto"},
		},
		"another agent": {
			func(fake *authtest.AgentPlatform) { fake.Answers[authtest.AgentsPath] = authtest.PageOf(togo) },
			clierrors.ExitAuth,
			[]string{"acts as the agent Togo, not as the agent Balto", "displayName", "MUSHER_PROFILE=balto"},
		},
		"one that has ended": {
			func(fake *authtest.AgentPlatform) { fake.Statuses[authtest.OrganizationsPath] = 401 },
			clierrors.ExitAuth,
			[]string{"has ended", "musher auth logout", "MUSHER_PROFILE=balto"},
		},
		"one that cannot be read": {
			func(fake *authtest.AgentPlatform) { fake.Statuses[authtest.AgentsPath] = 403 },
			clierrors.ExitPermission,
			[]string{"Could not check whom"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			fake := newLinkPlatform(t, baltoSpec)
			fake.SignIn(t)
			test.change(fake)

			_, _, err := run(t, fake, "agent", "link")
			clitest.WantCLIError(t, err, test.code, test.want...)

			if kept, _ := fake.KeptSession(); kept.RefreshToken != "refresh" || fake.Link() != nil || fake.Revoked() != "" {
				t.Errorf("the stored sign-in was touched: %q, %v, %q", kept.RefreshToken, fake.Link(), fake.Revoked())
			}

			wantReports(t, fake, 0)
		})
	}
}

func TestALinkUsesAnAPIKeyAsItIs(t *testing.T) {
	fake := newLinkPlatform(t, baltoSpec)
	fake.SignIn(t)
	fake.Answers[authtest.AgentsPath] = authtest.PageOf(authtest.SomeoneElse)

	t.Setenv("MUSHER_API_KEY", "mush_the-agents-own")

	if _, stderr, err := run(t, fake, "agent", "link", "--once"); err != nil || fake.Link() != nil {
		t.Errorf("stderr = %q, %v", stderr, err)
	}

	if calls := strings.Fields(fake.Calls()); slices.Contains(calls, authtest.AgentsPath) {
		t.Errorf("it looked up the agents: %v", calls)
	}

	wantReports(t, fake, 1)
}

func TestALinkDryRunAsksNobody(t *testing.T) {
	fake := newLinkPlatform(t, baltoSpec)

	stdout, stderr, err := run(t, fake, "agent", "link", "--dry-run")
	if err != nil || strings.Count(stdout, "\n") != 1 || !strings.HasPrefix(stdout, "{") || !strings.Contains(stderr, "Balto") {
		t.Errorf("got %q, %q, %v", stdout, stderr, err)
	}

	if fake.Calls() != "" {
		t.Errorf("the API was asked: %s", fake.Calls())
	}
}

func TestALinkWithoutAGoodSpecSendsNothing(t *testing.T) {
	fake := newLinkPlatform(t, strings.Replace(baltoSpec, "displayName", "name", 1))
	fake.SignIn(t)
	testutil.WriteTree(t, ".", map[string]string{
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
			_, _, err := run(t, fake, append([]string{"agent", "link", "--once"}, test.args...)...)
			clitest.WantCLIError(t, err, test.code, test.want)

			var cliErr *clierrors.CLIError
			if clierrors.As(err, &cliErr) && test.code == clierrors.ExitInvalidSpec &&
				!strings.Contains(strings.Join(cliErr.Details, "\n"), ".musher/agent.yaml:") {
				t.Errorf("details = %q, want the problems", cliErr.Details)
			}
		})
	}

	t.Run("none here", func(t *testing.T) {
		t.Chdir("empty")

		_, _, err := run(t, fake, "agent", "link")
		clitest.WantCLIError(t, err, clierrors.ExitUsage, ".musher/agent.yaml does not exist")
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

	testutil.WriteTree(t, dir, map[string]string{
		"project/.musher/config.yaml": baltoConfig, "project/.musher/agent.yaml": baltoSpec, "agents/balto/agent.yaml": baltoSpec,
	})

	for path, read := range map[string]string{
		"project": "project/.musher/agent.yaml", "agents/balto": "agents/balto/agent.yaml",
		"project/.musher": "project/.musher/agent.yaml", "agents/balto/agent.yaml": "agents/balto/agent.yaml",
	} {
		_, stderr, err := run(t, fake, "agent", "link", "--dry-run", filepath.FromSlash(path))
		if err != nil || !strings.Contains(stderr, "Read "+read+": Balto") {
			t.Errorf("%s: stderr = %q, %v", path, stderr, err)
		}
	}
}
