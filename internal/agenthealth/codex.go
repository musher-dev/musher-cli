package agenthealth

import (
	"context"
	"encoding/json"
	"regexp"

	"github.com/musher-dev/musher-cli/internal/healthreport"
)

// Codex reads OpenAI's Codex CLI through three of its commands and nothing else. Its
// sign-in, settings and transcripts are never opened. Of an answer only the fields used
// here are decoded, because `codex doctor` also names folders.
type Codex struct {
	ask question
}

// NewCodex reads the Codex that is on the PATH.
func NewCodex() *Codex {
	return &Codex{ask: func(ctx context.Context, args ...string) ([]byte, error) { return ask(ctx, "codex", nil, args) }}
}

// Kind implements Harness.
func (*Codex) Kind() string { return healthreport.HarnessCodex }

// codexVersion is the version in "codex-cli 0.163.0".
var codexVersion = regexp.MustCompile(`^codex(?:-cli)? (\d+(?:\.\d+)+(?:[-+][0-9A-Za-z.+-]+)?)(?:\s|$)`)

// Version implements Harness with `codex --version`.
func (c *Codex) Version(ctx context.Context) (version string, ready Reading) {
	return versionOf(ctx, c.ask, codexVersion)
}

// Standing implements Harness with `codex --version`, `codex login status` and `codex
// doctor`. Codex does not say when a sign-in ends.
func (c *Codex) Standing(ctx context.Context) Standing {
	standing := Standing{SignedIn: unknown}
	standing.Version, standing.Ready = c.Version(ctx)

	// One that does not say its version would not say this either.
	if standing.Ready.Status != healthreport.ConditionFalse {
		standing.SignedIn = c.signIn(ctx)
	}

	return standing
}

// signIn reads whether Codex can use its model. `codex login status` fails when nobody is
// signed in. That is also so where no sign-in is needed, as with a key in the environment
// or a model of the person's own, which only `codex doctor` tells apart.
func (c *Codex) signIn(ctx context.Context) Reading {
	if _, err := c.ask(ctx, "login", "status"); err == nil {
		return good
	}

	var found struct {
		Checks map[string]struct {
			Category string `json:"category"`
			Status   string `json:"status"`
		} `json:"checks"`
	}

	answer, _ := c.ask(ctx, "doctor", "--json") //nolint:errcheck // it fails when any check does, and an answer that is missing does not decode
	if json.Unmarshal(answer, &found) != nil {
		return unknown
	}

	reading := unknown

	for _, check := range found.Checks {
		switch {
		case check.Category != "auth":
		case check.Status == "fail":
			return bad(healthreport.ReasonSignedOut)
		case check.Status == "ok":
			reading = good
		}
	}

	return reading
}

// Conversations implements Harness. Codex has no command that tells what the
// conversations in its terminals are doing, so that is unknown.
func (*Codex) Conversations(context.Context) Conversations { return Conversations{} }
