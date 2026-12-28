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
	bytesText       = wording.BytesText
	counted         = wording.Counted
	firstLine       = wording.FirstLine
	formatTimestamp = wording.FormatTimestamp
	messageOr       = wording.MessageOr
	oneLine         = wording.OneLine
	orDash          = wording.OrDash
	paragraph       = wording.Paragraph
	phrase          = wording.Phrase
	plainWord       = wording.PlainWord
	printable       = wording.Printable
	relativeAge     = wording.RelativeAge
	yesOrNo         = wording.YesOrNo
)

// What a command takes on its command line, and what it says about itself.
type lifecycle = meta.Lifecycle

const (
	annotationOperations = meta.AnnotationOperations
	offeringAgents       = meta.OfferingAgents
	offeringDesks        = meta.OfferingDesks
	offeringIdle         = meta.OfferingIdle
)

var (
	argumentsOf       = meta.ArgumentsOf
	calls             = meta.Calls
	countArgs         = meta.CountArgs
	flagsNeedOffering = meta.FlagsNeedOffering
	forMachines       = meta.ForMachines
	groupArgs         = meta.GroupArgs
	lifecycleOf       = meta.LifecycleOf
	needsOffering     = meta.NeedsOffering
	noArgs            = meta.NoArgs
	pickBoolFlagOrEnv = meta.PickBoolFlagOrEnv
	pickFlagOrEnv     = meta.PickFlagOrEnv
	usageFailure      = clierrors.UsageFailure
	wireWord          = meta.WireWord
	withLifecycle     = meta.WithLifecycle
)

// What the commands are made with.
type (
	call               = kit.Call
	commandSpec        = kit.CommandSpec
	column[T any]      = kit.Column[T]
	listSpec[T any]    = kit.ListSpec[T]
	getSpec[T any]     = kit.GetSpec[T]
	actionSpec[T any]  = kit.ActionSpec[T]
	confirmation       = kit.Confirmation
	paramFlags         = kit.ParamFlags
	valueFlags         = kit.ValueFlags
	valueSource        = kit.ValueSource
	deployErrorPayload = kit.DeployErrorPayload
	deployInterrupt    = kit.DeployInterrupt
)

const waitsHelp = kit.WaitsHelp

var (
	also               = kit.Also
	askerFor           = kit.AskerFor
	findsDeployment    = kit.FindsDeployment
	looksLikeJSON      = kit.LooksLikeJSON
	newNounCmd         = kit.NewNounCmd
	newValuePrompter   = kit.NewValuePrompter
	priceText          = kit.PriceText
	readValue          = kit.ReadValue
	runningParts       = kit.RunningParts
	showValue          = kit.ShowValue
	watchWithInterrupt = kit.WatchWithInterrupt
	writeFields        = kit.WriteFields
	writeJSONLine      = kit.WriteJSONLine
)

// The constructors of the commands, for the program that this package is.
var factory = kit.Factory{Service: platformService}

func newRunCmd(spec *kit.CommandSpec, run func(ctx context.Context, c *kit.Call) error) *cobra.Command {
	return kit.NewRunCmd(factory, spec, run)
}

func newListCmd[T any](spec *kit.ListSpec[T]) *cobra.Command { return kit.NewListCmd(factory, spec) }

func newGetCmd[T any](spec *kit.GetSpec[T]) *cobra.Command { return kit.NewGetCmd(factory, spec) }

func newActionCmd[T any](spec *kit.ActionSpec[T]) *cobra.Command {
	return kit.NewActionCmd(factory, spec)
}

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
	browserSession          = session.BrowserSession
	isStoredAPIKey          = session.IsStoredAPIKey
	newAPIClientFromContext = session.NewAPIClientFromContext
	newPublicAPIClient      = session.NewPublicAPIClient
	requireAuthFromContext  = session.RequireAuthFromContext
	storedSessionFrom       = session.StoredSessionFrom
)
