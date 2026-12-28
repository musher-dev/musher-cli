package main

import "github.com/musher-dev/musher-cli/internal/wording"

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
