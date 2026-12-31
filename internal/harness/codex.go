package harness

import (
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/musher-dev/musher-cli/internal/briefing"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// Codex runs an agent on OpenAI's Codex CLI.
//
// The briefing goes in a profile: a file of settings beside config.toml that -p lays over
// it for one run, so the person's sign-in and config.toml stay as they are. Codex adds it
// to its own instructions (https://learn.chatgpt.com/docs/config-file/config-advanced).
// Codex ignores a profile that is not there and says nothing, so it is asked what it
// would tell the agent before the agent starts.
type Codex struct{}

// Name implements Harness.
func (Codex) Name() string { return "codex" }

// Product implements Harness.
func (Codex) Product() string { return "Codex" }

// Program implements Harness.
func (Codex) Program() string { return "codex" }

// Settings implements Harness.
func (Codex) Settings() *Settings {
	return &Settings{HomeVariable: "CODEX_HOME", Folder: ".codex", File: "config.toml", Instructions: codexInstructions}
}

const (
	codexInstructions = "developer_instructions"
	codexConfig       = "--config"
	codexModel        = "--model"
	codexProfile      = "--profile"

	// codexProtocol is what a spec says of an OpenAI model. Codex speaks OpenAI's
	// Responses API, which the specification has no word for.
	codexProtocol = "OPENAI_CHAT_COMPLETIONS"
)

// Untold implements Harness.
func (c Codex) Untold(arguments []string) []string {
	return append([]string{c.Program()}, arguments...)
}

// Plan implements Harness.
func (c Codex) Plan(brief *briefing.Briefing, options *Options) (*Plan, error) {
	if err := codexCanBeTold(options); err != nil {
		return nil, err
	}

	model, own := codexModelOf(options)

	started, text, err := startedOn(c, brief, options.Version, model)
	if err != nil {
		return nil, err
	}

	name := "musher-" + filepath.Base(options.Directory)
	profile := File{
		Path:    filepath.Join(options.Home, name+".config.toml"),
		Mode:    readOnly,
		Content: codexInstructions + " = " + tomlText(text),
	}

	// The session is kept in this terminal: Codex can also leave it to a server of its own
	// that runs on.
	begin := []string{c.Program(), codexProfile, name, "--no-daemon"}
	command := slices.Clone(begin)

	if model != "" {
		command = append(command, codexModel, model)
	}

	warned := warnings(brief)
	if options.OwnInstructions {
		warned = append(warned, "Codex takes one "+codexInstructions+", so the one in your own config.toml is left out of this run")
	}

	return &Plan{
		Command:     append(command, options.Arguments...),
		Environment: map[string]string{},
		Files:       []File{profile},
		Check:       &Check{Command: slices.Concat(begin, codexSettingsIn(options.Arguments), []string{"debug", "prompt-input"}), Holds: text},
		Warnings:    warned,
		NoEffect:    noEffect(c, options.Agent, brief, own),
		Briefing:    started,
	}, nil
}

// codexKeeps are the commands that go on with an earlier conversation.
var codexKeeps = []string{"resume", "fork"}

// codexElsewhere are the arguments with which the session is not this terminal's.
var codexElsewhere = []string{"agents", "app-server", "cloud", "exec-server", "queue", "remote-control", "--remote"}

// codexCanBeTold refuses what would keep the briefing from the agent.
func codexCanBeTold(options *Options) error {
	if len(options.Overriding) > 0 {
		return &clierrors.CLIError{
			Message: "Codex would tell the agent the " + codexInstructions + " of this folder instead of its charter, so the agent was not started",
			Hint:    "Take " + codexInstructions + " out, and put that text in an AGENTS.md: " + strings.Join(options.Overriding, ", "),
			Code:    clierrors.ExitConfig,
		}
	}

	arguments := options.Arguments

	for _, kept := range codexKeeps {
		if states(arguments, kept) {
			return clierrors.UsageFailure("With "+kept+" Codex goes on with the instructions the conversation began with, "+
				"and the agent might not be told its charter", "Leave out "+kept+", and begin a new conversation")
		}
	}

	for _, elsewhere := range codexElsewhere {
		if states(arguments, elsewhere) {
			return clierrors.UsageFailure("With "+elsewhere+" the session is not in this terminal, and musher could not stay beside the agent",
				"Leave out "+elsewhere)
		}
	}

	for _, refused := range []struct{ long, short, why, hint string }{
		{codexProfile, "-p", "Codex takes one profile, and musher gives it the agent's briefing with that", "Put your own settings in config.toml, or pass them with -c"},
		{"--ignore-user-config", "", "With --ignore-user-config Codex leaves out the profile that holds the agent's briefing", "Leave out --ignore-user-config"},
		{"--cd", "-C", "In another folder Codex could read settings that replace the agent's briefing", "Start musher in that folder, without --cd"},
		{"--worktree", "", "In another folder Codex could read settings that replace the agent's briefing", "Make the worktree first, and start musher in it"},
	} {
		if states(arguments, refused.long) || (refused.short != "" && startsAny(arguments, refused.short)) {
			return clierrors.UsageFailure(refused.why, refused.hint)
		}
	}

	if startsAny(codexSettingsIn(arguments), codexInstructions) {
		return clierrors.UsageFailure("Codex takes one "+codexInstructions+", and musher gives it the agent's briefing with that",
			"Put your own text in an AGENTS.md, or in the first prompt")
	}

	return nil
}

// codexModelOf is the model to start with, or "" for Codex's own choice, and why what the
// document says of its model has no effect.
func codexModelOf(options *Options) (model string, unused map[string]string) {
	unused = map[string]string{
		fieldCapabilities: "Codex uses what its model can do",
		fieldProtocol:     "Codex speaks only OpenAI's Responses API",
	}
	asked, arguments := options.Agent.Model, options.Arguments

	switch {
	case len(asked.Preferred) == 0:
	case states(arguments, codexModel), startsAny(arguments, "-m"), startsAny(codexSettingsIn(arguments), "model="),
		states(arguments, "--oss"):
		unused[fieldPreferred] = "Your own arguments choose the model"
	case asked.Protocol != codexProtocol:
		unused[fieldPreferred] = "Codex cannot reach a model that speaks " + asked.Protocol
	case !modelName.MatchString(asked.Preferred[0]):
		unused[fieldPreferred] = "The first model has a name that Codex could not take"
	default:
		model = asked.Preferred[0]
	}

	return model, unused
}

// startsAny reports whether an argument begins with one of some texts. A short flag can
// have its value joined to it, as in -pwork.
func startsAny(arguments []string, beginnings ...string) bool {
	return slices.ContainsFunc(ownArguments(arguments), func(argument string) bool {
		return slices.ContainsFunc(beginnings, func(beginning string) bool { return strings.HasPrefix(argument, beginning) })
	})
}

// codexSettingsIn are the arguments that change settings, each value apart from its flag.
// They also decide what Codex tells the agent.
func codexSettingsIn(arguments []string) []string {
	var found []string

	own := ownArguments(arguments)
	for index, argument := range own {
		for flag, short := range map[string]string{codexConfig: "-c", "--enable": "", "--disable": ""} {
			value, joined := strings.CutPrefix(argument, flag+"=")

			switch {
			case joined:
				found = append(found, flag, value)
			case argument == flag || (short != "" && argument == short):
				if index+1 < len(own) {
					found = append(found, flag, own[index+1])
				}
			case short != "" && strings.HasPrefix(argument, short):
				found = append(found, flag, strings.TrimPrefix(argument[len(short):], "="))
			}
		}
	}

	return found
}

// tomlText is a text as TOML writes one of several lines, so that a person can read it in
// the plan.
func tomlText(text string) string {
	const hexadecimal = "0123456789ABCDEF"

	var written strings.Builder

	written.WriteString("\"\"\"\n")

	for _, char := range strings.NewReplacer(`\`, `\\`, `"""`, `""\"`).Replace(text) {
		if unicode.IsControl(char) && char != '\n' && char != '\t' {
			// No control character has more than two digits.
			written.WriteString(`\u00`)
			written.WriteByte(hexadecimal[char>>4])
			written.WriteByte(hexadecimal[char&15])
		} else {
			written.WriteRune(char)
		}
	}

	written.WriteString("\"\"\"\n")

	return written.String()
}
