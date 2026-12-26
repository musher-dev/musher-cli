package script_test

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestMCPServe talks to the real binary as an agent's client does, signed out:
// every line of stdout is the protocol's, and it leaves with exit code 0 when
// the client closes stdin and when it is told to stop.
func TestMCPServe(t *testing.T) {
	t.Parallel()

	binary, err := buildCLI()
	if err != nil {
		t.Fatal(err)
	}

	for name, end := range map[string]func(t *testing.T, server *exec.Cmd, stdin io.Closer){
		"stdin closes": func(t *testing.T, _ *exec.Cmd, stdin io.Closer) {
			t.Helper()

			if err := stdin.Close(); err != nil {
				t.Error(err)
			}
		},
		"SIGTERM": func(t *testing.T, server *exec.Cmd, _ io.Closer) {
			t.Helper()

			if err := server.Process.Signal(syscall.SIGTERM); err != nil {
				t.Error(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if name == "SIGTERM" && runtime.GOOS == "windows" {
				t.Skip("Windows has no SIGTERM to send")
			}

			serveOnce(t, binary, end)
		})
	}
}

// mcpServer is the command of a server that has a home of its own.
func mcpServer(t *testing.T, binary string) *exec.Cmd {
	t.Helper()

	home := t.TempDir()
	server := exec.CommandContext(t.Context(), binary, "mcp", "serve", "--desk", "support", "--role", "coordinator", "--name", "d2")

	server.Env = append(os.Environ(), "HOME="+home, "MUSHER_API_KEY=", "MUSHER_API_URL=http://127.0.0.1:1")
	for _, kind := range []string{"CONFIG", "DATA", "CACHE", "STATE"} {
		server.Env = append(server.Env, "MUSHER_"+kind+"_HOME="+filepath.Join(home, strings.ToLower(kind)))
	}

	return server
}

const mcpRequests = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"0"}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"add_work","arguments":{"title":"One"}}}
`

// TestMCPServeAnswersBeforeItEnds closes stdin right after a call, as a shell
// pipe does.
func TestMCPServeAnswersBeforeItEnds(t *testing.T) {
	t.Parallel()

	binary, err := buildCLI()
	if err != nil {
		t.Fatal(err)
	}

	for range 5 {
		server := mcpServer(t, binary)
		server.Stdin = strings.NewReader(mcpRequests)

		stdout, err := server.Output()
		if err != nil {
			t.Errorf("exit: %v", err)
		}

		if !strings.Contains(string(stdout), "BACKLOG") {
			t.Errorf("the last call got no answer: %q", stdout)
		}
	}
}

func serveOnce(t *testing.T, binary string, end func(t *testing.T, server *exec.Cmd, stdin io.Closer)) {
	t.Helper()

	server := mcpServer(t, binary)

	stdin, err := server.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}

	stdout, err := server.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}

	var stderr strings.Builder

	server.Stderr = &stderr

	if err = server.Start(); err != nil {
		t.Fatal(err)
	}

	stuck := time.AfterFunc(time.Minute, func() { _ = server.Process.Kill() })
	defer stuck.Stop()

	if _, err = io.WriteString(stdin, mcpRequests); err != nil {
		t.Fatal(err)
	}

	lines := bufio.NewReader(stdout)
	answer := ""

	for range 2 {
		line, readErr := lines.ReadString('\n')
		if readErr != nil {
			t.Fatalf("read an answer: %v\n%s", readErr, stderr.String())
		}

		var message struct {
			Version string `json:"jsonrpc"`
		}

		if err = json.Unmarshal([]byte(line), &message); err != nil || message.Version != "2.0" {
			t.Errorf("stdout has %q, which is not JSON-RPC", line)
		}

		answer = line
	}

	if !strings.Contains(answer, "BACKLOG") {
		t.Errorf("add_work answered %s", answer)
	}

	end(t, server, stdin)

	rest, err := io.ReadAll(lines)
	if err != nil || len(rest) > 0 {
		t.Errorf("after the last answer stdout has %q, %v", rest, err)
	}

	if err := server.Wait(); err != nil {
		t.Errorf("exit: %v", err)
	}

	if stderr.Len() > 0 {
		t.Errorf("stderr has %q", stderr.String())
	}
}
