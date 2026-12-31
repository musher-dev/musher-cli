//go:build !windows

package script_test

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// toldOpenClaw is an OpenClaw whose owner's settings name the briefing. Its gateway says
// what it finds there.
const toldOpenClaw = `#!/bin/sh
case "$*" in
"--version") echo "OpenClaw 2026.12.24 (f9a7b8a)" ;;
"agents list --json") printf '[{"id": "main", "workspace": "%s/workspace", "isDefault": true}]' "$OPENCLAW_STATE_DIR" ;;
"plugins list --json") echo '{"plugins": [{"id": "browser", "enabled": true}]}' ;;
"config get agents --json") echo '{"defaults": {"contextInjection": "always", "bootstrapMaxChars": 60000, "bootstrapTotalMaxChars": 1000000}}' ;;
"config get hooks --json") echo '{"internal": {"enabled": true, "entries": {"bootstrap-extra-files": {"enabled": true, "paths": [".musher-agent/AGENTS.md"]}}}}' ;;
gateway) cat "$OPENCLAW_STATE_DIR/workspace/.musher-agent/AGENTS.md" 2>&1; echo ready; while :; do sleep 0.05; done ;;
*) exit 2 ;;
esac
`

// TestACharterEndsWithItsSpec is a container that is killed, and starts again after its spec
// was taken away.
func TestACharterEndsWithItsSpec(t *testing.T) {
	t.Parallel()
	forEachEdition(t, func(t *testing.T, _, binary string) {
		t.Helper()

		here := newMachine(t)
		state := filepath.Join(here.home, ".openclaw")
		here.env = append(here.env, "OPENCLAW_STATE_DIR="+state, "OPENCLAW_CONFIG_PATH=")

		if err := os.MkdirAll(filepath.Join(state, "workspace"), 0o700); err != nil {
			t.Fatal(err)
		}

		for name, content := range map[string]string{filepath.Join(here.home, "bin", "openclaw"): toldOpenClaw, filepath.Join(state, "openclaw.json"): "{}"} {
			if err := os.WriteFile(name, []byte(content), 0o700); err != nil {
				t.Fatal(err)
			}
		}

		spec := filepath.Join(here.home, "atlas", "agent.yaml")

		start := func(ends syscall.Signal) (told, said string) {
			var stdout, stderr output

			running := here.command(t, binary, "agent", "run", spec, "--allow-no-spec", "--harness", "openclaw", "--keep-settings", "--no-connect")
			running.Stdout, running.Stderr = stdout.file(t), stderr.file(t)
			running.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

			if err := running.Start(); err != nil {
				t.Fatal(err)
			}

			eventually(t, "the gateway is ready", func() bool { return strings.Contains(stdout.read(t), "ready") })

			// All of it, as when a container goes.
			_ = syscall.Kill(-running.Process.Pid, ends)
			_ = running.Wait()

			return stdout.read(t), stderr.read(t)
		}

		if told, said := start(syscall.SIGKILL); !strings.Contains(told, "Atlas never deploys.") || !strings.Contains(said, ", told its charter") {
			t.Fatalf("told %q, said %q", told, said)
		}

		left := filepath.Join(state, "workspace", ".musher-agent", "AGENTS.md")
		if _, err := os.Stat(left); err != nil {
			t.Fatalf("a killed run cleaned up after itself, so this shows nothing: %v", err)
		}

		if err := os.Truncate(spec, 0); err != nil {
			t.Fatal(err)
		}

		told, said := start(syscall.SIGTERM)
		if strings.Contains(told, "Atlas") {
			t.Errorf("it was told the charter of a spec that is gone: %q", told)
		}

		for _, want := range []string{"No spec was given (" + spec + " is empty), so OpenClaw 2026.12.24 runs as it is, and new conversations are told no charter\n", "left its charter in ", "It was removed first"} {
			if !strings.Contains(said, want) {
				t.Errorf("it said %q, without %q", said, want)
			}
		}
	})
}
