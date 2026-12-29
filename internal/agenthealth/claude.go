package agenthealth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/env"
	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
)

const (
	// claudeTimeout is how long one question to Claude Code may take.
	claudeTimeout = 10 * time.Second
	// mostOutput is the most that is read of one answer.
	mostOutput = 1 << 20
)

// errNotInstalled says that there is no Claude Code on the PATH.
var errNotInstalled = errors.New("claude is not on the PATH")

// ClaudeCode reads Claude Code through three of its commands and nothing else. Its
// credentials and transcripts are never opened: Anthropic's terms keep them from
// other programs. Of an answer only the fields used here are decoded, because
// `claude auth status` also names the person and their organization.
type ClaudeCode struct {
	// ask runs claude with arguments and returns its stdout, whatever it exits with.
	ask func(ctx context.Context, args ...string) ([]byte, error)
}

// NewClaudeCode reads the Claude Code that is on the PATH.
func NewClaudeCode() *ClaudeCode {
	return &ClaudeCode{ask: askClaude}
}

// Kind implements Harness.
func (*ClaudeCode) Kind() string { return client.HarnessClaudeCode }

// claudeVersion is the version at the start of "2.1.354 (Claude Code)".
var claudeVersion = regexp.MustCompile(`^(\d+(?:\.\d+)+(?:[-+][0-9A-Za-z.+-]+)?)(?:\s|$)`)

// Version reads whether Claude Code runs here and which version it is, "" when it does
// not say, with `claude --version`.
func (c *ClaudeCode) Version(ctx context.Context) (version string, ready Reading) {
	answer, err := c.ask(ctx, "--version")

	switch found := claudeVersion.FindSubmatch(answer); {
	case errors.Is(err, errNotInstalled):
		return "", bad(client.ReasonNotInstalled)
	case err != nil:
		return "", bad(client.ReasonNotAnswering)
	case found != nil:
		return string(found[1]), good
	default:
		return "", unknown
	}
}

// Standing implements Harness with `claude --version` and `claude auth status`.
func (c *ClaudeCode) Standing(ctx context.Context) Standing {
	standing := Standing{SignedIn: unknown}
	standing.Version, standing.Ready = c.Version(ctx)

	// One that does not say its version would not say this either.
	if standing.Ready.Status != client.ConditionFalse {
		standing.SignedIn, standing.SignInExpiresAt = c.signIn(ctx)
	}

	return standing
}

// signIn reads whether Claude Code is signed in, and until when. When it is not, it
// says so and exits with 1, so the answer counts and not the exit code.
func (c *ClaudeCode) signIn(ctx context.Context) (Reading, time.Time) {
	var status struct {
		LoggedIn       *bool     `json:"loggedIn"`
		LoginExpiresAt time.Time `json:"loginExpiresAt"`
	}

	answer, _ := c.ask(ctx, "auth", "status") //nolint:errcheck // an answer that is missing does not decode
	if json.Unmarshal(answer, &status) != nil || status.LoggedIn == nil {
		return unknown, time.Time{}
	}

	ends := status.LoginExpiresAt

	switch {
	case !ends.IsZero() && !ends.After(time.Now()):
		return bad(client.ReasonSignInExpired), ends
	case !*status.LoggedIn:
		return bad(client.ReasonSignedOut), ends
	default:
		return good, ends
	}
}

// Conversations implements Harness with `claude agents --json`. That is a research
// preview, so one word it did not use before makes the whole answer unknown.
func (c *ClaudeCode) Conversations(ctx context.Context) Conversations {
	var sessions []struct {
		Status string `json:"status"`
	}

	answer, err := c.ask(ctx, "agents", "--json")
	if err != nil || json.Unmarshal(answer, &sessions) != nil || sessions == nil {
		return Conversations{}
	}

	found := Conversations{Known: true}

	for _, session := range sessions {
		switch session.Status {
		case "busy":
			found.Working++
		case "waiting":
			found.Waiting++
		case "idle":
			found.Idle++
		default:
			return Conversations{}
		}
	}

	return found
}

// askClaude runs claude itself and no shell. What it writes to stderr is dropped.
func askClaude(ctx context.Context, args ...string) ([]byte, error) {
	program, err := exec.LookPath("claude")
	if err != nil {
		return nil, errNotInstalled
	}

	ctx, cancel := context.WithTimeout(ctx, claudeTimeout)
	defer cancel()

	answer := &limitedBuffer{left: mostOutput}

	cmd := exec.CommandContext(ctx, program, args...) //nolint:gosec // G204: Claude Code, with arguments fixed above
	cmd.Stdout = answer
	cmd.Env = claudeEnvironment(os.Environ())
	// Something it started could keep its stdout open after it was killed.
	cmd.WaitDelay = time.Second

	// The directory the reporter was started in may go, and claude does not start
	// in one that is gone.
	if home, homeErr := os.UserHomeDir(); homeErr == nil {
		cmd.Dir = home
	}

	if err := cmd.Run(); err != nil {
		return answer.held.Bytes(), repoerrors.Errorf("run claude: %w", err)
	}

	return answer.held.Bytes(), nil
}

// claudeEnvironment is what claude is given of this process's environment: all but
// the agent's Musher key, which it has no use for. Being asked how it is must not
// make it update itself.
func claudeEnvironment(own []string) []string {
	given := slices.DeleteFunc(slices.Clone(own), func(each string) bool {
		return strings.HasPrefix(each, env.APIKey+"=")
	})

	return append(given, "DISABLE_AUTOUPDATER=1")
}

// limitedBuffer holds up to so many bytes and refuses more. The buffer is a field
// of its own, because io.Copy would go past the limit through its ReadFrom.
type limitedBuffer struct {
	held bytes.Buffer
	left int
}

// Write implements io.Writer.
func (b *limitedBuffer) Write(data []byte) (int, error) {
	if len(data) > b.left {
		return 0, errors.New("claude said more than expected")
	}

	b.left -= len(data)

	return b.held.Write(data) //nolint:wrapcheck // a buffer's write never fails
}
