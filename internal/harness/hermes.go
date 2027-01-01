package harness

import (
	"path/filepath"
	"strings"

	"github.com/musher-dev/musher-cli/internal/briefing"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// Hermes runs an agent on Nous Research's Hermes Agent.
//
// The briefing goes in a variable that Hermes adds to what it tells a model, after the
// person's own SOUL.md. Its HTTP API leaves the variable out: there each request carries
// its own instructions. So a gateway has the briefing in a file too, and the chat bridge
// sends that with every message.
//
// A conversation goes on with what it was first told, and Hermes does not say what that was.
type Hermes struct{}

// Name implements Harness.
func (Hermes) Name() string { return "hermes" }

// Product implements Harness.
func (Hermes) Product() string { return "Hermes" }

// Program implements Harness.
func (Hermes) Program() string { return "hermes" }

// Settings implements Harness. The variable counts for more than any setting.
func (Hermes) Settings() *Settings { return nil }

const (
	// HermesPrompt is the variable that Hermes adds to what it tells a model.
	HermesPrompt = "HERMES_EPHEMERAL_SYSTEM_PROMPT"

	hermesGateway = "gateway"
	hermesRun     = "run"
)

// HermesBriefing is the file, in Hermes's own folder, that has the briefing of a gateway
// while it runs.
func HermesBriefing(home string) string {
	return filepath.Join(home, ".musher-agent", "briefing.md")
}

// Untold implements Harness.
func (h Hermes) Untold(arguments []string) []string {
	return append([]string{h.Program()}, arguments...)
}

// Plan implements Harness.
func (h Hermes) Plan(brief *briefing.Briefing, options *Options) (*Plan, error) {
	isGateway := states(options.Arguments, hermesGateway)

	if len(options.Overriding) > 0 {
		return nil, &clierrors.CLIError{
			Message: "Hermes would take " + HermesPrompt + " from " + strings.Join(options.Overriding, " and ") +
				" and not tell the agent its charter",
			Hint: "Take " + HermesPrompt + " out of there, also where a comment names it. What it says can go in SOUL.md, which the agent is told too",
			Code: clierrors.ExitConfig,
		}
	}

	if err := hermesCanBeTold(options.Arguments, isGateway); err != nil {
		return nil, err
	}

	started, text, err := startedOn(h, brief, options.Version, "")
	if err != nil {
		return nil, err
	}

	// A person's settings can choose its other interface, which leaves the variable out.
	command := append([]string{h.Program(), "--cli"}, options.Arguments...)
	files := []File{}

	if isGateway {
		// In its own image, or when it is asked to restart, a gateway would go on as a
		// program that is not this one's, and without the variable.
		command = append(h.Untold(options.Arguments), "--no-supervise", "--external-supervisor")
		files = append(files, File{Path: HermesBriefing(options.Home), Mode: readOnly, Content: text, OwnFolder: true})
	}

	const chosen = "Hermes's own settings choose the model"

	return &Plan{
		Command:     command,
		Environment: map[string]string{HermesPrompt: text},
		Files:       files,
		Warnings:    warnings(brief),
		NoEffect: noEffect(h, options.Agent, brief, map[string]string{
			fieldPreferred: chosen, fieldProtocol: chosen, fieldCapabilities: chosen,
		}),
		Briefing: started,
	}, nil
}

// hermesCanBeTold refuses what would keep the briefing from the agent.
func hermesCanBeTold(arguments []string, isGateway bool) error {
	for _, kept := range []struct{ long, short string }{{"--resume", "-r"}, {"--continue", "-c"}} {
		if states(arguments, kept.long) || startsAny(arguments, kept.short) {
			return clierrors.UsageFailure("With "+kept.long+" Hermes goes on with what the conversation was first told, "+
				"and the agent might not be told its charter", "Leave out "+kept.long+", and begin a new conversation")
		}
	}

	for _, other := range []string{"--tui", "--native", "--tui-native"} {
		if states(arguments, other) {
			return clierrors.UsageFailure("With "+other+" Hermes might not tell the agent its charter", "Leave out "+other)
		}
	}

	if states(arguments, "--profile") || startsAny(arguments, "-p") {
		return clierrors.UsageFailure("With --profile Hermes uses another folder than the one that musher looked into and gives the briefing",
			"Name the folder of that profile in HERMES_HOME instead")
	}

	if isGateway && (len(arguments) < 2 || arguments[0] != hermesGateway || arguments[1] != hermesRun) {
		return clierrors.UsageFailure("Only 'gateway run' keeps Hermes's gateway in this terminal, and musher could not stay beside another",
			"Start it as 'gateway run', with its flags after that")
	}

	return nil
}
