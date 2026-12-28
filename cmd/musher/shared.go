package main

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/cli/home"
	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/cli/meta"
	"github.com/musher-dev/musher-cli/internal/cli/project"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/wording"
)

// The names under which this package uses what it shares with the packages of
// commands (docs/decisions/0005). A command that gets a package of its own imports
// the shared ones itself, and what only it used here goes away.

// How values and texts read on a terminal.
const (
	emptyCell = wording.EmptyCell
)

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
	groupArgs         = meta.GroupArgs
	lifecycleOf       = meta.LifecycleOf
	pickBoolFlagOrEnv = meta.PickBoolFlagOrEnv
	pickFlagOrEnv     = meta.PickFlagOrEnv
	usageFailure      = clierrors.UsageFailure
	withLifecycle     = meta.WithLifecycle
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

// The constructors of the commands, for the program that this package is.
var factory = kit.Factory{Service: kit.SignedIn}

func newRunCmd(spec *kit.CommandSpec, run func(ctx context.Context, c *kit.Call) error) *cobra.Command {
	return kit.NewRunCmd(factory, spec, run)
}

func newGetCmd[T any](spec *kit.GetSpec[T]) *cobra.Command { return kit.NewGetCmd(factory, spec) }

// homeScreen is the interactive UI.
var homeScreen = home.New(project.Engine)
