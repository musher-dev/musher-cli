package agenthealth

import (
	"context"
	"time"

	"github.com/musher-dev/musher-cli/internal/healthreport"
)

// beside is a harness that another part of this program is connected to, which knows
// better than `--version` whether it answers.
type beside struct {
	Harness

	answers func() bool

	// known is what the harness's program last said of itself, at readAt.
	known  Standing
	readAt time.Time
}

// Beside reads a harness whose connection says by itself whether it answers.
func Beside(harness Harness, answers func() bool) Harness {
	return &beside{Harness: harness, answers: answers}
}

// Standing implements Harness.
func (b *beside) Standing(ctx context.Context) Standing {
	standing := b.ofProgram(ctx)

	if b.answers() {
		standing.Ready = good
	} else if standing.Ready.Status != healthreport.ConditionFalse {
		standing.Ready = bad(healthreport.ReasonNotAnswering)
	}

	return standing
}

// ofProgram asks the program now and then only. To ask starts it, which takes an OpenClaw
// some seconds, and a report goes out each minute. One that is not there starts nothing.
func (b *beside) ofProgram(ctx context.Context) Standing {
	now := time.Now()

	isThere := b.known.Ready.Reason != healthreport.ReasonNotInstalled
	if !b.readAt.IsZero() && isThere && now.Sub(b.readAt) < standingLasts {
		return b.known
	}

	b.known, b.readAt = b.Harness.Standing(ctx), now

	return b.known
}
