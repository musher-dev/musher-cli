package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

const planSpec = `specVersion: v2
kind: AGENT
metadata: {slug: atlas}
spec:
  profile: {displayName: Atlas, title: Head of Platform}
  charter: |
    Atlas never deploys.
  parts:
    harness: {name: Claude Code}
    model: {protocol: ANTHROPIC_MESSAGES, preferred: [claude-opus-5-6]}
  access:
    - {system: github, resource: "example/*", actions: ["contents:write"], enforcedBy: ISSUER, approval: STANDING}
`

const planDesk = `specVersion: v2
kind: DESK
metadata: {slug: platform}
spec:
  name: Platform
  purpose: Keeps CI working.
  charter: {never: "Merge a change to CI."}
`

// inAgentsFolder makes a folder with an agent and a desk, and works in it.
func inAgentsFolder(t *testing.T) {
	t.Helper()

	folder := t.TempDir()

	for name, content := range map[string]string{"agents/atlas/agent.yaml": planSpec, "desks/platform/desk.yaml": planDesk} {
		path := filepath.Join(folder, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	t.Chdir(folder)
}

func TestAgentRunPrintsItsPlan(t *testing.T) {
	besideClaude(t)
	inAgentsFolder(t)

	stdout, stderr, err := runAgainst(t, nil,
		"agent", "run", "agents/atlas", "--desk", "desks/platform/desk.yaml", "--dry-run", "--", "-p", "it's $(x)")
	if err != nil {
		t.Fatal(err)
	}

	first, _, _ := strings.Cut(stdout, "\n")
	if want := "Atlas, Head of Platform from agents/atlas/agent.yaml would run on Claude Code 2.1.354, not connected to Musher"; first != want {
		t.Errorf("first line = %q, want %q", first, want)
	}

	for _, want := range []string{
		"It staffs the desk Platform, from desks/platform/desk.yaml", "--model claude-opus-5-6 -p 'it'\\''s $(x)'", "mode 0400",
		"  Atlas never deploys.", "  Merge a change to CI.", "the stricter one holds", "spec.access",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout lacks %q:\n%s", want, stdout)
		}
	}

	if !strings.Contains(stderr, "Nothing was started, written or sent") {
		t.Errorf("stderr = %q", stderr)
	}

	if _, err := os.Stat(os.Getenv("MUSHER_RUNTIME_DIR")); !os.IsNotExist(err) {
		t.Errorf("a dry run wrote in the runtime directory: %v", err)
	}
}

func TestAgentRunPrintsItsPlanAsJSON(t *testing.T) {
	besideClaude(t)
	inAgentsFolder(t)

	stdout, stderr, err := runAgainst(t, nil, "agent", "run", "agents/atlas", "--dry-run", "--json", "--", "--verbose")
	if err != nil || stderr != "" {
		t.Fatalf("%v, stderr %q", err, stderr)
	}

	var plan struct {
		File    string
		Desk    *string
		Harness struct{ Name, Product, Version string }
		Command []string
		Files   []struct{ Path, Mode, Content string }
		// Lists are never null.
		Environment map[string]string
		Warnings    []string
		NoEffect    []struct{ Field, Reason string }
		Briefing    struct {
			Agent struct{ Slug, Charter string }
		}
	}

	if err := json.Unmarshal([]byte(stdout), &plan); err != nil {
		t.Fatal(err)
	}

	if plan.File != "agents/atlas/agent.yaml" || plan.Desk != nil || plan.Harness.Name != "claude-code" || plan.Harness.Version != "2.1.354" {
		t.Errorf("plan = %+v", plan)
	}

	path := filepath.Join(os.Getenv("MUSHER_RUNTIME_DIR"), "agent", "runs", "dry-run", "briefing.md")
	if want := []string{"claude", "--append-system-prompt-file", path, "--model", "claude-opus-5-6", "--verbose"}; !slices.Equal(plan.Command, want) {
		t.Errorf("command = %q, want %q", plan.Command, want)
	}

	if len(plan.Files) != 1 || plan.Files[0].Path != path || plan.Files[0].Mode != "0400" || !strings.Contains(plan.Files[0].Content, "Atlas never deploys.") {
		t.Errorf("files = %+v", plan.Files)
	}

	if plan.Environment == nil || plan.Warnings == nil || len(plan.NoEffect) == 0 || plan.Briefing.Agent.Charter != "Atlas never deploys.\n" {
		t.Errorf("plan = %+v", plan)
	}
}

// Without the harness a person can still see what would happen.
func TestAgentRunPlansWithoutTheHarness(t *testing.T) {
	inAgentsFolder(t)
	t.Setenv("PATH", t.TempDir())

	stdout, stderr, err := runAgainst(t, nil, "agent", "run", "agents/atlas", "--dry-run")
	if err != nil || !strings.Contains(stdout, "would run on Claude Code, not connected") || !strings.Contains(stderr, "claude is not on the PATH") {
		t.Errorf("got %q, %q, %v", stdout, stderr, err)
	}
}

func TestAgentRunRefuses(t *testing.T) {
	besideClaude(t)
	inAgentsFolder(t)

	wrong := strings.Replace(planDesk, "never:", "nevr:", 1)
	if err := os.WriteFile("wrong.yaml", []byte(wrong), 0o600); err != nil {
		t.Fatal(err)
	}

	for name, given := range map[string]struct {
		args []string
		code int
		says string
	}{
		"a start as JSON":       {[]string{"agents/atlas", "--json"}, clierrors.ExitUsage, "--json is for the plan alone"},
		"two specs":             {[]string{"agents/atlas", "agents/atlas", "--dry-run"}, clierrors.ExitUsage, "at most one argument"},
		"no spec":               {[]string{"--dry-run"}, clierrors.ExitUsage, "no agent's spec here"},
		"no spec, own argument": {[]string{"--dry-run", "--", "agents/atlas"}, clierrors.ExitUsage, "no agent's spec here"},
		"a desk as the spec":    {[]string{"desks/platform/desk.yaml", "--dry-run"}, clierrors.ExitUsage, "desk.yaml"},
		"a spec as the desk": {
			[]string{"agents/atlas", "--desk", "agents/atlas/agent.yaml", "--dry-run"}, clierrors.ExitUsage, "is not a desk document",
		},
		"a limit it cannot read": {[]string{"agents/atlas", "--desk", "wrong.yaml", "--dry-run"}, clierrors.ExitInvalidSpec, "the agent was not started"},
		"an unknown harness":     {[]string{"agents/atlas", "--harness", "gemini", "--dry-run"}, clierrors.ExitUsage, "cannot run an agent on gemini"},
		"its own prompt file": {
			[]string{"agents/atlas", "--dry-run", "--", "--append-system-prompt-file", "x"}, clierrors.ExitUsage, "takes one --append-system-prompt-file",
		},
	} {
		t.Run(name, func(t *testing.T) {
			stdout, _, err := runAgainst(t, nil, append([]string{"agent", "run"}, given.args...)...)
			if !clierrors.ExitsWith(err, given.code) || !strings.Contains(err.Error(), given.says) || stdout != "" {
				t.Errorf("got %q, %v; want exit code %d and %q", stdout, err, given.code, given.says)
			}
		})
	}
}
