package main

import (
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
