package harness

import (
	"cmp"
	"encoding/json"
	"path/filepath"
	"slices"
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
	// MaxChars is the most it tells an agent of one file, and TotalMaxChars of all.
	MaxChars      int
	TotalMaxChars int

	// Kept says that it runs on the person's own settings, which have to name the briefing
	// themselves. The rest is only known then.
	Kept bool
	// Others is how many agents it has beside the default one, which is Agent.
	Others int
	// Off says why its settings tell the agent no briefing at all, or is "".
	Off string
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

// Untold implements Harness.
func (o OpenClaw) Untold(arguments []string) []string {
	return append([]string{o.Program(), "gateway"}, arguments...)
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
	briefed := File{
		Path: filepath.Join(gateway.Workspace, filepath.FromSlash(openClawBriefing)), Mode: readOnly, Content: text, OwnFolder: true,
	}
	without := noEffect(o, options.Agent, brief, map[string]string{
		fieldPreferred:    "OpenClaw's own settings choose the model",
		fieldProtocol:     "OpenClaw's own settings choose the model",
		fieldCapabilities: "OpenClaw's own settings choose the model",
	})

	if gateway.Kept {
		return &Plan{
			Command:     o.Untold(options.Arguments),
			Environment: map[string]string{openClawStays: "1"},
			Files:       []File{briefed},
			Warnings:    append(warnings(brief), gateway.notes(text)...),
			Untold:      gateway.leavesOut(text),
			TooLong:     gateway.Off == "" && gateway.leavesOut(text) != "",
			NoEffect:    without,
			Briefing:    started,
		}, nil
	}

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
		Command: o.Untold(options.Arguments),
		Environment: map[string]string{
			OpenClawSettings:     settings.Path,
			OpenClawState:        gateway.State,
			OpenClawIncludeRoots: strings.TrimSuffix(filepath.Dir(gateway.Settings)+string(filepath.ListSeparator)+gateway.IncludeRoots, string(filepath.ListSeparator)),
			openClawStays:        "1",
		},
		Files: []File{settings, briefed},
		// It says nothing of a hook it does not have, or that other settings turned off.
		Check:    &Check{Command: []string{o.Program(), "config", "get", "hooks.internal.entries." + openClawHook, "--json"}, Holds: openClawBriefing},
		Warnings: warned,
		NoEffect: without,
		Briefing: started,
	}, nil
}

// leavesOut says why the person's own settings keep the briefing from the agent, or answers
// "".
func (g *Gateway) leavesOut(text string) string {
	// As many files as OpenClaw reads from a workspace by itself, each as long as it may be.
	const others = 8

	switch {
	case g.Off != "":
		return g.Off
	case g.MaxChars < len(text) || g.TotalMaxChars < len(text)+others*g.MaxChars:
		return "its limits on the length of a file could cut the briefing"
	default:
		return ""
	}
}

// notes are for whoever reads what a run on the person's own settings says.
func (g *Gateway) notes(text string) []string {
	var notes []string

	if why := g.leavesOut(text); why != "" {
		notes = append(notes, "OpenClaw's own settings keep the charter from the agent: "+why+
			". It starts all the same, because of --keep-settings")
	}

	if g.Others > 0 {
		notes = append(notes, "OpenClaw has more agents here. Only "+g.Agent+", its default one, is this agent")
	}

	return notes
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

// OpenClawAnswers is what OpenClaw said, in JSON where it is that.
type OpenClawAnswers struct {
	// Agents lists them, and Plugins its plugins.
	Agents, Plugins []byte
	// Limits is what its settings say of agents, and Hooks what they say of hooks. Either is
	// empty where they say nothing.
	Limits, Hooks []byte
	// Kept says that the person's own settings are to be used as they are.
	Kept bool
}

// openClawLimits are the settings of an agent, or of all of them, that decide how much it
// is told of its files.
type openClawLimits struct {
	ContextInjection string `json:"contextInjection"`
	MaxChars         int    `json:"bootstrapMaxChars"`
	TotalMaxChars    int    `json:"bootstrapTotalMaxChars"`
}

type openClawListed struct {
	ID        string `json:"id"`
	Workspace string `json:"workspace"`
	IsDefault bool   `json:"isDefault"`
}

// OpenClawSays makes a Gateway of what OpenClaw answered.
func OpenClawSays(said *OpenClawAnswers) (*Gateway, error) {
	var listed []openClawListed

	if err := json.Unmarshal(said.Agents, &listed); err != nil {
		return nil, clierrors.Errorf("read the agents of OpenClaw: %w", err)
	}

	agent, err := openClawAgentOf(listed, said.Kept)
	if err != nil {
		return nil, err
	}

	if !filepath.IsAbs(agent.Workspace) {
		return nil, clierrors.Errorf("OpenClaw did not say where its agent's workspace is")
	}

	codex, err := runsCodex(said.Plugins)
	if err != nil {
		return nil, err
	}

	if codex && !said.Kept {
		return nil, &clierrors.CLIError{
			Message: "OpenClaw's Codex plugin is on, and an agent that it runs would not be told its charter, so the agent was not started",
			Hint:    "Turn it off with 'openclaw plugins disable codex', or run the agent on Codex itself with --harness codex",
			Code:    clierrors.ExitConfig,
		}
	}

	limits, err := openClawLimitsOf(said.Limits, agent.ID)
	if err != nil {
		return nil, err
	}

	found := &Gateway{
		Agent: agent.ID, Workspace: agent.Workspace,
		MaxChars: limits.MaxChars, TotalMaxChars: limits.TotalMaxChars,
		Kept: said.Kept, Others: len(listed) - 1,
	}

	if said.Kept {
		if found.Off, err = openClawOff(said, codex, limits); err != nil {
			return nil, err
		}
	}

	return found, nil
}

// openClawAgentOf is the agent that a run is about. Where the person's own settings are
// kept, the machine is one agent's, and that is OpenClaw's default one.
func openClawAgentOf(listed []openClawListed, kept bool) (openClawListed, error) {
	if len(listed) == 1 {
		return listed[0], nil
	}

	if kept {
		for _, each := range listed {
			if each.IsDefault {
				return each, nil
			}
		}
	}

	return openClawListed{}, &clierrors.CLIError{
		Message: "OpenClaw has " + strconv.Itoa(len(listed)) + " agents here, and musher cannot know which of them is this one, so the agent was not started",
		Hint:    "Give this agent an OpenClaw of its own, with OPENCLAW_PROFILE or OPENCLAW_STATE_DIR",
		Code:    clierrors.ExitConfig,
	}
}

// openClawLimitsOf are the limits that hold for an agent: its own, or those of all, or
// OpenClaw's.
func openClawLimitsOf(answer []byte, agent string) (openClawLimits, error) {
	const file, total = 20000, 60000

	var set struct {
		Defaults openClawLimits            `json:"defaults"`
		Entries  map[string]openClawLimits `json:"entries"`
	}

	if len(answer) > 0 {
		if err := json.Unmarshal(answer, &set); err != nil {
			return openClawLimits{}, clierrors.Errorf("read the settings of OpenClaw's agents: %w", err)
		}
	}

	own := set.Entries[agent]

	return openClawLimits{
		ContextInjection: cmp.Or(own.ContextInjection, set.Defaults.ContextInjection, "always"),
		MaxChars:         cmp.Or(own.MaxChars, set.Defaults.MaxChars, file),
		TotalMaxChars:    cmp.Or(own.TotalMaxChars, set.Defaults.TotalMaxChars, total),
	}, nil
}

// openClawOff says why the person's own settings tell the agent no briefing, or answers "".
func openClawOff(said *OpenClawAnswers, codex bool, limits openClawLimits) (string, error) {
	var hooks struct {
		Internal struct {
			Enabled bool                       `json:"enabled"`
			Entries map[string]json.RawMessage `json:"entries"`
		} `json:"internal"`
	}

	if len(said.Hooks) > 0 {
		if err := json.Unmarshal(said.Hooks, &hooks); err != nil {
			return "", clierrors.Errorf("read the hooks of OpenClaw: %w", err)
		}
	}

	var files openClawFiles

	// The other hooks have settings of other shapes.
	if entry := hooks.Internal.Entries[openClawHook]; len(entry) > 0 {
		if err := json.Unmarshal(entry, &files); err != nil {
			return "", clierrors.Errorf("read the hook %s of OpenClaw: %w", openClawHook, err)
		}
	}

	switch {
	case !hooks.Internal.Enabled || !files.Enabled:
		return "the hook " + openClawHook + " is not on", nil
	case !slices.Contains(files.Paths, openClawBriefing):
		return "the hook " + openClawHook + " does not name " + openClawBriefing, nil
	case limits.ContextInjection != "always":
		return "contextInjection is not always", nil
	case codex:
		return "its Codex plugin is on, which leaves the file out", nil
	default:
		return "", nil
	}
}

// OpenClawBriefings are where a run on OpenClaw may have left a briefing: in the workspace of
// any of the agents it lists. Its settings may still name that file.
func OpenClawBriefings(agents []byte) ([]string, error) {
	var listed []openClawListed

	if err := json.Unmarshal(agents, &listed); err != nil {
		return nil, clierrors.Errorf("read the agents of OpenClaw: %w", err)
	}

	places := make([]string, 0, len(listed))

	for _, agent := range listed {
		if !filepath.IsAbs(agent.Workspace) {
			return nil, clierrors.Errorf("OpenClaw did not say where its agent's workspace is")
		}

		places = append(places, filepath.Join(agent.Workspace, filepath.FromSlash(openClawBriefing)))
	}

	if len(places) == 0 {
		return nil, clierrors.Errorf("OpenClaw listed no agents")
	}

	return places, nil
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
