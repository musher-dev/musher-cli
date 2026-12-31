package agenthealth

import (
	"context"
	"regexp"

	"github.com/musher-dev/musher-cli/internal/client"
)

// OpenClaw reads the version of an OpenClaw and nothing else yet. The platform takes no
// reports of it (https://github.com/musher-dev/platform-api/issues/3625).
type OpenClaw struct {
	ask question
}

// NewOpenClaw reads the OpenClaw that is on the PATH.
func NewOpenClaw() *OpenClaw {
	return &OpenClaw{ask: func(ctx context.Context, args ...string) ([]byte, error) { return ask(ctx, "openclaw", nil, args) }}
}

// Kind implements Harness.
func (*OpenClaw) Kind() string { return client.HarnessOpenClaw }

// openClawVersion is the version in "OpenClaw 2026.12.24 (f9a7b8a)".
var openClawVersion = regexp.MustCompile(`^OpenClaw (\d+(?:\.\d+)+(?:[-+][0-9A-Za-z.+-]+)?)(?:\s|$)`)

// Version implements Harness with `openclaw --version`.
func (o *OpenClaw) Version(ctx context.Context) (version string, ready Reading) {
	return versionOf(ctx, o.ask, openClawVersion)
}

// Standing implements Harness with `openclaw --version`.
func (o *OpenClaw) Standing(ctx context.Context) Standing {
	standing := Standing{SignedIn: unknown}
	standing.Version, standing.Ready = o.Version(ctx)

	return standing
}

// Conversations implements Harness. They are unknown.
func (*OpenClaw) Conversations(context.Context) Conversations { return Conversations{} }
