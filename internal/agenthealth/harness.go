package agenthealth

import (
	"context"
	"time"

	"github.com/musher-dev/musher-cli/internal/healthreport"
)

// Harness reads one kind of program that runs an agent's conversations. It asks the
// program itself, and opens none of its files.
//
// No method fails: what cannot be read is unknown.
type Harness interface {
	// Kind is the harness's word in a report.
	Kind() string
	// Version reads whether it runs here and which version it is, "" when it does not say.
	Version(ctx context.Context) (version string, ready Reading)
	// Standing reads what seldom changes.
	Standing(ctx context.Context) Standing
	// Conversations reads what its conversations are doing now.
	Conversations(ctx context.Context) Conversations
}

// ReaderOf reads the harness that --harness calls by a name.
func ReaderOf(name string) Harness {
	switch name {
	case "codex":
		return NewCodex()
	case "openclaw":
		return NewOpenClaw()
	case "hermes":
		return NewHermes()
	default:
		return NewClaudeCode()
	}
}

// Standing is whether a harness can work at all.
type Standing struct {
	// Version is empty when the harness did not say.
	Version string
	Ready   Reading
	// SignedIn is about the harness's own sign-in to its model's provider.
	SignedIn Reading
	// SignInExpiresAt is the zero time when the harness did not say.
	SignInExpiresAt time.Time
}

func (s *Standing) isGood() bool {
	return s.Ready.Status == healthreport.ConditionTrue && s.SignedIn.Status == healthreport.ConditionTrue
}

// Conversations counts a harness's open conversations by what they are doing.
type Conversations struct {
	// Known is false when they could not be read, and the counts then say nothing.
	Known bool

	Working int
	Waiting int
	Idle    int
}
