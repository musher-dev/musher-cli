package agenthealth

import (
	"context"

	"github.com/musher-dev/musher-cli/internal/healthreport"
)

// beside is a harness that another part of this program is connected to, which knows
// better than `--version` whether it answers.
type beside struct {
	Harness

	answers func() bool
}

// Beside reads a harness whose connection says by itself whether it answers.
func Beside(harness Harness, answers func() bool) Harness {
	return &beside{Harness: harness, answers: answers}
}

// Standing implements Harness.
func (b *beside) Standing(ctx context.Context) Standing {
	standing := b.Harness.Standing(ctx)

	if b.answers() {
		standing.Ready = good
	} else if standing.Ready.Status != healthreport.ConditionFalse {
		standing.Ready = bad(healthreport.ReasonNotAnswering)
	}

	return standing
}
