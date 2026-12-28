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

	"github.com/musher-dev/musher-cli/internal/deskwork"
	"github.com/musher-dev/musher-cli/internal/deskwork/sqlitestore"
)

// TestMCPServe talks to the real binary as an agent's client does, signed out:
// every line of stdout is the protocol's, and it leaves with exit code 0 when
// the client closes stdin and when it is told to stop.
func TestMCPServe(t *testing.T) {
	t.Parallel()
	forEachEdition(t, mcpServes)
}

func mcpServes(t *testing.T, _, binary string) {
	t.Helper()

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
	forEachEdition(t, mcpAnswersBeforeItEnds)
}

func mcpAnswersBeforeItEnds(t *testing.T, _, binary string) {
	t.Helper()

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

// mcpClient is a server that is running, spoken to one call at a time.
type mcpClient struct {
	stdin  io.WriteCloser
	stdout *bufio.Reader
	server *exec.Cmd
	stderr strings.Builder
}

func startMCP(t *testing.T, server *exec.Cmd) *mcpClient {
	t.Helper()

	client := &mcpClient{server: server}
	server.Stderr = &client.stderr

	stdin, err := server.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}

	stdout, err := server.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}

	client.stdin, client.stdout = stdin, bufio.NewReader(stdout)

	if err := server.Start(); err != nil {
		t.Fatal(err)
	}

	stuck := time.AfterFunc(time.Minute, func() { _ = server.Process.Kill() })

	t.Cleanup(func() { stuck.Stop() })

	return client
}

// ask sends lines and returns the one answer they get.
func (c *mcpClient) ask(t *testing.T, lines ...string) string {
	t.Helper()

	if _, err := io.WriteString(c.stdin, strings.Join(lines, "\n")+"\n"); err != nil {
		t.Fatal(err)
	}

	answer, err := c.stdout.ReadString('\n')
	if err != nil {
		t.Fatalf("read an answer: %v", err)
	}

	return answer
}

func (c *mcpClient) end(t *testing.T) (stderr string) {
	t.Helper()

	if err := c.stdin.Close(); err != nil {
		t.Error(err)
	}

	if err := c.server.Wait(); err != nil {
		t.Errorf("exit: %v", err)
	}

	return c.stderr.String()
}

// worklistFile is where a server that mcpServer made keeps its worklist.
func worklistFile(server *exec.Cmd) string {
	file := ""

	for _, each := range server.Env {
		if home, found := strings.CutPrefix(each, "MUSHER_DATA_HOME="); found {
			// The last one counts, as it does for the process.
			file = filepath.Join(home, "work", "worklists.db")
		}
	}

	return file
}

// TestMCPServeStartsWithoutItsFile has a directory where the file belongs. The
// server says so at each call, and works from the moment the file can be made.
func TestMCPServeStartsWithoutItsFile(t *testing.T) {
	t.Parallel()
	forEachEdition(t, mcpStartsWithoutItsFile)
}

func mcpStartsWithoutItsFile(t *testing.T, _, binary string) {
	t.Helper()

	server := mcpServer(t, binary)
	server.Args = append(server.Args, "--limit", "3")
	file := worklistFile(server)

	if err := os.MkdirAll(file, 0o700); err != nil {
		t.Fatal(err)
	}

	client := startMCP(t, server)
	hello := strings.Split(strings.TrimSpace(mcpRequests), "\n")

	if answer := client.ask(t, hello[0]); !strings.Contains(answer, "serverInfo") {
		t.Errorf("initialize = %s", answer)
	}

	for range 2 {
		if answer := client.ask(t, hello[1:]...); !strings.Contains(answer, "UNAVAILABLE") {
			t.Errorf("add_work = %s", answer)
		}

		hello = append(hello[:1], hello[len(hello)-1])
	}

	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}

	if answer := client.ask(t, hello[1]); !strings.Contains(answer, "BACKLOG") {
		t.Errorf("add_work = %s", answer)
	}

	list := `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"list_work","arguments":{}}}`
	if answer := client.ask(t, list); !strings.Contains(answer, `\"inProgressLimit\":3`) {
		t.Errorf("--limit was lost: %s", answer)
	}

	if stderr := client.end(t); !strings.Contains(stderr, "worklist cannot be used") {
		t.Errorf("stderr = %q", stderr)
	}
}

// TestMCPServeStartsWhileTheFileIsBusy has another process in the middle of a
// change for as long as the server starts.
func TestMCPServeStartsWhileTheFileIsBusy(t *testing.T) {
	t.Parallel()
	forEachEdition(t, mcpStartsWhileTheFileIsBusy)
}

func mcpStartsWhileTheFileIsBusy(t *testing.T, _, binary string) {
	t.Helper()

	server := mcpServer(t, binary)
	server.Args = append(server.Args, "--limit", "3")

	store, err := sqlitestore.Open(t.Context(), worklistFile(server))
	if err != nil {
		t.Fatal(err)
	}

	defer store.Close()

	hello := strings.Split(strings.TrimSpace(mcpRequests), "\n")

	var client *mcpClient

	if err := store.Write(t.Context(), "other", func(deskwork.Writer) error {
		client = startMCP(t, server)
		started := time.Now()

		client.ask(t, hello[0])

		if waited := time.Since(started); waited > 10*time.Second {
			t.Errorf("the server answered after %s", waited)
		}

		return nil
	}); err != nil {
		t.Fatal(err)
	}

	if answer := client.ask(t, hello[1:]...); !strings.Contains(answer, "BACKLOG") {
		t.Errorf("add_work = %s", answer)
	}

	client.end(t)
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
