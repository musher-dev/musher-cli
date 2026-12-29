package harness_test

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/harness"
)

const promptFile = "--append-system-prompt-file"

// briefingAt is the file as this system writes its path.
var briefingAt = filepath.FromSlash(runDirectory + "/briefing.md")

func TestClaudeCodeArguments(t *testing.T) {
	t.Parallel()

	for name, given := range map[string]struct{ own, want []string }{
		"none": {nil, []string{"claude", promptFile, briefingAt, "--model", "claude-opus-5-6"}},
		"the person's own come last": {
			[]string{"--permission-mode", "plan", "a; b"},
			[]string{"claude", promptFile, briefingAt, "--model", "claude-opus-5-6", "--permission-mode", "plan", "a; b"},
		},
		"the person's model wins": {
			[]string{"--model=sonnet"}, []string{"claude", promptFile, briefingAt, "--model=sonnet"},
		},
		"a prompt that reads like a flag": {
			[]string{"--", "--model"},
			[]string{"claude", promptFile, briefingAt, "--model", "claude-opus-5-6", "--", "--model"},
		},
		"the person's own text beside the briefing": {
			[]string{"--append-system-prompt", "Be brief.", "--model", "opus"},
			[]string{"claude", promptFile, briefingAt, "--append-system-prompt", "Be brief.", "--model", "opus"},
		},
		"a conversation that goes on": {
			[]string{"--resume", "x", "--model", "opus"},
			[]string{"claude", promptFile, briefingAt, "--system-prompt-snapshot", "off", "--resume", "x", "--model", "opus"},
		},
		"short flags in one": {
			[]string{"-cp", "go on", "--model", "opus"},
			[]string{"claude", promptFile, briefingAt, "--system-prompt-snapshot", "off", "-cp", "go on", "--model", "opus"},
		},
		"the person's own snapshot": {
			[]string{"-c", "--system-prompt-snapshot=off", "--model", "opus"},
			[]string{"claude", promptFile, briefingAt, "-c", "--system-prompt-snapshot=off", "--model", "opus"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			made, err := plan(t, load(t, "forge"), nil, given.own...)
			if err != nil {
				t.Fatal(err)
			}

			if !slices.Equal(made.Command, given.want) {
				t.Errorf("command = %q\nwant      %q", made.Command, given.want)
			}
		})
	}
}

// With any of these the agent could run without its charter, so it is not started.
func TestClaudeCodeRefusesToRunUntold(t *testing.T) {
	t.Parallel()

	for _, given := range [][]string{
		{promptFile, "mine.md"},
		{promptFile + "=mine.md"},
		{"--bg"},
		{"--background", "fix it"},
		{"--cloud"},
		{"--remote"},
		{"--desktop"},
		{"--tmux=classic"},
		{"-r", "x", "--system-prompt-snapshot", "on"},
		{"--continue", "--system-prompt-snapshot=off", "--system-prompt-snapshot=on"},
		{"--continue", "--system-prompt-snapshot"},
	} {
		if made, err := plan(t, load(t, "forge"), nil, given...); err == nil {
			t.Errorf("%q was taken: %q", given, made.Command)
		}
	}
}

func TestClaudeCodeModel(t *testing.T) {
	t.Parallel()

	const anthropic = "ANTHROPIC_MESSAGES"

	for name, given := range map[string]struct {
		protocol string
		first    string
		passed   bool
	}{
		"its own":           {anthropic, "claude-opus-5-6", true},
		"on a cloud":        {anthropic, "us.anthropic.claude-opus-5-6-v1:0", true},
		"another protocol":  {"OPENAI_CHAT_COMPLETIONS", "gpt-5", false},
		"a flag":            {anthropic, "--dangerously-skip-permissions", false},
		"more than a name":  {anthropic, "opus --verbose", false},
		"a line of its own": {anthropic, "opus\n--verbose", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			agent := load(t, "forge")
			agent.Model.Protocol, agent.Model.Preferred = given.protocol, []string{given.first, "claude-other"}

			made, err := plan(t, agent, nil)
			if err != nil {
				t.Fatal(err)
			}

			if passed := slices.Contains(made.Command, given.first); passed != given.passed {
				t.Errorf("passed on = %v, want %v: %q", passed, given.passed, made.Command)
			}

			// The agent is told of a model only when it is known.
			if told := made.Briefing.Engine.Model != nil; told != given.passed {
				t.Errorf("told of a model = %v, want %v", told, given.passed)
			}

			listed := slices.ContainsFunc(made.NoEffect, func(field harness.Field) bool {
				return field.Name == "spec.parts.model.preferred"
			})
			if listed == given.passed {
				t.Errorf("listed as without effect = %v, want %v", listed, !given.passed)
			}
		})
	}
}

func TestClaudeCodeIsToldWhole(t *testing.T) {
	t.Parallel()

	desk := loadDesk(t)

	made, err := plan(t, load(t, "atlas"), desk)
	if err != nil {
		t.Fatal(err)
	}

	for _, part := range []string{"It never applies an infrastructure layer", desk.Charter} {
		if !strings.Contains(made.Files[0].Content, part) {
			t.Errorf("the briefing lacks %q", part)
		}
	}
}
