package script_test

import (
	"bytes"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/musher-dev/musher-cli/internal/testutil/desktest"
)

// TestWorklistIsSynced has the real server change a worklist, signed out, while two
// real syncs send it, and stops them in the middle of a send.
func TestWorklistIsSynced(t *testing.T) {
	t.Parallel()
	forEachEdition(t, worklistIsSynced)
}

func worklistIsSynced(t *testing.T, _, binary string) {
	t.Helper()

	if runtime.GOOS == "windows" {
		t.Skip("Windows has no SIGTERM to send")
	}

	const calls = 40

	musher := desktest.New(t)

	var holds atomic.Bool

	inSend, goOn := make(chan struct{}, 100), make(chan struct{})

	musher.SetFault(func(operation string, _ int) desktest.Fault {
		if operation != desktest.Sync || !holds.Load() {
			return desktest.Fault{}
		}

		return desktest.Fault{IsLost: true, Before: func() { inSend <- struct{}{}; <-goOn }}
	})

	served := httptest.NewServer(musher)
	t.Cleanup(served.Close)

	server := mcpServer(t, binary)
	agent := startMCP(t, server)
	agent.ask(t, strings.Split(strings.TrimSpace(mcpRequests), "\n")[0])
	agent.ask(t, strings.Split(strings.TrimSpace(mcpRequests), "\n")[1:]...)

	run := func(args ...string) *syncing {
		sync := &syncing{Cmd: exec.CommandContext(t.Context(), binary, append([]string{"desk", "work", "sync", "--desk", "support"}, args...)...)}
		sync.Stdout, sync.Stderr = &sync.stdout, &sync.stderr
		sync.Env = append(sync.Env, server.Env...)
		sync.Env = append(sync.Env, "MUSHER_API_KEY="+desktest.Agent, "MUSHER_API_URL="+served.URL,
			"MUSHER_RUNTIME_DIR="+filepath.Dir(worklistFile(server)))

		if err := sync.Start(); err != nil {
			t.Fatal(err)
		}

		return sync
	}

	// Nobody agreed yet, and there is nobody to ask.
	if refused := run("--once"); refused.ends(t) != 15 || musher.Count(desktest.Claim) != 0 {
		t.Errorf("without --yes: %q", refused.stderr.String())
	}

	if first := run("--once", "--yes"); first.ends(t) != 0 || first.stdout.Len() > 0 || strings.Join(musher.Open(), " ") != "One" {
		t.Errorf("Musher has %q, and it said %q", musher.Open(), first.stderr.String())
	}

	both := []*syncing{run(), run()}

	for range calls {
		request := `{"jsonrpc":"2.0","id":10,"method":"tools/call","params":{"name":"add_work","arguments":{"title":"More"}}}`
		if answer := agent.ask(t, request); strings.Contains(answer, "isError") {
			t.Fatal(answer)
		}
	}

	waitFor(t, func() bool { return len(musher.Open()) == calls+1 })

	holds.Store(true)
	agent.ask(t, `{"jsonrpc":"2.0","id":11,"method":"tools/call","params":{"name":"add_work","arguments":{"title":"Last"}}}`)

	for range both {
		select {
		case <-inSend:
		case <-time.After(2 * time.Minute):
			t.Fatal("nothing was sent")
		}
	}

	stopped := time.Now()

	for _, sync := range both {
		if err := sync.Process.Signal(syscall.SIGTERM); err != nil {
			t.Error(err)
		}
	}

	for _, sync := range both {
		if code := sync.ends(t); code != 0 || sync.stdout.Len() > 0 || strings.Contains(sync.stderr.String(), "ERROR") {
			t.Errorf("exit code %d, stdout %q, stderr %q", code, sync.stdout.String(), sync.stderr.String())
		}
	}

	if took := time.Since(stopped); took > 10*time.Second {
		t.Errorf("they took %s to stop", took)
	}

	holds.Store(false)
	close(goOn)

	if last := run("--once"); last.ends(t) != 0 || len(musher.Open()) != calls+2 {
		t.Errorf("Musher has %d items, and it said %q", len(musher.Open()), last.stderr.String())
	}

	// Two syncs at once sent no line twice.
	if lines := musher.Lines(); len(lines) != calls+2 {
		t.Errorf("Musher has %d lines for %d changes", len(lines), calls+2)
	}

	// The list is still read here when Musher cannot be reached, and says how the two stand.
	served.Close()
	agent.ask(t, `{"jsonrpc":"2.0","id":12,"method":"tools/call","params":{"name":"add_work","arguments":{"title":"Unsent"}}}`)

	for args, want := range map[string]string{
		"":       "support was last synced",
		"--json": `"unsentChanges":1`,
	} {
		local := &syncing{Cmd: exec.CommandContext(t.Context(), binary,
			append([]string{"desk", "work", "list", "--local", "--desk", "support"}, strings.Fields(args)...)...)}
		local.Stdout, local.Stderr = &local.stdout, &local.stderr
		local.Env = append(local.Env, server.Env...)

		if err := local.Start(); err != nil {
			t.Fatal(err)
		}

		if code, said := local.ends(t), local.stdout.String()+local.stderr.String(); code != 0 ||
			!strings.Contains(said, "Unsent") || !strings.Contains(said, want) {
			t.Errorf("list --local %s: exit code %d, %q", args, code, said)
		}
	}

	if stderr := agent.end(t); stderr != "" {
		t.Errorf("the server's stderr = %q", stderr)
	}
}

type syncing struct {
	*exec.Cmd

	stdout, stderr bytes.Buffer
}

func (s *syncing) ends(t *testing.T) int {
	t.Helper()

	stuck := time.AfterFunc(time.Minute, func() { _ = s.Process.Kill() })
	defer stuck.Stop()

	_ = s.Wait() // the exit code is what is looked at

	return s.ProcessState.ExitCode()
}

func waitFor(t *testing.T, isSo func() bool) {
	t.Helper()

	for deadline := time.Now().Add(2 * time.Minute); !isSo(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("it never came to be")
		}
	}
}
