package terminal

import (
	"context"
	"os/exec"
	"runtime"
	"time"

	"github.com/musher-dev/musher-cli/internal/env"
)

// browserPatience is how long a command that opens a link has to fail. One that
// still runs then is taken to be the browser itself.
const browserPatience = 3 * time.Second

// OpenBrowser shows a link in the person's browser, and says whether it could.
// It does not try from a session that came in over SSH, whose browser is on
// another machine, unless BROWSER says how.
func OpenBrowser(ctx context.Context, link string) bool {
	for _, command := range browserCommands(runtime.GOOS, env.Get) {
		if run(ctx, append(command, link)) {
			return true
		}
	}

	return false
}

// browserCommands are the commands to try on a system, the best first.
func browserCommands(system string, getenv func(string) string) [][]string {
	if preferred := getenv(env.Browser); preferred != "" {
		return [][]string{{preferred}}
	}

	if getenv(env.SSHConnection) != "" {
		return nil
	}

	switch system {
	case "darwin":
		return [][]string{{"open"}}
	case "windows":
		return [][]string{{"rundll32", "url.dll,FileProtocolHandler"}}
	}

	if getenv(env.WSLDistro) != "" {
		return [][]string{{"wslview"}, {"rundll32.exe", "url.dll,FileProtocolHandler"}}
	}

	if getenv(env.Display) == "" && getenv(env.WaylandDisplay) == "" {
		return nil
	}

	return [][]string{{"xdg-open"}}
}

func run(ctx context.Context, command []string) bool {
	// The browser outlives this program, so nothing here may end it.
	started := exec.CommandContext(context.WithoutCancel(ctx), command[0], command[1:]...) //nolint:gosec // G204: the person's own browser
	if err := started.Start(); err != nil {
		return false
	}

	ended := make(chan error, 1)

	go func() { ended <- started.Wait() }()

	select {
	case err := <-ended:
		return err == nil
	case <-time.After(browserPatience):
		return true
	case <-ctx.Done():
		return false
	}
}
