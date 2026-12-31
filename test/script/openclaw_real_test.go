//go:build !windows

package script_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// realOpenClaw names the folder that holds a real openclaw program. CI has none, so this
// test is run by hand (docs/engineering/agent-run.md, "Tests").
const realOpenClaw = "MUSHER_TEST_OPENCLAW"

// prompts is a stand-in for a model. It answers "ok", costs nothing, and keeps all that it
// was sent.
type prompts struct {
	mu   sync.Mutex
	kept []string
}

func (p *prompts) ServeHTTP(answer http.ResponseWriter, asked *http.Request) {
	body, _ := io.ReadAll(asked.Body)

	p.mu.Lock()
	p.kept = append(p.kept, string(body))
	p.mu.Unlock()

	answer.Header().Set("Content-Type", "text/event-stream")

	const chunk = `data: {"id": "x", "object": "chat.completion.chunk", "created": 1, "model": "model", "choices": [{"index": 0, "delta": %s, "finish_reason": %s}]}` + "\n\n"

	fmt.Fprintf(answer, chunk+chunk+"data: [DONE]\n\n", `{"role": "assistant", "content": "ok"}`, "null", "{}", `"stop"`)
}

// with are the prompts that hold a text.
func (p *prompts) with(text string) []string {
	p.mu.Lock()
	defer p.mu.Unlock()

	var found []string

	for _, each := range p.kept {
		if strings.Contains(each, text) {
			found = append(found, each)
		}
	}

	return found
}

// TestRealOpenClaw is a person's usual OpenClaw, with a skill of their own and no variable
// set. All of it is killed, as by a machine that goes away. The chat from before that and a
// new one are both told the charter, and the person's files are as they were.
func TestRealOpenClaw(t *testing.T) {
	bin := os.Getenv(realOpenClaw)
	if bin == "" {
		t.Skip(realOpenClaw + " names no folder with an openclaw program")
	}

	binary, err := builds[full]()
	if err != nil {
		t.Fatal(err)
	}

	model := &prompts{}

	server := httptest.NewServer(model)
	defer server.Close()

	here := newMachine(t, "OPENCLAW_STATE_DIR=", "OPENCLAW_CONFIG_PATH=", "OPENCLAW_PROFILE=")
	here.env = append(here.env, "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	port := freePort(t)
	settings := `{gateway: {mode: "local", port: ` + port + `, auth: {mode: "token", token: "x"}},
  models: {providers: {stub: {baseUrl: "` + server.URL + `/v1", apiKey: "x", api: "openai-completions",
    models: [{id: "model", name: "Stub", contextWindow: 200000, maxTokens: 4000}]}}},
  agents: {defaults: {model: {primary: "stub/model"}}}}`

	const skill = "---\nname: mine\ndescription: a skill of the person's own\n---\nBe kind.\n"

	own := map[string]string{"openclaw.json": settings, "skills/mine/SKILL.md": skill}
	for name, content := range own {
		path := filepath.Join(here.home, ".openclaw", name)

		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	for start, chats := range [][]string{{"kept"}, {"kept", "new"}} {
		stop := startOpenClaw(t, here, binary, port)

		for _, chat := range chats {
			message := fmt.Sprintf("hello-%s-%d", chat, start)

			ask := here.command(t, filepath.Join(bin, "openclaw"), "agent", "--agent", "main", "--session-id", chat, "--message", message, "--json")

			if said, err := ask.CombinedOutput(); err != nil {
				t.Fatalf("%s: %v: %s", message, err, said)
			}

			sent := model.with(message)
			if len(sent) == 0 {
				t.Fatalf("%s reached no model", message)
			}

			if !strings.Contains(unescaped(t, sent[0]), "Atlas never deploys.") {
				t.Errorf("%s was sent without the charter", message)
			}
		}

		// The gateway itself, not a second program that reads the person's own settings.
		skills := here.command(t, filepath.Join(bin, "openclaw"), "gateway", "call", "skills.status", "--json")
		if said, err := skills.Output(); err != nil || !strings.Contains(string(said), "a skill of the person's own") {
			t.Errorf("the gateway does not have the person's own skill: %v: %.300s", err, said)
		}

		// The first time nothing cleans up.
		if start == 0 {
			stop(syscall.SIGKILL)
		} else {
			stop(syscall.SIGTERM)
		}
	}

	for name, want := range own {
		if content, err := os.ReadFile(filepath.Join(here.home, ".openclaw", name)); err != nil || string(content) != want {
			t.Errorf("%s holds %q, %v", name, content, err)
		}
	}

	if _, err := os.Stat(filepath.Join(here.home, ".openclaw", "workspace", ".musher-agent")); !os.IsNotExist(err) {
		t.Errorf("the briefing is still there: %v", err)
	}
}

// TestRealOpenClawAfterItsSpecIsGone is a hosted agent whose owner's settings name the
// briefing. It is killed, its spec is taken away, and it starts again. A new chat is told
// nothing of the charter. OpenClaw 2026.12.24 saved it with the chat from before, which keeps
// it, so that is logged and not checked.
func TestRealOpenClawAfterItsSpecIsGone(t *testing.T) {
	bin := os.Getenv(realOpenClaw)
	if bin == "" {
		t.Skip(realOpenClaw + " names no folder with an openclaw program")
	}

	binary, err := builds[full]()
	if err != nil {
		t.Fatal(err)
	}

	model := &prompts{}

	server := httptest.NewServer(model)
	defer server.Close()

	here := newMachine(t, "OPENCLAW_STATE_DIR=", "OPENCLAW_CONFIG_PATH=", "OPENCLAW_PROFILE=")
	here.env = append(here.env, "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	port := freePort(t)
	settings := `{gateway: {mode: "local", port: ` + port + `, auth: {mode: "token", token: "x"}},
  models: {providers: {stub: {baseUrl: "` + server.URL + `/v1", apiKey: "x", api: "openai-completions",
    models: [{id: "model", name: "Stub", contextWindow: 200000, maxTokens: 4000}]}}},
  hooks: {internal: {enabled: true, entries: {"bootstrap-extra-files": {enabled: true, paths: [".musher-agent/AGENTS.md"]}}}},
  agents: {defaults: {model: {primary: "stub/model"}, contextInjection: "always", bootstrapMaxChars: 60000, bootstrapTotalMaxChars: 1000000}}}`

	state := filepath.Join(here.home, ".openclaw")
	if err := os.Mkdir(state, 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(state, "openclaw.json"), []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}

	// told says how often the prompt of a message has the charter.
	told := func(chat, message string) int {
		ask := here.command(t, filepath.Join(bin, "openclaw"), "agent", "--agent", "main", "--session-id", chat, "--message", message, "--json")
		if said, err := ask.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v: %s", message, err, said)
		}

		sent := model.with(message)
		if len(sent) == 0 {
			t.Fatalf("%s reached no model", message)
		}

		return strings.Count(unescaped(t, sent[0]), "Atlas never deploys.")
	}

	hosted := []string{"--allow-no-spec", "--keep-settings"}

	stop := startOpenClaw(t, here, binary, port, hosted...)
	if told("kept", "hello-with-a-spec") == 0 {
		t.Fatal("it was not told its charter, so this shows nothing")
	}

	stop(syscall.SIGKILL)

	if err := os.Truncate(filepath.Join(here.home, "atlas", "agent.yaml"), 0); err != nil {
		t.Fatal(err)
	}

	stop = startOpenClaw(t, here, binary, port, hosted...)

	if times := told("new", "hello-new"); times != 0 {
		t.Errorf("a new chat has the charter %d times", times)
	}

	t.Logf("the chat from before has the charter %d times", told("kept", "hello-again"))
	stop(syscall.SIGTERM)
}

// startOpenClaw starts the agent and waits until the gateway answers. The end it returns
// reaches the gateway too, which a signal to musher alone would not when it kills.
func startOpenClaw(t *testing.T, here *machine, binary, port string, more ...string) (stop func(syscall.Signal)) {
	t.Helper()

	var said output

	running := here.command(t, binary, append([]string{"agent", "run", "atlas/agent.yaml", "--harness", "openclaw", "--no-connect"}, more...)...)
	running.Stdout, running.Stderr = said.file(t), nil
	running.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	if err := running.Start(); err != nil {
		t.Fatal(err)
	}

	stop = func(sent syscall.Signal) {
		to := running.Process.Pid
		if sent == syscall.SIGKILL {
			to = -to
		}

		_ = syscall.Kill(to, sent)
		_ = running.Wait()
	}

	t.Cleanup(func() { _ = syscall.Kill(-running.Process.Pid, syscall.SIGKILL) })

	for limit := time.Now().Add(4 * time.Minute); !strings.Contains(said.read(t), "ready"); time.Sleep(time.Second) {
		if time.Now().After(limit) {
			t.Fatalf("the gateway on port %s was never ready: %s", port, said.read(t))
		}
	}

	// It says so somewhat before it takes messages.
	time.Sleep(15 * time.Second)

	return stop
}

func freePort(t *testing.T) string {
	t.Helper()

	var free net.ListenConfig

	listener, err := free.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	return strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)
}

// unescaped is a JSON text with its strings as they are.
func unescaped(t *testing.T, text string) string {
	t.Helper()

	var value any
	if err := json.Unmarshal([]byte(text), &value); err != nil {
		t.Fatal(err)
	}

	return fmt.Sprint(value)
}
