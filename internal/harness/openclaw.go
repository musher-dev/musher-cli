package harness

import (
	"encoding/json"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/musher-dev/musher-cli/internal/briefing"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// OpenClaw runs an agent on an OpenClaw gateway.
//
// The briefing is one more AGENTS.md in the agent's workspace, which OpenClaw's own hook
// bootstrap-extra-files adds to what every conversation is told. The hook is turned on in
// a file of settings of this run, which includes the person's own, so that theirs and the
// workspace's files stay as they are
// (https://docs.openclaw.ai/automation/hooks/bundled-hooks#bootstrap-extra-files).
type OpenClaw struct{}

// Name implements Harness.
func (OpenClaw) Name() string { return "openclaw" }

// Product implements Harness.
func (OpenClaw) Product() string { return "OpenClaw" }

// Program implements Harness.
func (OpenClaw) Program() string { return "openclaw" }

// Settings implements Harness. What could keep the briefing from the agent is in its
// Gateway.
func (OpenClaw) Settings() *Settings { return nil }

// Gateway is what OpenClaw says of how it is set up here.
type Gateway struct {
	// Settings is the person's own openclaw.json.
	Settings string
	// State is the folder where it keeps all else of the person's, such as their skills and
	// plugins. Without it, it would look for those beside the settings of the run.
	State string
	// IncludeRoots are the folders the person already lets settings be included from, as
	// the variable has them.
	IncludeRoots string
	// Agent is the ID of its one agent, and Workspace that agent's folder.
	Agent     string
	Workspace string
	// MaxChars is the most it tells an agent of one file.
	MaxChars int
}

const (
	// OpenClawSettings is the variable that names the file of settings.
	OpenClawSettings = "OPENCLAW_CONFIG_PATH"
	// OpenClawState is the variable that names the folder of all else.
	OpenClawState = "OPENCLAW_STATE_DIR"
	// OpenClawIncludeRoots names the folders that settings may be included from, beside
	// their own.
	OpenClawIncludeRoots = "OPENCLAW_INCLUDE_ROOTS"
	// openClawStays keeps an update from handing the gateway to a program of its own, which
	// would run on without this one, and without the briefing.
	openClawStays = "OPENCLAW_NO_RESPAWN"

	// openClawBriefing has the same name in every run. OpenClaw tells an older conversation
	// about a file again when its path is new.
	openClawBriefing = ".musher-agent/AGENTS.md"
	openClawHook     = "bootstrap-extra-files"

	// openClawRoom is what one file may have beyond its text.
	openClawRoom = 1000
	// openClawTotal is the most that all files may have together in a run. The briefing is
	// the last of them, and would be the first to be left out.
	openClawTotal = 1_000_000
)

// openClawConfig is the part of openclaw.json that a run has of its own.
type openClawConfig struct {
	Include string `json:"$include"`
	Agents  struct {
		Entries map[string]openClawAgent `json:"entries"`
	} `json:"agents"`
	Hooks struct {
		Internal struct {
			Enabled bool                     `json:"enabled"`
			Entries map[string]openClawFiles `json:"entries"`
		} `json:"internal"`
	} `json:"hooks"`
}

type openClawAgent struct {
	Workspace        string `json:"workspace"`
	ContextInjection string `json:"contextInjection"`
	MaxChars         int    `json:"bootstrapMaxChars"`
	TotalMaxChars    int    `json:"bootstrapTotalMaxChars"`
}

type openClawFiles struct {
	Enabled bool     `json:"enabled"`
	Paths   []string `json:"paths"`
}

// Plan implements Harness.
func (o OpenClaw) Plan(brief *briefing.Briefing, options *Options) (*Plan, error) {
	if err := openClawCanBeTold(options.Arguments); err != nil {
		return nil, err
	}

	started, text, err := startedOn(o, brief, options.Version, "")
	if err != nil {
		return nil, err
	}

	gateway := options.Gateway

	var own openClawConfig

	own.Include = gateway.Settings
	own.Agents.Entries = map[string]openClawAgent{gateway.Agent: {
		// Where the briefing is, whatever else changes the folder that is meant by default.
		Workspace:        gateway.Workspace,
		ContextInjection: "always",
		MaxChars:         max(gateway.MaxChars, len(text)+openClawRoom),
		TotalMaxChars:    openClawTotal,
	}}
	own.Hooks.Internal.Enabled = true
	own.Hooks.Internal.Entries = map[string]openClawFiles{openClawHook: {Enabled: true, Paths: []string{openClawBriefing}}}

	written, err := json.MarshalIndent(own, "", "  ")
	if err != nil {
		return nil, clierrors.Errorf("write the settings of a run: %w", err)
	}

	settings := File{Path: filepath.Join(options.Directory, "openclaw.json"), Mode: readOnly, Content: string(written) + "\n"}

	warned := warnings(brief)
	if options.OwnInstructions {
		warned = append(warned, "Files that your own settings add with the patterns or files of "+openClawHook+
			" are left out of this run. Name them in its paths instead")
	}

	return &Plan{
		Command: append([]string{o.Program(), "gateway"}, options.Arguments...),
		Environment: map[string]string{
			OpenClawSettings:     settings.Path,
			OpenClawState:        gateway.State,
			OpenClawIncludeRoots: strings.TrimSuffix(filepath.Dir(gateway.Settings)+string(filepath.ListSeparator)+gateway.IncludeRoots, string(filepath.ListSeparator)),
			openClawStays:        "1",
		},
		Files: []File{
			settings,
			{Path: filepath.Join(gateway.Workspace, filepath.FromSlash(openClawBriefing)), Mode: readOnly, Content: text, OwnFolder: true},
		},
		// It says nothing of a hook it does not have, or that other settings turned off.
		Check:    &Check{Command: []string{o.Program(), "config", "get", "hooks.internal.entries." + openClawHook, "--json"}, Holds: openClawBriefing},
		Warnings: warned,
		NoEffect: noEffect(o, options.Agent, brief, map[string]string{
			fieldPreferred:    "OpenClaw's own settings choose the model",
			fieldProtocol:     "OpenClaw's own settings choose the model",
			fieldCapabilities: "OpenClaw's own settings choose the model",
		}),
		Briefing: started,
	}, nil
}

// openClawElsewhere are the commands of `openclaw gateway` that do not run it in this
// terminal.
var openClawElsewhere = []string{
	"auth-token", "call", "diagnostics", "discover", "health", "install", "probe", "restart", "resume", "stability",
	"start", "status", "stop", "suspend", "uninstall", "usage-cost",
}

// openClawCanBeTold refuses what would keep the briefing from the agent.
func openClawCanBeTold(arguments []string) error {
	for _, elsewhere := range openClawElsewhere {
		if states(arguments, elsewhere) {
			return clierrors.UsageFailure("With "+elsewhere+" OpenClaw does not run the agent in this terminal, and musher could not stay beside it",
				"Leave out "+elsewhere)
		}
	}

	for _, other := range []string{"--dev", "--reset", "--profile", "--container"} {
		if states(arguments, other) {
			return clierrors.UsageFailure("With "+other+" OpenClaw uses other settings than those that hold the agent's briefing",
				"Leave out "+other+". Another profile can be chosen with OPENCLAW_PROFILE")
		}
	}

	return nil
}

// OpenClawSays makes a Gateway of what OpenClaw answered: its agents, its settings for them,
// or nothing where those state no limit, and its plugins.
func OpenClawSays(agents, limits, plugins []byte) (*Gateway, error) {
	var listed []struct {
		ID        string `json:"id"`
		Workspace string `json:"workspace"`
	}

	if err := json.Unmarshal(agents, &listed); err != nil {
		return nil, clierrors.Errorf("read the agents of OpenClaw: %w", err)
	}

	type most struct {
		MaxChars int `json:"bootstrapMaxChars"`
	}

	var set struct {
		Defaults most            `json:"defaults"`
		Entries  map[string]most `json:"entries"`
	}

	if len(limits) > 0 {
		if err := json.Unmarshal(limits, &set); err != nil {
			return nil, clierrors.Errorf("read the settings of OpenClaw's agents: %w", err)
		}
	}

	codex, err := runsCodex(plugins)
	if err != nil {
		return nil, err
	}

	switch {
	case len(listed) != 1:
		return nil, &clierrors.CLIError{
			Message: "OpenClaw has " + strconv.Itoa(len(listed)) + " agents here, and musher cannot know which of them is this one, so the agent was not started",
			Hint:    "Give this agent an OpenClaw of its own, with OPENCLAW_PROFILE or OPENCLAW_STATE_DIR",
			Code:    clierrors.ExitConfig,
		}
	case !filepath.IsAbs(listed[0].Workspace):
		return nil, clierrors.Errorf("OpenClaw did not say where its agent's workspace is")
	case codex:
		return nil, &clierrors.CLIError{
			Message: "OpenClaw's Codex plugin is on, and an agent that it runs would not be told its charter, so the agent was not started",
			Hint:    "Turn it off with 'openclaw plugins disable codex', or run the agent on Codex itself with --harness codex",
			Code:    clierrors.ExitConfig,
		}
	}

	found := &Gateway{Agent: listed[0].ID, Workspace: listed[0].Workspace, MaxChars: set.Entries[listed[0].ID].MaxChars}

	if found.MaxChars == 0 {
		found.MaxChars = set.Defaults.MaxChars
	}

	if found.MaxChars == 0 {
		// OpenClaw's own choice.
		const unset = 20000

		found.MaxChars = unset
	}

	return found, nil
}

// runsCodex reports whether OpenClaw's Codex plugin is on. Its settings do not say so: a
// plugin that is installed is on without a word of it in them.
func runsCodex(plugins []byte) (bool, error) {
	var listed struct {
		Plugins []struct {
			ID      string `json:"id"`
			Enabled bool   `json:"enabled"`
		} `json:"plugins"`
	}

	if err := json.Unmarshal(plugins, &listed); err != nil {
		return false, clierrors.Errorf("read the plugins of OpenClaw: %w", err)
	}

	// It always comes with some. None is an answer that has changed its shape.
	if len(listed.Plugins) == 0 {
		return false, clierrors.Errorf("OpenClaw listed no plugins")
	}

	for _, plugin := range listed.Plugins {
		if plugin.Enabled && plugin.ID == (Codex{}).Name() {
			return true, nil
		}
	}

	return false, nil
}
