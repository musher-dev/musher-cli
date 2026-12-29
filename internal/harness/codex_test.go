package harness_test

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/env"
	"github.com/musher-dev/musher-cli/internal/harness"
)

const (
	codexHome    = "/home/person/.codex"
	codexProfile = "musher-1"
)

// profileAt is the file as this system writes its path.
var profileAt = filepath.Join(codexHome, codexProfile+".config.toml")

func planOnCodex(t *testing.T, arguments ...string) (*harness.Plan, error) {
	t.Helper()

	agent := load(t, "forge")
	agent.Model.Protocol, agent.Model.Preferred = "OPENAI_CHAT_COMPLETIONS", []string{"gpt-6-sol", "gpt-5.5"}

	return planOn(t, harness.Codex{}, agent, nil, &harness.Options{Home: codexHome, Arguments: arguments})
}

func TestCodexArguments(t *testing.T) {
	t.Parallel()

	begin := []string{"codex", "--profile", codexProfile, "--no-daemon"}
	model := []string{"--model", "gpt-6-sol"}

	for name, given := range map[string]struct {
		own []string
		// chosen says that the person's arguments choose the model.
		chosen bool
		// asked is what the check has of them.
		asked []string
	}{
		"none":                              {},
		"the person's own come last":        {own: []string{"exec", "--sandbox", "read-only", "a; b"}},
		"a prompt that reads like a flag":   {own: []string{"--", "--model", "resume", "-p"}},
		"the person's model":                {own: []string{"--model=gpt-5.5"}, chosen: true},
		"its short flag":                    {own: []string{"-m", "gpt-5.5"}, chosen: true},
		"its short flag, joined":            {own: []string{"exec", "-mgpt-5.5"}, chosen: true},
		"the person's model, as a setting":  {own: []string{"-c", "model=o3"}, chosen: true, asked: []string{"--config", "model=o3"}},
		"a model of this machine":           {own: []string{"--oss"}, chosen: true},
		"another setting":                   {own: []string{"-c", "model_reasoning_effort=low"}, asked: []string{"--config", "model_reasoning_effort=low"}},
		"settings in every way to write it": {own: []string{"-ca=1", "-c=b=2", "--config=c=3", "--enable", "goals", "--disable=apps", "--config"}, asked: []string{"--config", "a=1", "--config", "b=2", "--config", "c=3", "--enable", "goals", "--disable", "apps"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			made, err := planOnCodex(t, given.own...)
			if err != nil {
				t.Fatal(err)
			}

			want := slices.Clone(begin)
			if !given.chosen {
				want = append(want, model...)
			}

			if want = append(want, given.own...); !slices.Equal(made.Command, want) {
				t.Errorf("command = %q\nwant      %q", made.Command, want)
			}

			if want := slices.Concat(begin, given.asked, []string{"debug", "prompt-input"}); !slices.Equal(made.Check.Command, want) {
				t.Errorf("check = %q\nwant    %q", made.Check.Command, want)
			}

			if told := made.Briefing.Engine.Model != nil; told == given.chosen {
				t.Errorf("told of a model = %v, want %v", told, !given.chosen)
			}
		})
	}
}

// With any of these the agent could run without its charter, or out of this terminal, so
// it is not started. Codex 0.163.0 was seen to leave out the briefing with resume, fork,
// another profile, --ignore-user-config and other instructions.
func TestCodexRefusesToRunUntold(t *testing.T) {
	t.Parallel()

	for _, given := range [][]string{
		{"resume"},
		{"resume", "--last"},
		{"exec", "resume", "--last", "go on"},
		{"fork", "--last"},
		{"-p", "work"},
		{"-pwork"},
		{"exec", "--profile=work"},
		{"exec", "--ignore-user-config", "hello"},
		{"-c", "developer_instructions=x"},
		{"-cdeveloper_instructions=x"},
		{"exec", "--config=developer_instructions=x"},
		{"-C", "/elsewhere"},
		{"--cd=/elsewhere"},
		{"--worktree"},
		{"--remote", "ws://127.0.0.1:1"},
		{"agents"},
		{"app-server"},
		{"cloud"},
		{"exec-server"},
		{"queue"},
		{"remote-control"},
	} {
		if made, err := planOnCodex(t, given...); err == nil {
			t.Errorf("%q was taken: %q", given, made.Command)
		}
	}
}

func TestCodexIsNotStartedUnderOtherInstructions(t *testing.T) {
	t.Parallel()

	made, err := planOn(t, harness.Codex{}, load(t, "forge"), nil,
		&harness.Options{Home: codexHome, Overriding: []string{"/work/.codex/config.toml"}})
	if err == nil || !strings.Contains(err.Error(), "instead of its charter") {
		t.Errorf("got %+v, %v", made, err)
	}

	made, err = planOn(t, harness.Codex{}, load(t, "forge"), nil, &harness.Options{Home: codexHome, OwnInstructions: true})
	if err != nil || len(made.Warnings) != 1 || !strings.Contains(made.Warnings[0], "in your own config.toml is left out") {
		t.Errorf("got %+v, %v", made, err)
	}
}

func TestCodexModel(t *testing.T) {
	t.Parallel()

	const openAI = "OPENAI_CHAT_COMPLETIONS"

	for name, given := range map[string]struct {
		protocol, first string
		passed          bool
	}{
		"its own":          {openAI, "gpt-6-sol", true},
		"another protocol": {"ANTHROPIC_MESSAGES", "claude-opus-5-6", false},
		"a flag":           {openAI, "--dangerously-bypass-approvals-and-sandbox", false},
	} {
		agent := load(t, "forge")
		agent.Model.Protocol, agent.Model.Preferred = given.protocol, []string{given.first}

		made, err := planOn(t, harness.Codex{}, agent, nil, &harness.Options{Home: codexHome})
		if err != nil {
			t.Fatal(err)
		}

		if passed := slices.Contains(made.Command, given.first); passed != given.passed {
			t.Errorf("%s: passed on = %v, want %v: %q", name, passed, given.passed, made.Command)
		}
	}
}

// The profile is TOML. That Codex reads each of these back was tried with Codex 0.163.0.
func TestCodexProfileHoldsEveryCharacter(t *testing.T) {
	t.Parallel()

	agent := load(t, "newcomer")
	agent.Charter = "Say \"\"\"no\"\"\" to C:\\up\ttoday\u007f, é."

	made, err := planOn(t, harness.Codex{}, agent, nil, &harness.Options{Home: codexHome})
	if err != nil {
		t.Fatal(err)
	}

	content := made.Files[0].Content
	if !strings.HasPrefix(content, "developer_instructions = \"\"\"\n") || !strings.HasSuffix(content, "\"\"\"\n") {
		t.Errorf("the profile is no text of several lines: %q", content)
	}

	if want := `Say ""\"no""\" to C:\\up` + "\t" + `today\u007F, é.`; !strings.Contains(content, want) {
		t.Errorf("the profile lacks %s:\n%s", want, content)
	}

	if !strings.Contains(made.Check.Holds, agent.Charter) {
		t.Errorf("the check looks for %q", made.Check.Holds)
	}
}

func TestCodexHomeIsTheVariableOfEnv(t *testing.T) {
	t.Parallel()

	if got := (harness.Codex{}).Settings().HomeVariable; got != env.CodexHome {
		t.Errorf("variable = %q, want %q", got, env.CodexHome)
	}
}
