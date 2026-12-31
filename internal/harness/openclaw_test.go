package harness_test

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/env"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/harness"
)

func gateway() *harness.Gateway {
	return &harness.Gateway{
		Settings: "/home/person/.openclaw/openclaw.json", State: "/home/person/.openclaw", Agent: "main", Workspace: "/home/person/.openclaw/workspace", MaxChars: 20000,
	}
}

func planOnOpenClaw(t *testing.T, options *harness.Options) (*harness.Plan, error) {
	t.Helper()

	if options.Gateway == nil {
		options.Gateway = gateway()
	}

	return planOn(t, harness.OpenClaw{}, load(t, "forge"), nil, options)
}

// With any of these the gateway would not be this terminal's, or would read other settings
// than those of the run.
func TestOpenClawRefusesToRunUntold(t *testing.T) {
	t.Parallel()

	for _, given := range [][]string{
		{"install"},
		{"start"},
		{"restart"},
		{"stop"},
		{"status", "--deep"},
		{"--dev"},
		{"--dev", "--reset"},
		{"run", "--profile", "work"},
		{"--profile=work"},
		{"--container", "x"},
	} {
		if made, err := planOnOpenClaw(t, &harness.Options{Arguments: given}); err == nil {
			t.Errorf("%q was taken: %q", given, made.Command)
		}
	}

	made, err := planOnOpenClaw(t, &harness.Options{Arguments: []string{"run", "--port", "19001"}})
	if err != nil {
		t.Fatal(err)
	}

	if want := []string{"openclaw", "gateway", "run", "--port", "19001"}; !slices.Equal(made.Command, want) {
		t.Errorf("command = %q, want %q", made.Command, want)
	}
}

// OpenClaw cuts a file that is longer than its limit, and says so to nobody but the agent.
func TestOpenClawIsToldAllOfALongCharter(t *testing.T) {
	t.Parallel()

	for name, given := range map[string]struct{ limit, charter, least int }{
		"the usual limit":          {20000, 100, 20000},
		"a charter longer than it": {20000, 40000, 40000},
		"a limit of the person's":  {400, 1000, 1000},
		"a high one is kept":       {90000, 100, 90000},
	} {
		agent := load(t, "forge")
		agent.Charter = strings.Repeat("é", given.charter)

		own := gateway()
		own.MaxChars = given.limit

		made, err := planOn(t, harness.OpenClaw{}, agent, nil, &harness.Options{Gateway: own})
		if err != nil {
			t.Fatal(err)
		}

		var settings struct {
			Agents struct {
				Entries map[string]struct {
					ContextInjection                          string
					BootstrapMaxChars, BootstrapTotalMaxChars int
				}
			}
		}

		if err = json.Unmarshal([]byte(made.Files[0].Content), &settings); err != nil {
			t.Fatal(err)
		}

		entry := settings.Agents.Entries["main"]
		if entry.BootstrapMaxChars < given.least || entry.BootstrapTotalMaxChars < 10*given.least || entry.ContextInjection != "always" {
			t.Errorf("%s: got %+v", name, entry)
		}
	}
}

func TestOpenClawKeepsWhatThePersonIncludes(t *testing.T) {
	t.Parallel()

	own := gateway()
	own.IncludeRoots = "/etc/openclaw"

	made, err := planOnOpenClaw(t, &harness.Options{Gateway: own, OwnInstructions: true})
	if err != nil {
		t.Fatal(err)
	}

	want := filepath.FromSlash("/home/person/.openclaw") + string(filepath.ListSeparator) + "/etc/openclaw"
	if got := made.Environment[env.OpenClawIncludeRoots]; got != want {
		t.Errorf("roots = %q, want %q", got, want)
	}

	if len(made.Warnings) != 1 || !strings.Contains(made.Warnings[0], "are left out of this run") {
		t.Errorf("warnings = %q", made.Warnings)
	}

	if harness.OpenClawSettings != env.OpenClawConfigPath || harness.OpenClawIncludeRoots != env.OpenClawIncludeRoots ||
		harness.OpenClawState != env.OpenClawStateDir {
		t.Error("the variables are not those of env")
	}
}

func TestOpenClawSays(t *testing.T) {
	t.Parallel()

	// An absolute path of this system, as JSON writes it.
	home := t.TempDir()
	plugins := func(codex string) string {
		return `{"plugins": [{"id": "browser", "enabled": true}` + codex + `]}`
	}

	quoted, err := json.Marshal(home)
	if err != nil {
		t.Fatal(err)
	}

	one := `[{"id": "main", "workspace": ` + string(quoted) + `, "isDefault": true}]`

	for name, given := range map[string]struct {
		agents, limits, plugins string
		want                    int
		refused                 string
	}{
		"no limit stated":          {agents: one, want: 20000},
		"none in the settings":     {agents: one, limits: `{"entries": {"main": {}}, "defaults": {}}`, want: 20000},
		"one for all agents":       {agents: one, limits: `{"entries": {"main": {}}, "defaults": {"bootstrapMaxChars": 500}}`, want: 500},
		"one for this agent":       {agents: one, limits: `{"entries": {"main": {"bootstrapMaxChars": 400}}, "defaults": {"bootstrapMaxChars": 500}}`, want: 400},
		"two agents":               {agents: `[{"id": "main"}, {"id": "second"}]`, refused: "has 2 agents"},
		"no agent":                 {agents: `[]`, refused: "has 0 agents"},
		"Codex would leave it out": {agents: one, plugins: plugins(`, {"id": "codex", "enabled": true}`), refused: "would not be told its charter"},
		"Codex is off":             {agents: one, plugins: plugins(`, {"id": "codex", "enabled": false}`), want: 20000},
		"it lists no plugins":      {agents: one, plugins: `{}`, refused: "listed no plugins"},
		"plugins that are no JSON": {agents: one, plugins: "x", refused: "read the plugins"},
		"no workspace":             {agents: `[{"id": "main"}]`, refused: "did not say"},
		"no JSON":                  {agents: `OpenClaw`, refused: "read the agents"},
		"limits that are no JSON":  {agents: one, limits: `x`, refused: "read the settings"},
	} {
		if given.plugins == "" {
			given.plugins = plugins("")
		}

		found, err := harness.OpenClawSays([]byte(given.agents), []byte(given.limits), []byte(given.plugins))

		if given.refused != "" {
			if err == nil || !strings.Contains(err.Error(), given.refused) {
				t.Errorf("%s: got %+v, %v", name, found, err)
			}

			continue
		}

		if err != nil || found.MaxChars != given.want || found.Workspace != home || found.Agent != "main" {
			t.Errorf("%s: got %+v, %v", name, found, err)
		}
	}

	if _, err := harness.OpenClawSays([]byte(one), nil, []byte(plugins(`, {"id": "codex", "enabled": true}`))); !clierrors.ExitsWith(err, clierrors.ExitConfig) {
		t.Errorf("got %v", err)
	}
}
