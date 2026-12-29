package harness

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/musher-dev/musher-cli/internal/briefing"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// ClaudeCode runs an agent on Anthropic's Claude Code.
//
// The briefing goes in a file that --append-system-prompt-file names, so Claude Code's
// own instructions stay as they are. The person's sign-in, settings and configuration
// folder are left alone (https://code.claude.com/docs/en/cli-reference).
type ClaudeCode struct{}

// Name implements Harness.
func (ClaudeCode) Name() string { return "claude-code" }

// Product implements Harness.
func (ClaudeCode) Product() string { return "Claude Code" }

// Program implements Harness.
func (ClaudeCode) Program() string { return "claude" }

const (
	claudePromptFile = "--append-system-prompt-file"
	claudeModel      = "--model"
	claudeSnapshot   = "--system-prompt-snapshot"

	// claudeProtocol is the only one Claude Code speaks to a model.
	claudeProtocol = "ANTHROPIC_MESSAGES"
)

// Plan implements Harness.
func (c ClaudeCode) Plan(brief *briefing.Briefing, options *Options) (*Plan, error) {
	if err := claudeCanBeTold(options.Arguments); err != nil {
		return nil, err
	}

	model, own := claudeModelOf(options)
	started := *brief
	started.Engine = &briefing.Engine{Harness: &briefing.Product{Name: c.Product(), Version: options.Version}}

	if model != "" {
		started.Engine.Model = &briefing.Product{Name: model}
	}

	text, err := started.Text()
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what is wrong with the charter
	}

	prompt := File{Path: filepath.Join(options.Directory, "briefing.md"), Mode: readOnly, Content: text}
	command := []string{c.Program(), claudePromptFile, prompt.Path}

	if model != "" {
		command = append(command, claudeModel, model)
	}

	// Otherwise a conversation that is resumed goes on with the text it began with, and
	// one that began without the charter would go on without it.
	if resumesInClaude(options.Arguments) && !statesInClaude(options.Arguments, claudeSnapshot) {
		command = append(command, claudeSnapshot, "off")
	}

	return &Plan{
		Command:     append(command, options.Arguments...),
		Environment: map[string]string{},
		Files:       []File{prompt},
		Warnings:    warnings(brief),
		NoEffect:    noEffect(c, options.Agent, own),
		Briefing:    &started,
	}, nil
}

// claudeElsewhere are the arguments with which Claude Code leaves this terminal: the
// session goes on somewhere else after the program ends, without the file or musher.
var claudeElsewhere = []string{"--bg", "--background", "--cloud", "--remote", "--desktop", "--tmux"}

// claudeCanBeTold refuses arguments with which the agent could lack its briefing.
func claudeCanBeTold(arguments []string) error {
	if statesInClaude(arguments, claudePromptFile) {
		return clierrors.UsageFailure("Claude Code takes one "+claudePromptFile+", and musher gives it the agent's briefing with that",
			"Pass your own text with --append-system-prompt instead. Claude Code then uses both")
	}

	if resumesInClaude(arguments) && statesInClaude(arguments, claudeSnapshot) && valueInClaude(arguments, claudeSnapshot) != "off" {
		return clierrors.UsageFailure("With "+claudeSnapshot+" on, a conversation that is resumed keeps the text it began with, "+
			"and the agent might not be told its charter", "Leave out "+claudeSnapshot)
	}

	for _, elsewhere := range claudeElsewhere {
		if statesInClaude(arguments, elsewhere) {
			return clierrors.UsageFailure("With "+elsewhere+" the session leaves this terminal, and musher could not stay beside the agent",
				"Leave out "+elsewhere)
		}
	}

	return nil
}

// modelName is what a model's name may be made of. It comes from a document and becomes
// an argument, so one that could be read as a flag is not passed on.
var modelName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/@\[\]-]*$`)

// claudeModelOf is the model to start with, or "" for Claude Code's own choice, and why
// what the document says of its model has no effect.
func claudeModelOf(options *Options) (model string, unused map[string]string) {
	unused = map[string]string{fieldCapabilities: "Claude Code uses what its model can do"}
	asked := options.Agent.Model

	if asked.Protocol != claudeProtocol {
		unused[fieldProtocol] = "Claude Code speaks only " + claudeProtocol
	}

	switch {
	case len(asked.Preferred) == 0:
	case statesInClaude(options.Arguments, claudeModel):
		unused[fieldPreferred] = "Your own " + claudeModel + " names the model"
	case asked.Protocol != claudeProtocol:
		unused[fieldPreferred] = "Claude Code cannot reach a model that speaks " + asked.Protocol
	case !modelName.MatchString(asked.Preferred[0]):
		unused[fieldPreferred] = "The first model has a name that Claude Code could not take"
	default:
		model = asked.Preferred[0]
	}

	return model, unused
}

// ownArguments are those that Claude Code reads as flags or their values: what follows
// "--" is a prompt.
func ownArguments(arguments []string) []string {
	if end := slices.Index(arguments, "--"); end >= 0 {
		return arguments[:end]
	}

	return arguments
}

// statesInClaude reports whether the arguments hold a flag, as --flag or --flag=value. A
// value that reads like the flag counts too, which refuses more than it has to.
func statesInClaude(arguments []string, flag string) bool {
	return slices.ContainsFunc(ownArguments(arguments), func(argument string) bool {
		return argument == flag || strings.HasPrefix(argument, flag+"=")
	})
}

// valueInClaude is the last value the arguments give a flag, which is the one that counts.
func valueInClaude(arguments []string, flag string) string {
	last := ""

	for index, argument := range ownArguments(arguments) {
		if value, joined := strings.CutPrefix(argument, flag+"="); joined {
			last = value
		} else if argument == flag && index+1 < len(arguments) {
			last = arguments[index+1]
		}
	}

	return last
}

// resumesInClaude reports whether the arguments go on with an earlier conversation. Short
// flags can be written together, as in -cp.
func resumesInClaude(arguments []string) bool {
	for _, flag := range []string{"--continue", "--resume", "--from-pr", "--teleport"} {
		if statesInClaude(arguments, flag) {
			return true
		}
	}

	return slices.ContainsFunc(ownArguments(arguments), func(argument string) bool {
		return strings.HasPrefix(argument, "-") && !strings.HasPrefix(argument, "--") && strings.ContainsAny(argument, "cr")
	})
}
