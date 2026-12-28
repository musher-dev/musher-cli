package main

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/cli/meta"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/wording"
)

// The names under which `musher work` uses what it shares with the packages of
// commands (docs/decisions/0005). They go when it does.

// How values and texts read on a terminal.
const emptyCell = wording.EmptyCell

var (
	oneLine     = wording.OneLine
	orDash      = wording.OrDash
	paragraph   = wording.Paragraph
	phrase      = wording.Phrase
	relativeAge = wording.RelativeAge
)

// What a command takes on its command line, and what it says about itself.
type lifecycle = meta.Lifecycle

var (
	usageFailure  = clierrors.UsageFailure
	withLifecycle = meta.WithLifecycle
)

// What the commands are made with.
type (
	call           = kit.Call
	commandSpec    = kit.CommandSpec
	getSpec[T any] = kit.GetSpec[T]
)

var (
	newNounCmd    = kit.NewNounCmd
	writeJSONLine = kit.WriteJSONLine
)

func newRunCmd(spec *kit.CommandSpec, run func(ctx context.Context, c *kit.Call) error) *cobra.Command {
	return kit.NewRunCmd(factory, spec, run)
}

func newGetCmd[T any](spec *kit.GetSpec[T]) *cobra.Command { return kit.NewGetCmd(factory, spec) }
