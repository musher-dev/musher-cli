package main

import (
	"bytes"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/musher-dev/musher-cli/internal/auth"
	"github.com/musher-dev/musher-cli/internal/config"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/terminal"
	"github.com/musher-dev/musher-cli/internal/testutil/authtest"
)

var (
	adviseProfile = regexp.MustCompile(`MUSHER_PROFILE=([a-z0-9-]+)`)
	adviseLogin   = regexp.MustCompile(`musher (auth login .*)--agent "<its name in Musher>"`)
)

// TestFollowingTheAdviceKeepsEverySignIn does what `musher agent run <slug>` says, to the
// letter, until the agent can start. Whoever was signed in before still is: a login replaces
// the sign-in of its profile without a question.
func TestFollowingTheAdviceKeepsEverySignIn(t *testing.T) {
	const person, storedKey = "person", "msk_stored"

	storeKey := func(t *testing.T, fake *authtest.AgentPlatform) {
		t.Helper()

		if err := auth.StoreAPIKey(fake.URL, config.DefaultProfile, storedKey); err != nil {
			t.Fatal(err)
		}
	}
	signPersonIn := func(t *testing.T, fake *authtest.AgentPlatform) {
		t.Helper()

		session := &auth.StoredSession{AccessToken: person, RefreshToken: person, ExpiresAt: time.Now().Add(time.Hour)}
		if err := auth.StoreSession(fake.URL, config.DefaultProfile, session); err != nil {
			t.Fatal(err)
		}
	}

	for name, test := range map[string]struct {
		before  func(t *testing.T, fake *authtest.AgentPlatform)
		profile string
	}{
		"nobody is signed in": {func(*testing.T, *authtest.AgentPlatform) {}, config.DefaultProfile},
		"a person is":         {signPersonIn, "balto"},
		"a key is stored":     {storeKey, "balto"},
		"a person is, and a key is given": {func(t *testing.T, fake *authtest.AgentPlatform) {
			t.Helper()
			signPersonIn(t, fake)
			t.Setenv("MUSHER_API_KEY", "msk_given")
		}, "balto"},
	} {
		t.Run(name, func(t *testing.T) {
			fake := authtest.NewAgentPlatform(t)
			t.Chdir(t.TempDir())
			t.Cleanup(func() { _ = auth.DeleteSession(fake.URL, "balto") })
			answerBy(fake, person)
			test.before(t, fake)

			follow(t, fake)

			if kept, _ := auth.GetSession(fake.URL, test.profile); kept.AccessToken != "access" {
				t.Errorf("the agent is not signed in under %s", test.profile)
			}

			if test.profile == config.DefaultProfile {
				return
			}

			session, _ := auth.GetSession(fake.URL, config.DefaultProfile)
			_, key := auth.GetCredentials(fake.URL, config.DefaultProfile)

			if (session.AccessToken != person && key != storedKey) || fake.Revoked() != "" {
				t.Errorf("whoever was signed in is not any more: session %q, key %q, revoked %q", session.AccessToken, key, fake.Revoked())
			}
		})
	}
}

// answerBy makes Musher know the person by their token, and take any other for Balto's.
func answerBy(fake *authtest.AgentPlatform, person string) {
	fake.Serves[authtest.AgentsPath] = func(w http.ResponseWriter, r *http.Request) {
		answer := authtest.PageOf(`{"id": "agent-1", "slug": "balto", "displayName": "Balto", "title": "", "isCaller": true, "connections": []}`)
		if r.Header.Get("Authorization") == "Bearer "+person {
			answer = authtest.PageOf(authtest.SomeoneElse)
		}

		fmt.Fprint(w, answer)
	}
	fake.Answers[authtest.AgentsPath+"/agent-1/spec"] = `{"agentId": "agent-1", "managedBy": "MUSHER", "spec": {"revision": 1, "document": ` +
		`"specVersion: v2\nkind: AGENT\nmetadata: {slug: balto}\nspec:\n  profile: {displayName: Balto, title: Helps}\n  charter: Never deploy.\n"}}`
}

// follow does what the command advises, until it advises nothing. MUSHER_PROFILE stands before
// one command, as the advice has it, so the login runs without it.
func follow(t *testing.T, fake *authtest.AgentPlatform) {
	t.Helper()

	profile := ""

	for range 5 {
		t.Setenv("MUSHER_PROFILE", profile)

		err := runWhole(t, fake, "agent", "run", "balto", "--dry-run", "--harness", "claude-code")

		t.Setenv("MUSHER_PROFILE", "")

		if err == nil {
			return
		}

		var failure *clierrors.CLIError
		if !clierrors.As(err, &failure) {
			t.Fatal(err)
		}

		login, apart := adviseLogin.FindStringSubmatch(failure.Hint), adviseProfile.FindStringSubmatch(failure.Hint)

		switch {
		case strings.Contains(failure.Hint, "without MUSHER_API_KEY"):
			t.Setenv("MUSHER_API_KEY", "")
		case login != nil:
			if err = runWhole(t, fake, append(strings.Fields(login[1]), "--agent", "Balto", "--no-browser")...); err != nil {
				t.Fatalf("%s: %v", login[0], err)
			}
		case apart != nil:
			profile = apart[1]
		default:
			t.Fatalf("no advice to follow: %v, %q", err, failure.Hint)
		}
	}

	t.Fatal("the advice leads nowhere")
}

// runWhole runs the whole program, with a person who opens the link it shows.
func runWhole(t *testing.T, fake *authtest.AgentPlatform, arguments ...string) error {
	t.Helper()

	person := fake.Person(t)
	out := output.NewWriter(&bytes.Buffer{}, person, &terminal.Info{})
	out.NoInput = true

	root := newRootCmdWithOutput(out)
	root.SetArgs(arguments)
	cmd, err := root.ExecuteContextC(t.Context())

	person.Wait()

	// A command that fails leaves its log file to the end of the program. A test goes on, and
	// Windows removes no file that is open.
	if err != nil && cmd.PostRunE != nil {
		if closeErr := cmd.PostRunE(cmd, nil); closeErr != nil {
			t.Errorf("close the log: %v", closeErr)
		}
	}

	return err //nolint:wrapcheck // the command's own
}
