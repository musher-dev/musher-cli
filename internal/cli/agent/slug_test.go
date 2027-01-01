package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/auth"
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
	ownSpecPath   = authtest.AgentsPath + "/agent-1/spec"
	publishedSpec = baltoSpec + "  charter: Balto never deploys.\n  parts: {harness: {name: Claude Code}}\n"
)

// keepsSpec makes Musher the home of a spec.
func keepsSpec(t *testing.T, fake *authtest.AgentPlatform, managedBy, text string) {
	t.Helper()

	document, err := json.Marshal(text)
	if err != nil {
		t.Fatal(err)
	}

	fake.Answers[ownSpecPath] = fmt.Sprintf(`{"agentId": "agent-1", "managedBy": %q, "lastSentAt": null, "spec": {"revision": 7, "sha256": "x", "document": %s}}`, managedBy, document)
}

// newSlugPlatform is a signed-in Balto with a spec in Musher, in an empty folder.
func newSlugPlatform(t *testing.T) *authtest.AgentPlatform {
	t.Helper()

	fake := newLinkPlatform(t, "")
	besideHarness(t, keepsWhatItGot)

	fake.Answers[authtest.AgentsPath] = authtest.PageOf(authtest.SomeoneElse,
		`{"id": "agent-1", "slug": "balto", "displayName": "Balto the First", "title": "", "isCaller": true, "connections": []}`)
	keepsSpec(t, fake, "MUSHER", publishedSpec)
	fake.SignIn(t)

	return fake
}

func TestAgentRunFromMusher(t *testing.T) {
	fake := newSlugPlatform(t)
	office := takesSpecs(fake)

	_, stderr, err := run(t, fake, "agent", "run", "balto")
	if err != nil {
		t.Fatalf("%q, %v", stderr, err)
	}

	if first, _, _ := strings.Cut(stderr, "\n"); !strings.Contains(first, "Balto, Looks after the platform from Musher, revision 7 of its spec, runs on Claude Code") {
		t.Errorf("the first line is %q", first)
	}

	wantFile(t, "briefing", "Balto never deploys.")

	if len(office.got) != 0 {
		t.Errorf("Musher was sent its own spec: %q", office.got)
	}

	// Nothing of it stays here.
	for _, file := range []string{".musher", "agent.yaml", "agents"} {
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			t.Errorf("%s was written: %v", file, err)
		}
	}
}

func TestADryRunReadsTheSpecInMusher(t *testing.T) {
	fake := newSlugPlatform(t)

	stdout, _, err := run(t, fake, "agent", "run", "balto", "--dry-run", "--json")
	if err != nil {
		t.Fatal(err)
	}

	var plan map[string]any
	if err := json.Unmarshal([]byte(stdout), &plan); err != nil {
		t.Fatal(err)
	}

	if _, hasFile := plan["file"]; hasFile || plan["revision"] != 7.0 {
		t.Errorf("file = %v, revision = %v", plan["file"], plan["revision"])
	}

	wantNotStarted(t)
}

// TestAFileAndMusherDiffer: which one is meant is never chosen without a word.
func TestAFileAndMusherDiffer(t *testing.T) {
	fake := newSlugPlatform(t)
	older := strings.ReplaceAll(publishedSpec, "never deploys", "deploys at will")

	for _, file := range []string{".musher/agent.yaml", "agent.yaml", "agents/balto/agent.yaml"} {
		testutil.WriteTree(t, ".", map[string]string{".musher/config.yaml": baltoConfig, file: older})

		_, _, err := run(t, fake, "agent", "run", "balto")
		clitest.WantExit(t, err, clierrors.ExitConflict, file+" is about the agent balto too")
		wantNotStarted(t)

		// One that cannot be read as an agent's may still be this one's.
		testutil.WriteTree(t, ".", map[string]string{file: "metadata: {slug: balto\n"})

		_, _, err = run(t, fake, "agent", "run", "balto")
		clitest.WantExit(t, err, clierrors.ExitConflict, file)
		wantNotStarted(t)

		if err := os.Remove(file); err != nil {
			t.Fatal(err)
		}
	}

	testutil.WriteTree(t, ".", map[string]string{".musher/agent.yaml": older})

	if _, stderr, err := run(t, fake, "agent", "run", "balto", "--from-musher"); err != nil {
		t.Fatalf("%q, %v", stderr, err)
	}

	wantFile(t, "briefing", "Balto never deploys.")

	// The same text is no second opinion, and neither is the spec of another agent.
	for _, text := range []string{
		publishedSpec, strings.TrimRight(publishedSpec, "\n"), publishedSpec + "\n", strings.ReplaceAll(publishedSpec, "\n", "\r\n"),
		strings.ReplaceAll(publishedSpec, "slug: balto", "slug: togo"),
	} {
		testutil.WriteTree(t, ".", map[string]string{".musher/agent.yaml": text})

		if _, stderr, err := run(t, fake, "agent", "run", "balto"); err != nil {
			t.Errorf("%q, %v", stderr, err)
		}
	}
}

// TestWhatIsHereIsMeantFirst: a path that worked before there were slugs still does.
func TestWhatIsHereIsMeantFirst(t *testing.T) {
	fake := newSlugPlatform(t)
	testutil.WriteTree(t, ".", map[string]string{"balto/agent.yaml": strings.ReplaceAll(publishedSpec, "never deploys", "is from a file")})

	if _, stderr, err := run(t, fake, "agent", "run", "balto", "--no-connect"); err != nil {
		t.Fatalf("%q, %v", stderr, err)
	}

	wantFile(t, "briefing", "Balto is from a file.")

	if strings.Contains(fake.Calls(), ownSpecPath) {
		t.Errorf("Musher was asked: %s", fake.Calls())
	}
}

// TestAFileNamedLikeTheAgent is held to the rule of the other places once the spec is kept in
// Musher, and is the spec as it always was until then.
func TestAFileNamedLikeTheAgent(t *testing.T) {
	older := strings.ReplaceAll(publishedSpec, "never deploys", "is from a file")

	for name, file := range map[string]string{"a folder": "balto/agent.yaml", "a file": "balto"} {
		t.Run(name, func(t *testing.T) {
			fake := newSlugPlatform(t)
			testutil.WriteTree(t, ".", map[string]string{file: older})

			for _, more := range [][]string{nil, {"--dry-run"}} {
				_, _, err := run(t, fake, append([]string{"agent", "run", "balto"}, more...)...)
				clitest.WantExit(t, err, clierrors.ExitConflict, file+" is about the agent balto too, and differs from its spec in Musher")

				var refused *clierrors.CLIError
				if !clierrors.As(err, &refused) || !strings.Contains(refused.Hint, "'musher agent run ./"+file+"'") || !strings.Contains(refused.Hint, "--from-musher") {
					t.Errorf("got %#v", refused)
				}
			}

			wantNotStarted(t)

			testutil.WriteTree(t, ".", map[string]string{file: publishedSpec})

			_, stderr, err := run(t, fake, "agent", "run", "balto")
			if err != nil || !strings.Contains(stderr, "revision 7 of its spec") || strings.Contains(stderr, "Ignored") {
				t.Errorf("the same text: %q, %v", stderr, err)
			}

			testutil.WriteTree(t, ".", map[string]string{file: older})

			if _, stderr, err = run(t, fake, "agent", "run", "./"+file); err != nil {
				t.Errorf("the file by its path: %q, %v", stderr, err)
			}

			wantFile(t, "briefing", "Balto is from a file.")
		})
	}
}

// TestAFileNamedLikeTheAgentIsRun where Musher doesn't keep the spec, or doesn't say so.
func TestAFileNamedLikeTheAgentIsRun(t *testing.T) {
	for name, change := range map[string]func(t *testing.T, fake *authtest.AgentPlatform){
		"its home is a file": func(t *testing.T, fake *authtest.AgentPlatform) {
			t.Helper()
			keepsSpec(t, fake, "AGENT_DOCUMENT", publishedSpec)
		},
		"Musher is away": func(_ *testing.T, fake *authtest.AgentPlatform) { fake.Close() },
		"not signed in": func(t *testing.T, fake *authtest.AgentPlatform) {
			t.Helper()

			if err := auth.DeleteSession(fake.URL, config.DefaultProfile); err != nil {
				t.Fatal(err)
			}
		},
		"another agent": func(_ *testing.T, fake *authtest.AgentPlatform) {
			fake.Answers[authtest.AgentsPath] = authtest.PageOf(`{"id": "agent-1", "slug": "togo", "displayName": "Togo", "isCaller": true, "connections": []}`)
		},
	} {
		t.Run(name, func(t *testing.T) {
			fake := newSlugPlatform(t)
			testutil.WriteTree(t, ".", map[string]string{"balto/agent.yaml": strings.ReplaceAll(publishedSpec, "never deploys", "is from a file")})
			change(t, fake)

			stdout, stderr, err := run(t, fake, "agent", "run", "balto", "--dry-run")
			if err != nil || !strings.Contains(stdout+stderr, "Balto is from a file.") {
				t.Errorf("%q, %q, %v", stdout, stderr, err)
			}

			if warned := strings.Contains(stderr, "this one may be out of date"); warned != (name == "Musher is away") {
				t.Errorf("warned %v: %q", warned, stderr)
			}
		})
	}
}

// TestTroubleOfMusherWithAFileHere: the agent's own file is run with a warning, and anything
// else leaves the trouble as the reason.
func TestTroubleOfMusherWithAFileHere(t *testing.T) {
	older := strings.ReplaceAll(publishedSpec, "never deploys", "is from a file")

	for _, status := range []int{http.StatusInternalServerError, http.StatusServiceUnavailable} {
		fake := newSlugPlatform(t)
		fake.Serves[ownSpecPath] = func(w http.ResponseWriter, _ *http.Request) { problem(w, status, "trouble") }

		testutil.WriteTree(t, ".", map[string]string{"balto/agent.yaml": older})

		_, stderr, err := run(t, fake, "agent", "run", "balto")
		if err != nil || !strings.Contains(stderr, "this one may be out of date") {
			t.Fatalf("%d: %q, %v", status, stderr, err)
		}

		wantFile(t, "briefing", "Balto is from a file.")

		testutil.WriteTree(t, ".", map[string]string{"balto/agent.yaml": strings.ReplaceAll(older, "slug: balto", "slug: togo")})

		_, _, err = run(t, fake, "agent", "run", "balto")

		var refused *clierrors.CLIError
		if !clierrors.As(err, &refused) || !strings.Contains(refused.Message, "Could not read the agent's spec in Musher") || refused.Code == clierrors.ExitUsage {
			t.Errorf("%d: got %#v", status, refused)
		}
	}
}

// TestSomethingElseNamedLikeTheAgent doesn't keep it from starting, and doesn't sign it in.
func TestSomethingElseNamedLikeTheAgent(t *testing.T) {
	for name, tree := range map[string]map[string]string{
		"notes":                {"balto/notes.md": "metadata of balto"},
		"another agent's spec": {"balto/agent.yaml": strings.ReplaceAll(publishedSpec, "slug: balto", "slug: togo")},
		"a script":             {"balto": "#!/bin/sh\nset -e; [ -d x ] || exec musher agent run balto\n"},
	} {
		t.Run(name, func(t *testing.T) {
			fake := newSlugPlatform(t)
			testutil.WriteTree(t, ".", tree)

			_, stderr, err := run(t, fake, "agent", "run", "balto")
			if err != nil || !strings.Contains(stderr, "Ignored balto in this folder: it is not the spec of the agent balto, which is kept in Musher") {
				t.Fatalf("%q, %v", stderr, err)
			}

			wantFile(t, "briefing", "Balto never deploys.")

			if err = auth.DeleteSession(fake.URL, config.DefaultProfile); err != nil {
				t.Fatal(err)
			}

			_, _, err = run(t, fake, "agent", "run", "balto")

			var refused *clierrors.CLIError
			if !clierrors.As(err, &refused) || !strings.Contains(refused.Hint, "run 'musher agent run balto --from-musher'") || strings.Contains(refused.Message, "signed in") {
				t.Errorf("not signed in: %#v", refused)
			}

			// A supervisor tries again by the code.
			away := newSlugPlatform(t)
			away.Close()

			_, _, err = run(t, away, "agent", "run", "balto")
			clitest.WantExit(t, err, clierrors.ExitNetwork, "so the agent was not started")
		})
	}
}

// TestNotStartedFromMusher: without the spec nothing starts, and the way without Musher is
// always said.
func TestNotStartedFromMusher(t *testing.T) {
	for name, given := range map[string]struct {
		change func(t *testing.T, fake *authtest.AgentPlatform)
		code   int
		says   string
	}{
		"Musher has trouble": {func(_ *testing.T, fake *authtest.AgentPlatform) {
			fake.Serves[ownSpecPath] = func(w http.ResponseWriter, _ *http.Request) { problem(w, http.StatusBadRequest, "trouble") }
		}, 0, "Could not read the agent's spec in Musher"},
		"Musher is away": {func(_ *testing.T, fake *authtest.AgentPlatform) { fake.Close() }, clierrors.ExitNetwork, "not started"},
		"its home is a file": {func(t *testing.T, fake *authtest.AgentPlatform) {
			t.Helper()
			keepsSpec(t, fake, "AGENT_DOCUMENT", publishedSpec)
		}, clierrors.ExitConflict, "kept in a file"},
		"it has none": {func(_ *testing.T, fake *authtest.AgentPlatform) {
			fake.Answers[ownSpecPath] = `{"agentId": "agent-1", "managedBy": null, "lastSentAt": null, "spec": null}`
		}, clierrors.ExitNotFound, "has no spec in Musher"},
		"a key": {func(t *testing.T, _ *authtest.AgentPlatform) {
			t.Helper()
			t.Setenv("MUSHER_API_KEY", "msk_agent")
		}, clierrors.ExitPermission, "An API key cannot read the spec"},
		"a stored key": {func(t *testing.T, fake *authtest.AgentPlatform) {
			t.Helper()

			if err := auth.DeleteSession(fake.URL, config.DefaultProfile); err != nil {
				t.Fatal(err)
			}

			if err := auth.StoreAPIKey(fake.URL, config.DefaultProfile, "msk_agent"); err != nil {
				t.Fatal(err)
			}
		}, clierrors.ExitPermission, "An API key cannot read the spec of an agent, and one is stored here"},
		"another agent": {func(_ *testing.T, fake *authtest.AgentPlatform) {
			fake.Answers[authtest.AgentsPath] = authtest.PageOf(`{"id": "agent-1", "slug": "togo", "displayName": "balto", "isCaller": true, "connections": []}`)
		}, clierrors.ExitAuth, "balto, whose slug is togo, not as the agent balto"},
	} {
		t.Run(name, func(t *testing.T) {
			fake := newSlugPlatform(t)
			given.change(t, fake)

			_, _, err := run(t, fake, "agent", "run", "balto")
			wantNotStarted(t)

			var failure *clierrors.CLIError
			if !clierrors.As(err, &failure) || (given.code != 0 && failure.Code != given.code) || !strings.Contains(failure.Message, given.says) ||
				!strings.Contains(failure.Message, notStarted) || !strings.Contains(failure.Hint, "musher agent run balto.yaml") {
				t.Errorf("got %#v", failure)
			}
		})
	}
}

func TestTheSpecInMusherIsChecked(t *testing.T) {
	fake := newSlugPlatform(t)

	for text, says := range map[string]string{
		baltoSpec + "  nonsense: true\n":                               "in Musher is not valid here",
		strings.ReplaceAll(publishedSpec, "slug: balto", "slug: togo"): "is about togo",
	} {
		keepsSpec(t, fake, "MUSHER", text)

		_, _, err := run(t, fake, "agent", "run", "balto")
		clitest.WantExit(t, err, clierrors.ExitInvalidSpec, says)
		wantNotStarted(t)
	}
}

func TestASlugNeedsMusher(t *testing.T) {
	fake := newSlugPlatform(t)

	for _, given := range []struct {
		arguments []string
		says      string
	}{
		{[]string{"balto", "--no-connect"}, "--no-connect leaves Musher out"},
		{[]string{"--from-musher"}, "needs the slug"},
		{[]string{"agents/balto", "--from-musher"}, "is not the slug"},
		{[]string{"balto", "--from-musher", "--allow-no-spec", "--harness", "claude-code"}, "does not go with --allow-no-spec"},
		{[]string{"agents/balto"}, "There is no agent's spec at agents/balto"},
	} {
		_, _, err := run(t, fake, append([]string{"agent", "run"}, given.arguments...)...)
		clitest.WantExit(t, err, clierrors.ExitUsage, given.says)
	}

	if strings.Contains(fake.Calls(), ownSpecPath) {
		t.Errorf("Musher was asked: %s", fake.Calls())
	}

	wantNotStarted(t)
}

// TestASlugAsksNobody where nobody can answer, and for a plan.
func TestASlugAsksNobody(t *testing.T) {
	fake := newLinkPlatform(t, "")
	besideHarness(t, keepsWhatItGot)

	for _, more := range []string{"--dry-run", "--no-browser"} {
		_, _, err := run(t, fake, "agent", "run", "balto", more)
		clitest.WantCLIError(t, err, clierrors.ExitAuth, "is not signed in here", "once in a terminal")
		wantNotStarted(t)
	}
}

// TestASlugSignsItsAgentIn: the page is asked by the slug, which finds an agent that is
// called something else, and however long the person takes, the spec is read then.
func TestASlugSignsItsAgentIn(t *testing.T) {
	for slug, says := range map[string]string{"balto": "", "togo": "whose slug is togo, not as the agent balto"} {
		t.Run(slug, func(t *testing.T) {
			fake := newLinkPlatform(t, "")
			fake.Answers[authtest.AgentsPath] = authtest.PageOf(fmt.Sprintf(
				`{"id": "agent-1", "slug": %q, "displayName": "Balto the First", "title": "", "isCaller": true, "connections": []}`, slug))
			keepsSpec(t, fake, "MUSHER", publishedSpec)

			person := fake.Person(t)
			out := output.NewWriter(&strings.Builder{}, person, &terminal.Info{})
			out.NoInput = true
			ctx := config.WithContext(out.WithContext(t.Context()), config.LoadWithOverrides(config.Overrides{}))

			reader := &specReader{signIn: kit.SignedIn, patience: checkPatience, approve: func(
				ctx context.Context, out *output.Writer, asked *oauth.Agent,
			) (*client.Agent, error) {
				if _, limited := ctx.Deadline(); limited {
					t.Error("the person has only the time that Musher has")
				}

				return signin.InBrowser(ctx, out, false, asked)
			}}

			found, err := reader.read(ctx, out, "balto", false)

			person.Wait()

			if asked := fake.Link().Get("agent_slug"); asked != "balto" {
				t.Errorf("asked for the slug %q", asked)
			}

			if says != "" {
				clitest.WantExit(t, err, clierrors.ExitAuth, says)
			} else if err != nil || found.Revision != 7 {
				t.Errorf("read %+v, %v", found, err)
			}
		})
	}
}
