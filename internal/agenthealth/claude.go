package agenthealth

import (
	"context"
	"encoding/json"
	"regexp"
	"time"

	"github.com/musher-dev/musher-cli/internal/healthreport"
)

// ClaudeCode reads Claude Code through three of its commands and nothing else. Its
// credentials and transcripts are never opened: Anthropic's terms keep them from
// other programs. Of an answer only the fields used here are decoded, because
// `claude auth status` also names the person and their organization.
type ClaudeCode struct {
	ask question
}

// NewClaudeCode reads the Claude Code that is on the PATH.
func NewClaudeCode() *ClaudeCode {
	return &ClaudeCode{ask: askClaude}
}

// Kind implements Harness.
func (*ClaudeCode) Kind() string { return healthreport.HarnessClaudeCode }

// claudeVersion is the version at the start of "2.1.354 (Claude Code)".
var claudeVersion = regexp.MustCompile(`^(\d+(?:\.\d+)+(?:[-+][0-9A-Za-z.+-]+)?)(?:\s|$)`)

// Version reads whether Claude Code runs here and which version it is, "" when it does
// not say, with `claude --version`.
func (c *ClaudeCode) Version(ctx context.Context) (version string, ready Reading) {
	return versionOf(ctx, c.ask, claudeVersion)
}

// Standing implements Harness with `claude --version` and `claude auth status`.
func (c *ClaudeCode) Standing(ctx context.Context) Standing {
	standing := Standing{SignedIn: unknown}
	standing.Version, standing.Ready = c.Version(ctx)

	// One that does not say its version would not say this either.
	if standing.Ready.Status != healthreport.ConditionFalse {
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
		return bad(healthreport.ReasonSignInExpired), ends
	case !*status.LoggedIn:
		return bad(healthreport.ReasonSignedOut), ends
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

// askClaude keeps claude from updating itself for being asked how it is.
func askClaude(ctx context.Context, args ...string) ([]byte, error) {
	return ask(ctx, "claude", []string{"DISABLE_AUTOUPDATER=1"}, args)
}
