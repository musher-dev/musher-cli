package harness_test

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/briefing"
	"github.com/musher-dev/musher-cli/internal/computer"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/harness"
	"github.com/musher-dev/musher-cli/internal/project"
)

var updateGolden = flag.Bool("update-golden", false, "write the saved plans")

const runDirectory = "/run/musher/agent/runs/1"

func load(t *testing.T, slug string) *project.Agent {
	t.Helper()

	agent, report, err := project.LoadAgent(filepath.Join("testdata", "agents", slug, project.AgentFile))
	if err != nil || agent == nil {
		t.Fatalf("%s: %v, %+v", slug, err, report)
	}

	return agent
}

func loadDesk(t *testing.T) *project.Desk {
	t.Helper()

	desk, report, err := project.LoadDesk(filepath.Join("testdata", "desk.yaml"))
	if err != nil || desk == nil {
		t.Fatalf("%v, %+v", err, report)
	}

	return desk
}

func plan(t *testing.T, agent *project.Agent, desk *project.Desk, arguments ...string) (*harness.Plan, error) {
	t.Helper()

	return planOn(t, harness.ClaudeCode{}, agent, desk, &harness.Options{Arguments: arguments})
}

// planOn fills in what is the same for every test.
func planOn(
	t *testing.T, chosen harness.Harness, agent *project.Agent, desk *project.Desk, options *harness.Options,
) (*harness.Plan, error) {
	t.Helper()

	// The same machine on every machine that runs the test.
	machine := &computer.Computer{
		Isolation: computer.NoIsolation, OS: &computer.OperatingSystem{Family: "MACOS", Name: "macOS", Version: "26.1"},
		CPUArchitecture: "arm64", VCPUs: 10, MemoryMiB: 32768, DiskGiB: 460,
	}

	options.Agent, options.Directory, options.Version = agent, runDirectory, "2.1.358"

	return chosen.Plan(briefing.New(agent, desk, machine), options) //nolint:wrapcheck // the test looks at it
}

// saved writes a plan so that a person can review a change to it.
func saved(made *harness.Plan) string {
	var text strings.Builder

	fmt.Fprintf(&text, "COMMAND\n%s\n\nENVIRONMENT\n", strings.Join(made.Command, "\n"))

	for _, name := range slices.Sorted(maps.Keys(made.Environment)) {
		fmt.Fprintf(&text, "%s=%s\n", name, made.Environment[name])
	}

	if made.Check != nil {
		text.WriteString("\nCHECK\n" + strings.Join(made.Check.Command, "\n") + "\n")
	}

	fmt.Fprintf(&text, "\nWARNINGS\n%s\n\nNO EFFECT\n", strings.Join(made.Warnings, "\n"))

	for _, field := range made.NoEffect {
		fmt.Fprintf(&text, "%s: %s\n", field.Name, field.Reason)
	}

	for _, file := range made.Files {
		fmt.Fprintf(&text, "\nFILE %s %s\n%s", file.Mode, file.Path, file.Content)
	}

	// A saved plan is the same on Windows, where a path has other separators.
	paths := []string{briefingAt, filepath.ToSlash(briefingAt), profileAt, filepath.ToSlash(profileAt)}
	for _, file := range made.Files {
		paths = append(paths, file.Path, filepath.ToSlash(file.Path))
	}

	paths = append(paths, filepath.FromSlash("/home/person/.openclaw"), "/home/person/.openclaw")

	return strings.NewReplacer(paths...).Replace(text.String())
}

func TestSavedPlans(t *testing.T) {
	t.Parallel()

	for name, given := range map[string]struct {
		agent     string
		staffs    bool
		arguments []string
		codex     bool
		openclaw  bool
		hermes    bool
	}{
		"atlas":              {agent: "atlas"},
		"atlas-with-a-desk":  {agent: "atlas", staffs: true},
		"beacon":             {agent: "beacon"},
		"compass":            {agent: "compass"},
		"forge":              {agent: "forge"},
		"newcomer":           {agent: "newcomer"},
		"quill":              {agent: "quill"},
		"quill-in-one-reply": {agent: "quill", arguments: []string{"-p", "Say \"hello\"; $(whoami)", "--model", "haiku"}},

		"codex-atlas":              {agent: "atlas", codex: true},
		"codex-atlas-with-a-desk":  {agent: "atlas", staffs: true, codex: true},
		"codex-beacon":             {agent: "beacon", codex: true},
		"codex-compass":            {agent: "compass", codex: true},
		"codex-forge":              {agent: "forge", codex: true},
		"codex-newcomer":           {agent: "newcomer", codex: true},
		"codex-quill":              {agent: "quill", codex: true},
		"codex-quill-in-one-reply": {agent: "quill", codex: true, arguments: []string{"exec", "Say \"hello\"; $(whoami)", "--model", "gpt-5.5"}},

		"openclaw-atlas":             {agent: "atlas", openclaw: true},
		"openclaw-atlas-with-a-desk": {agent: "atlas", staffs: true, openclaw: true},
		"openclaw-newcomer":          {agent: "newcomer", openclaw: true},

		"hermes-atlas":               {agent: "atlas", hermes: true},
		"hermes-gateway-with-a-desk": {agent: "atlas", staffs: true, hermes: true, arguments: []string{"gateway", "run"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var desk *project.Desk
			if given.staffs {
				desk = loadDesk(t)
			}

			var chosen harness.Harness = harness.ClaudeCode{}
			if given.codex {
				chosen = harness.Codex{}
			}

			if given.openclaw {
				chosen = harness.OpenClaw{}
			}

			home := codexHome
			if given.hermes {
				chosen, home = harness.Hermes{}, hermesHome
			}

			made, err := planOn(t, chosen, load(t, given.agent), desk,
				&harness.Options{Home: home, Gateway: gateway(), Arguments: given.arguments})
			if err != nil {
				t.Fatal(err)
			}

			path := filepath.Join("testdata", "plans", name+".txt")
			got := saved(made)

			if *updateGolden {
				if err = os.WriteFile(path, []byte(got), 0o600); err != nil {
					t.Fatal(err)
				}
			}

			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}

			if got != string(want) {
				t.Errorf("got:\n%s\nwant:\n%s\nRun the test with -update-golden if the new plan is right", got, want)
			}
		})
	}
}

func TestChoose(t *testing.T) {
	t.Parallel()

	for _, given := range []struct{ asked, stated, want string }{
		{"", "Claude Code", "claude-code"},
		{"", "claude code", "claude-code"},
		{"", "CLAUDE-CODE", "claude-code"},
		{"claude", "Codex", "claude-code"},
		{"", "Codex", "codex"},
		{"codex", "Claude Code", "codex"},
		{"", "OpenClaw", "openclaw"},
		{"open-claw", "Codex", "openclaw"},
		{"", "Hermes", "hermes"},
		{"claude-code", "", "claude-code"},
		{"", "", ""},
		{"", "Gemini CLI", ""},
		{"gemini", "Claude Code", ""},
		{"", "Claude Codex", ""},
		{"-", "", ""},
	} {
		chosen, err := harness.Choose(given.asked, given.stated)

		if given.want != "" {
			if err != nil || chosen.Name() != given.want {
				t.Errorf("Choose(%q, %q) = %v, %v; want %s", given.asked, given.stated, chosen, err, given.want)
			}

			continue
		}

		var refusal *clierrors.CLIError
		if !errors.As(err, &refusal) || refusal.Code != clierrors.ExitUsage || !strings.Contains(refusal.Hint, "claude-code, codex, openclaw, hermes") {
			t.Errorf("Choose(%q, %q) = %v; want a refusal that lists what there is", given.asked, given.stated, err)
		}
	}
}

func TestModeIsAsChmodTakesIt(t *testing.T) {
	t.Parallel()

	raw, err := json.Marshal(harness.File{Path: "/x", Mode: 0o640, Content: "y"})
	if err != nil {
		t.Fatal(err)
	}

	if want := `{"path":"/x","mode":"0640","content":"y"}`; string(raw) != want {
		t.Errorf("file = %s, want %s", raw, want)
	}
}

// A plan is made of what it was given, so making it twice makes the same, and leaves
// the briefing as it was.
func TestPlanChangesNothingItIsGiven(t *testing.T) {
	t.Parallel()

	agent := load(t, "forge")
	brief := briefing.New(agent, nil, nil)
	arguments := make([]string, 1, 8)
	arguments[0] = "--verbose"
	options := &harness.Options{Agent: agent, Directory: runDirectory, Arguments: arguments}

	first, err := harness.ClaudeCode{}.Plan(brief, options)
	if err != nil {
		t.Fatal(err)
	}

	if brief.Engine != nil || first.Briefing.Engine.Model.Name != "claude-opus-5-6" {
		t.Errorf("the briefing given has the engine %+v, the plan's %+v", brief.Engine, first.Briefing.Engine)
	}

	second, err := harness.ClaudeCode{}.Plan(brief, options)
	if err != nil {
		t.Fatal(err)
	}

	if saved(first) != saved(second) || !slices.Equal(options.Arguments, []string{"--verbose"}) {
		t.Error("the second plan differs from the first")
	}
}
