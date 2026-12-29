package desk

import (
	"context"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/terminal"
)

const (
	watchInterval = 2 * time.Second

	// clearScreen puts the cursor in the corner and clears what is below it.
	clearScreen = "\x1b[H\x1b[2J"
)

// needTerminal refuses to draw where nobody would see it.
func needTerminal(out *output.Writer) error {
	if out.JSON || !out.Terminal().IsTTY {
		return clierrors.UsageFailure("--watch draws on a terminal", "Leave it out to list the work once")
	}

	return nil
}

// Watch reads a text again and again, and draws it whenever it looks different, until
// Ctrl-C. command prints all of a text that is longer than the screen.
func Watch(ctx context.Context, out *output.Writer, command string, read func(ctx context.Context) (string, error)) error {
	if err := needTerminal(out); err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(ctx, os.Interrupt)
	defer stop()

	tick := time.NewTicker(watchInterval)
	defer tick.Stop()

	view := &screen{out: out, size: terminal.Size, command: command}
	defer view.end()

	return view.follow(ctx, tick.C, read)
}

// screen draws a text over the one before it.
type screen struct {
	out  *output.Writer
	size func() (width, height int)
	// command prints all of the text.
	command string

	text          string
	width, height int
}

// follow draws what read answers, and reads again at each tick. That the context ends is
// how a watch ends, and no failure.
func (s *screen) follow(ctx context.Context, tick <-chan time.Time, read func(ctx context.Context) (string, error)) error {
	for ctx.Err() == nil {
		text, err := read(ctx)
		if err == nil {
			s.draw(text)
		} else if ctx.Err() == nil {
			return err
		}

		select {
		case <-ctx.Done():
		case <-tick:
		}
	}

	return nil
}

// draw reads the size each time: a person can change it, and then the terminal has
// moved what was drawn. It writes only when something changed.
func (s *screen) draw(text string) {
	width, height := s.size()
	if text == s.text && width == s.width && height == s.height {
		return
	}

	s.text, s.width, s.height = text, width, height
	s.out.Print("%s%s", clearScreen, fitScreen(text, s.command, width, height))
}

// end leaves the cursor below what was drawn, which has no newline at its end.
func (s *screen) end() {
	if s.text != "" {
		s.out.Print("\n")
	}
}

// fitScreen cuts a text to a screen, on which the top, where what matters most
// is, would otherwise scroll away. No line is left to wrap, and there is no
// newline at the end: it would scroll a full screen by one.
func fitScreen(text, command string, width, height int) string {
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")

	if len(lines) > height {
		lines = lines[:height]

		if height > 1 {
			lines[height-1] = "... and more below. See all of it with '" + command + "'"
		}
	}

	for i, line := range lines {
		lines[i] = ansi.Truncate(line, width, "")
	}

	return strings.Join(lines, "\n")
}
