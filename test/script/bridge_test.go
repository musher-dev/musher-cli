package script_test

import (
	"bytes"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

const (
	chatKey         = "chat-key-hunter2"
	gatewayPassword = "gateway-hunter3"
)

// chatRelay is a relay that sends no command. It passes on each batch it is sent.
func chatRelay(t *testing.T, status int) (url, certificate string, batches <-chan string) {
	t.Helper()

	received := make(chan string, 100)
	allowed := func(w http.ResponseWriter, r *http.Request) bool {
		if r.Header.Get("Authorization") == "Bearer "+chatKey {
			return true
		}

		w.WriteHeader(http.StatusUnauthorized)

		return false
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /bridge/v1/commands", func(w http.ResponseWriter, r *http.Request) {
		if !allowed(w, r) {
			return
		}

		w.WriteHeader(status)

		if status == http.StatusOK {
			_, _ = io.WriteString(w, ": keepalive\n\n")
			_ = http.NewResponseController(w).Flush()

			<-r.Context().Done()
		}
	})
	mux.HandleFunc("POST /bridge/v1/events", func(w http.ResponseWriter, r *http.Request) {
		if !allowed(w, r) {
			return
		}

		batch, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}

		received <- string(batch)

		w.WriteHeader(http.StatusNoContent)
	})

	server := httptest.NewTLSServer(mux)
	t.Cleanup(server.Close)

	certificate = filepath.Join(t.TempDir(), "relay.pem")
	if err := os.WriteFile(certificate, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}

	return server.URL + "/bridge/v1", certificate, received
}

// TestChatBridge runs the real binary against a relay, with no harness beside it.
func TestChatBridge(t *testing.T) {
	t.Parallel()

	if runtime.GOOS != "linux" {
		t.Skip("agents are hosted on Linux")
	}

	forEachEdition(t, func(t *testing.T, _, binary string) {
		t.Helper()

		for _, harness := range []string{"hermes", "openclaw", "opencode"} {
			t.Run("stops when told to by "+harness, func(t *testing.T) { bridgeStops(t, binary, harness) })
		}

		t.Run("ends by itself", func(t *testing.T) { bridgeEnds(t, binary) })
	})
}

// bridgeCommand has a proxy that nothing answers, which the bridge must not ask.
func bridgeCommand(t *testing.T, binary, harness string, stderr io.Writer, variables ...string) *exec.Cmd {
	t.Helper()

	home := t.TempDir()

	bridge := exec.CommandContext(t.Context(), binary, "hosted-agent", "chat-bridge", "run", "--harness", harness)
	bridge.Stderr = stderr

	bridge.Env = append([]string{
		"HOME=" + home, "HERMES_HOME=" + home, "OPENCLAW_STATE_DIR=" + home, "OPENCLAW_GATEWAY_PASSWORD=" + gatewayPassword,
		"OPENCODE_PASSWORD=" + gatewayPassword,
		"HTTPS_PROXY=http://127.0.0.1:1", "HTTP_PROXY=http://127.0.0.1:1",
	}, variables...)

	return bridge
}

func bridgeStops(t *testing.T, binary, harness string) {
	t.Helper()

	url, certificate, batches := chatRelay(t, http.StatusOK)

	var stdout, stderr bytes.Buffer

	bridge := bridgeCommand(t, binary, harness, &stderr, "MUSHER_CHAT_RELAY_URL="+url, "MUSHER_CHAT_KEY="+chatKey, "SSL_CERT_FILE="+certificate)
	bridge.Stdout = &stdout

	if err := bridge.Start(); err != nil {
		t.Fatal(err)
	}

	select {
	case batch := <-batches:
		if !strings.Contains(batch, `"harness":"`+harness+`"`) || !strings.Contains(batch, `"type":"bridge.status"`) || !strings.Contains(batch, `"state":"harness-unavailable"`) {
			t.Errorf("sent %s", batch)
		}
	case <-time.After(30 * time.Second):
		t.Error("nothing was sent")
	}

	// The agent runs as this user too.
	if os.Geteuid() != 0 {
		if environ, err := os.ReadFile(fmt.Sprintf("/proc/%d/environ", bridge.Process.Pid)); !errors.Is(err, os.ErrPermission) {
			t.Errorf("the environment of the bridge could be read: %d bytes, %v", len(environ), err)
		}
	}

	stopped := time.Now()

	if err := bridge.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}

	if err := bridge.Wait(); err != nil {
		t.Errorf("told to stop: %v\n%s", err, &stderr)
	}

	if took := time.Since(stopped); took > 10*time.Second {
		t.Errorf("it took %s to stop", took)
	}

	if stdout.Len() > 0 || strings.Contains(stderr.String(), chatKey) || strings.Contains(stderr.String(), gatewayPassword) || !strings.Contains(stderr.String(), "Connected to Musher's relay") {
		t.Errorf("printed %q and %q", &stdout, &stderr)
	}
}

func bridgeEnds(t *testing.T, binary string) {
	t.Helper()

	url, certificate, _ := chatRelay(t, http.StatusGone)

	for name, test := range map[string]struct {
		harness   string
		variables []string
		exit      int
		says      string
	}{
		"nothing is set": {"openclaw", nil, 0, ""},
		"chat is off":    {"openclaw", []string{"MUSHER_CHAT_RELAY_URL=" + url, "MUSHER_CHAT_KEY=" + chatKey, "SSL_CERT_FILE=" + certificate}, 0, "Chat is off"},
		"no https":       {"hermes", []string{"MUSHER_CHAT_RELAY_URL=http://a.test/b", "MUSHER_CHAT_KEY=" + chatKey}, 4, "must use https"},
		"no password": {
			harness:   "openclaw",
			variables: []string{"MUSHER_CHAT_RELAY_URL=" + url, "MUSHER_CHAT_KEY=" + chatKey, "OPENCLAW_GATEWAY_PASSWORD="},
			exit:      4, says: "OPENCLAW_GATEWAY_PASSWORD is not set",
		},
		"no password of OpenCode": {
			harness:   "opencode",
			variables: []string{"MUSHER_CHAT_RELAY_URL=" + url, "MUSHER_CHAT_KEY=" + chatKey, "OPENCODE_PASSWORD="},
			exit:      4, says: "OPENCODE_PASSWORD is not set",
		},
	} {
		var stderr bytes.Buffer

		bridge := bridgeCommand(t, binary, test.harness, &stderr, test.variables...)

		var exit *exec.ExitError
		if err := bridge.Run(); err != nil && !errors.As(err, &exit) {
			t.Fatal(err)
		}

		if code := bridge.ProcessState.ExitCode(); code != test.exit {
			t.Errorf("%s: exit code %d, want %d", name, code, test.exit)
		}

		if said := stderr.String(); !strings.Contains(said, test.says) || (test.says == "") != (said == "") || strings.Contains(said, chatKey) {
			t.Errorf("%s: printed %q", name, said)
		}
	}
}
