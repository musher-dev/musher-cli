package agenthealth

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/musher-dev/musher-cli/internal/healthreport"
)

// said is what a fake Claude Code answers to each question, by its arguments.
type said map[string]struct {
	stdout string
	err    error
}

func (s said) claude() *ClaudeCode {
	return &ClaudeCode{ask: func(_ context.Context, args ...string) ([]byte, error) {
		answer := s[strings.Join(args, " ")]

		return []byte(answer.stdout), answer.err
	}}
}

var errExit = errors.New("exit status 1")

func TestClaudeStanding(t *testing.T) {
	t.Parallel()

	const (
		version = "2.1.354 (Claude Code)\n"
		later   = "2999-01-07T07:24:52.879Z"
		past    = "2020-01-07T07:24:52Z"
	)

	for name, test := range map[string]struct {
		version string
		err     error
		status  string
		want    Standing
	}{
		"signed in": {
			version: version, status: `{"loggedIn": true, "loginExpiresAt": "` + later + `"}`,
			want: Standing{Version: "2.1.354", Ready: good, SignedIn: good},
		},
		"signed in with a key, which does not end": {
			version: version, status: `{"loggedIn": true, "loginExpiresAt": null}`,
			want: Standing{Version: "2.1.354", Ready: good, SignedIn: good},
		},
		"signed out": {
			version: version, status: `{"loggedIn": false, "loginExpiresAt": null}`,
			want: Standing{Version: "2.1.354", Ready: good, SignedIn: bad(healthreport.ReasonSignedOut)},
		},
		"the sign-in ended": {
			version: version, status: `{"loggedIn": true, "loginExpiresAt": "` + past + `"}`,
			want: Standing{Version: "2.1.354", Ready: good, SignedIn: bad(healthreport.ReasonSignInExpired)},
		},
		"no longer says whether it is signed in": {
			version: version, status: `{"state": "in"}`,
			want: Standing{Version: "2.1.354", Ready: good, SignedIn: unknown},
		},
		"says it in another way": {
			version: version, status: `Logged in as somebody`,
			want: Standing{Version: "2.1.354", Ready: good, SignedIn: unknown},
		},
		"a version of another shape": {
			version: "Claude Code, spring edition", status: `{"loggedIn": true}`,
			want: Standing{Ready: unknown, SignedIn: good},
		},
		"not installed": {
			err:  errNotInstalled,
			want: Standing{Ready: bad(healthreport.ReasonNotInstalled), SignedIn: unknown},
		},
		"does not answer": {
			version: version, err: errExit, status: `{"loggedIn": true}`,
			want: Standing{Ready: bad(healthreport.ReasonNotAnswering), SignedIn: unknown},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// `claude auth status` exits with 1 when it is signed out.
			got := said{"--version": {test.version, test.err}, "auth status": {test.status, errExit}}.claude().Standing(t.Context())
			got.SignInExpiresAt = time.Time{}

			if got != test.want {
				t.Errorf("got %+v, want %+v", got, test.want)
			}
		})
	}
}

func TestClaudeConversations(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		stdout string
		err    error
		want   Conversations
	}{
		"some": {
			stdout: `[{"status": "busy"}, {"status": "waiting", "name": "x"}, {"status": "busy"}, {"status": "idle"}]`,
			want:   Conversations{Known: true, Working: 2, Waiting: 1, Idle: 1},
		},
		"none":                {stdout: `[]`, want: Conversations{Known: true}},
		"null":                {stdout: `null`},
		"nothing":             {},
		"an object":           {stdout: `{"sessions": []}`},
		"a word it never had": {stdout: `[{"status": "waiting"}, {"status": "paused"}]`},
		"no status":           {stdout: `[{"state": "busy"}]`},
		"a failure":           {stdout: `[]`, err: errExit},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if got := (said{"agents --json": {test.stdout, test.err}}).claude().Conversations(t.Context()); got != test.want {
				t.Errorf("got %+v, want %+v", got, test.want)
			}
		})
	}
}

// installClaude puts a script called claude first on the PATH.
func installClaude(t *testing.T, script string) {
	t.Helper()

	if runtime.GOOS == "windows" {
		t.Skip("the fake claude is a shell script")
	}

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "claude"), []byte("#!/bin/sh\n"+script), 0o700); err != nil {
		t.Fatal(err)
	}

	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestAskClaude(t *testing.T) {
	installClaude(t, `echo "$#|$1|key=$MUSHER_API_KEY|updates=$DISABLE_AUTOUPDATER|$PWD"; echo "secret" >&2`)

	// The shell prints the folder it really is in, and macOS links to its temporary folder.
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	t.Setenv("HOME", home)
	t.Setenv("MUSHER_API_KEY", "mush_test")

	got, err := askClaude(t.Context(), "$(id); true")
	if want := "1|$(id); true|key=|updates=1|" + home + "\n"; err != nil || string(got) != want {
		t.Errorf("got %q, %v, want %q", got, err, want)
	}
}

func TestAskClaudeGivesUp(t *testing.T) {
	for name, script := range map[string]string{
		"it hangs, and so does what it started": "sleep 60 & sleep 60",
		"it says too much":                      "head -c 2000000 /dev/zero",
	} {
		t.Run(name, func(t *testing.T) {
			installClaude(t, script)

			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()

			started := time.Now()

			got, err := askClaude(ctx)
			if err == nil || len(got) > mostOutput {
				t.Errorf("got %d bytes, %v", len(got), err)
			}

			if waited := time.Since(started); waited > 20*time.Second {
				t.Errorf("it took %s", waited)
			}
		})
	}
}

func TestAskClaudeWithoutOne(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	if _, err := askClaude(t.Context(), "--version"); !errors.Is(err, errNotInstalled) {
		t.Errorf("error = %v", err)
	}
}
