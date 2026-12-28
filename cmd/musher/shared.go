package main

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/cli/meta"
	"github.com/musher-dev/musher-cli/internal/cli/source"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/session"
	"github.com/musher-dev/musher-cli/internal/wording"
)

// The names under which this package uses what it shares with the packages of
// commands (docs/decisions/0005). A command that gets a package of its own imports
// the shared ones itself, and what only it used here goes away.

// How values and texts read on a terminal.
const (
	emptyCell   = wording.EmptyCell
	stampLayout = wording.StampLayout
	yesText     = wording.YesText
)

var (
	counted     = wording.Counted
	messageOr   = wording.MessageOr
	oneLine     = wording.OneLine
	orDash      = wording.OrDash
	paragraph   = wording.Paragraph
	phrase      = wording.Phrase
	printable   = wording.Printable
	relativeAge = wording.RelativeAge
)

// What a command takes on its command line, and what it says about itself.
type lifecycle = meta.Lifecycle

var (
	argumentsOf       = meta.ArgumentsOf
	calls             = meta.Calls
	groupArgs         = meta.GroupArgs
	lifecycleOf       = meta.LifecycleOf
	pickBoolFlagOrEnv = meta.PickBoolFlagOrEnv
	pickFlagOrEnv     = meta.PickFlagOrEnv
	usageFailure      = clierrors.UsageFailure
	withLifecycle     = meta.WithLifecycle
)

// What the commands are made with.
type (
	call               = kit.Call
	commandSpec        = kit.CommandSpec
	getSpec[T any]     = kit.GetSpec[T]
	paramFlags         = kit.ParamFlags
	deployErrorPayload = kit.DeployErrorPayload
	deployInterrupt    = kit.DeployInterrupt
)

var (
	askerFor           = kit.AskerFor
	newNounCmd         = kit.NewNounCmd
	priceText          = kit.PriceText
	runningParts       = kit.RunningParts
	watchWithInterrupt = kit.WatchWithInterrupt
	writeJSONLine      = kit.WriteJSONLine
)

// The constructors of the commands, for the program that this package is.
var factory = kit.Factory{Service: kit.SignedIn}

func newRunCmd(spec *kit.CommandSpec, run func(ctx context.Context, c *kit.Call) error) *cobra.Command {
	return kit.NewRunCmd(factory, spec, run)
}

func newGetCmd[T any](spec *kit.GetSpec[T]) *cobra.Command { return kit.NewGetCmd(factory, spec) }

// The project a command works on.
type invalidProjectError = source.InvalidProjectError

var (
	findSource        = source.FindSource
	invalidDocuments  = source.InvalidDocuments
	loadProject       = source.LoadProject
	openProject       = source.OpenProject
	problem           = source.Problem
	problems          = source.Problems
	projectDeployment = source.ProjectDeployment
	sameDirectory     = source.SameDirectory
	shown             = source.Shown
	validateFailure   = source.ValidateFailure
)

// Signing in.
var (
	newAPIClientFromContext = session.NewAPIClientFromContext
	newPublicAPIClient      = session.NewPublicAPIClient
	requireAuthFromContext  = session.RequireAuthFromContext
)
