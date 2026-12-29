//go:build unix

package script_test

import (
	"os/exec"
	"strings"
	"testing"
)

// TestWorklistIsWatched has the real server change a worklist while somebody watches it in
// a terminal, signed out, until Ctrl-C.
func TestWorklistIsWatched(t *testing.T) {
	t.Parallel()
	forEachEdition(t, worklistIsWatched)
}

func worklistIsWatched(t *testing.T, _, binary string) {
	t.Helper()

	server := mcpServer(t, binary)
	agent := startMCP(t, server)
	agent.ask(t, strings.Split(strings.TrimSpace(mcpRequests), "\n")[0])
	agent.ask(t, strings.Split(strings.TrimSpace(mcpRequests), "\n")[1:]...)

	watch := exec.CommandContext(t.Context(), binary, "--no-color", "desk", "work", "list", "--local", "--watch")
	watch.Env = append(watch.Env, server.Env...)

	view := onScreen(t, watch)
	view.wait("support: 0 in progress, 0 ready, 1 in the backlog, 0 blocked", 1)

	agent.ask(t, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"add_work","arguments":{"title":"Another"}}}`)
	view.wait("Another", 1)
	view.press(ctrlC)

	if code := view.exitCode(); code != 0 || !strings.Contains(view.text(), "2 in the backlog") {
		t.Errorf("it ended with %d and showed %q", code, view.text())
	}

	if stderr := agent.end(t); stderr != "" {
		t.Errorf("the server's stderr = %q", stderr)
	}
}
