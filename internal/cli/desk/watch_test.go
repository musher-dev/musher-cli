package desk

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	"github.com/musher-dev/musher-cli/internal/deskwork"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/terminal"
)

func TestFitScreen(t *testing.T) {
	t.Parallel()

	list := sampleWork()
	list.Items[0].Blocks[0].Note = strings.Repeat("価格 ", 60)
	text := worklistsText([]deskwork.Listing{{Desk: list.Desk, Items: list.Items}}, nil, workNow)

	for _, size := range [][2]int{{200, 50}, {80, 24}, {80, 8}, {40, 6}, {10, 2}, {1, 1}} {
		width, height := size[0], size[1]
		lines := strings.Split(fitScreen(text, "musher desk work list --local", width, height), "\n")

		if len(lines) > height {
			t.Errorf("%dx%d: %d lines", width, height, len(lines))
		}

		for _, line := range lines {
			if ansi.StringWidth(line) > width {
				t.Errorf("%dx%d: %q wraps", width, height, line)
			}
		}

		if height >= 6 && !strings.Contains(strings.Join(lines, "\n"), "Needs input") {
			t.Errorf("%dx%d hides what needs input", width, height)
		}
	}

	if got := fitScreen("1\n2\n3\n", "musher x", 80, 2); got != "1\n... and more below. See all of it with 'musher x'" {
		t.Errorf("cut = %q", got)
	}

	if got := fitScreen("1\n2\n", "", 80, 2); got != "1\n2" {
		t.Errorf("fits = %q", got)
	}
}

func TestScreenFollowsItsSize(t *testing.T) {
	t.Parallel()

	var stdout, stderr bytes.Buffer

	height := 5
	view := &screen{
		out:  output.NewWriter(&stdout, &stderr, &terminal.Info{}),
		size: func() (int, int) { return 80, height },
	}

	drawn := func() string {
		stdout.Reset()
		view.draw("1\n2\n3\n")

		return strings.TrimPrefix(stdout.String(), clearScreen)
	}

	if got := drawn(); got != "1\n2\n3" {
		t.Errorf("first = %q", got)
	}

	if got := drawn(); got != "" {
		t.Errorf("nothing changed, and it drew %q", got)
	}

	height = 1

	if got := drawn(); got != "1" {
		t.Errorf("after the resize = %q", got)
	}
}

func TestScreenFollowsWhatIsRead(t *testing.T) {
	t.Parallel()

	out, stdout, _ := clitest.Writer(true, false)
	failure := errors.New("the file is gone")
	tick := make(chan time.Time, 10)

	follow := func(ctx context.Context, read func(times int) (string, error)) (string, error) {
		stdout.Reset()

		times := 0
		view := &screen{out: out, size: func() (int, int) { return 80, 24 }}
		err := view.follow(ctx, tick, func(context.Context) (string, error) {
			times++

			tick <- time.Time{}

			return read(times)
		})
		view.end()

		return stdout.String(), err
	}

	got, err := follow(t.Context(), func(times int) (string, error) {
		if times == 4 {
			return "", failure
		}

		return []string{"one", "one", "two"}[times-1], nil
	})
	if !errors.Is(err, failure) || got != clearScreen+"one"+clearScreen+"two\n" {
		t.Errorf("it drew %q and ended with %v", got, err)
	}

	// Ctrl-C while it reads is no failure of the reading.
	ctx, stop := context.WithCancel(t.Context())

	got, err = follow(ctx, func(times int) (string, error) {
		if times == 2 {
			stop()

			return "", failure
		}

		return "one", nil
	})
	if err != nil || got != clearScreen+"one\n" {
		t.Errorf("stopped, it drew %q and ended with %v", got, err)
	}
}

func TestWatchNeedsATerminal(t *testing.T) {
	withWorklist(t, "First")

	for args, message := range map[string]string{
		"list --watch":                              "--desk is needed to list",
		"list --watch --desk support":               "--watch is for --local",
		"list --watch --local":                      "--watch draws on a terminal",
		"list --watch --local --json":               "--watch draws on a terminal",
		"list --watch --local --desk nobody --json": "--watch draws on a terminal",
	} {
		stdout, _, err := runLocal(t, strings.Fields(args)...)
		clitest.WantExit(t, err, clierrors.ExitUsage, message)

		if stdout != "" {
			t.Errorf("%s wrote %q", args, stdout)
		}
	}
}
