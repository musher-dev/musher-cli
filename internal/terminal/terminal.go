// Package terminal provides terminal detection and capabilities.
package terminal

import (
	"os"

	"github.com/musher-dev/musher-cli/internal/env"
	"golang.org/x/term"
)

// Info holds terminal capability information.
type Info struct {
	IsTTY     bool
	NoColor   bool
	Width     int
	Height    int
	ForceFlag bool
}

// Detect returns terminal information for the current environment.
func Detect() *Info {
	isTTY := term.IsTerminal(int(os.Stdout.Fd()))
	width, height := Size()

	_, noColor := env.Lookup(env.NoColor)

	if env.Get(env.Term) == "dumb" {
		noColor = true
	}

	return &Info{
		IsTTY:   isTTY,
		NoColor: noColor,
		Width:   width,
		Height:  height,
	}
}

// Size is how many columns and rows stdout has now, or 80 and 24 when it does not
// say.
func Size() (width, height int) {
	width, height, err := term.GetSize(int(os.Stdout.Fd()))
	if err != nil || width <= 0 || height <= 0 {
		return 80, 24
	}

	return width, height
}

// IsTerminal reports whether a stream is a terminal, and so has a person at it.
func IsTerminal(stream any) bool {
	file, ok := stream.(*os.File)

	return ok && term.IsTerminal(int(file.Fd()))
}

// ColorEnabled returns true if colored output should be used.
func (t *Info) ColorEnabled() bool {
	if t.ForceFlag {
		return false
	}

	return t.IsTTY && !t.NoColor
}

// InteractiveEnabled returns true if interactive prompts are allowed.
func (t *Info) InteractiveEnabled() bool {
	return t.IsTTY
}

// SpinnersEnabled returns true if spinners should be used.
func (t *Info) SpinnersEnabled() bool {
	return t.IsTTY && !t.NoColor
}
