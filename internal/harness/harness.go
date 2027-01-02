// Package harness turns an agent's briefing into how one program that runs agents, a
// harness, is started with it.
//
// It is pure: a plan is worked out from what it is given, and nothing here reads a file,
// asks for the environment or the network, or starts a program. That is why a plan can
// be printed before anything happens, and compared with a saved one in a test
// (docs/decisions/0008).
package harness

import (
	"io/fs"
	"slices"
	"strings"
	"unicode"

	"github.com/musher-dev/musher-cli/internal/briefing"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/project"
	"github.com/musher-dev/musher-cli/internal/wording"
)

// Harness is a program that can run an agent. Another harness is another implementation,
// and a line in All.
type Harness interface {
	// Name is what --harness takes, such as claude-code.
	Name() string
	// Product is its maker's name for it, such as Claude Code.
	Product() string
	// Program is the command that starts it, as it is on the PATH.
	Program() string
	// Settings say where it keeps the settings that could replace the briefing, or are
	// nil when none can.
	Settings() *Settings
	// Plan says how to start it for an agent. It fails when the agent could then lack
	// something it has to be told, and an agent is not started without that.
	Plan(brief *briefing.Briefing, options *Options) (*Plan, error)
	// Untold is the command that starts it for nobody in particular, as it starts by
	// itself.
	Untold(arguments []string) []string
}

// All are the harnesses this version can run.
func All() []Harness { return []Harness{ClaudeCode{}, Codex{}, OpenClaw{}, Hermes{}} }

// Settings are the files of a harness that reads its briefing as one of its settings. The
// same setting in a file that counts for more would replace the briefing.
type Settings struct {
	// HomeVariable names the person's folder of settings, in the environment. Without it
	// that is Folder, in their home.
	HomeVariable string
	// Folder is also where a project keeps settings of its own.
	Folder string
	// File is the name of the settings in either.
	File string
	// Instructions is the setting.
	Instructions string
}

// Options are what a plan depends on beside the briefing.
type Options struct {
	// Agent is the document the briefing is of. It asks for a model, and its fields are
	// accounted for.
	Agent *project.Agent
	// Directory is where the files of this run will be, private to it. A plan only names
	// it. A harness that reads its text from a folder of its own names a file there
	// instead, which is why a File has a whole path.
	Directory string
	// Home is the person's folder of settings, for a harness that has Settings, and the one
	// where Hermes keeps its files.
	Home string
	// OwnInstructions says that the person's own settings hold instructions, and
	// Overriding are the files of the project here that do.
	OwnInstructions bool
	Overriding      []string
	// Gateway is how OpenClaw is set up here. The other harnesses have none.
	Gateway *Gateway
	// Version is the harness's own, or "" when it did not say.
	Version string
	// Arguments are the person's own for the harness. They come last and are passed on as
	// they are.
	Arguments []string
}

// Plan is how a harness is started for one agent.
type Plan struct {
	// Command is the program and its arguments, one each. It is never one text for a
	// shell to read, because parts of it come from a document.
	Command []string `json:"command"`
	// Environment is what is added to the person's own, by name.
	Environment map[string]string `json:"environment"`
	// Files have to be there, whole, before the program starts.
	Files []File `json:"files"`
	// Check asks the harness what it would tell the agent, once the files are there. It is
	// nil for a harness that refuses to start without them.
	Check *Check `json:"check,omitempty"`
	// Untold says why the agent would not be told its charter, which only happens where the
	// person's own settings are kept. It is "" when it would.
	Untold string `json:"untold,omitempty"`
	// TooLong says that Untold is because of the briefing's length, and not a setting.
	TooLong bool `json:"-"`
	// Warnings are for the person who starts it.
	Warnings []string `json:"warnings"`
	// NoEffect are the fields of the agent's document that change nothing in this run.
	NoEffect []Field `json:"noEffect"`
	// Briefing is the one the plan was made for, with the engine it starts.
	Briefing *briefing.Briefing `json:"briefing"`
}

// Check is a question to the harness itself. The agent is started only when the answer, in
// JSON, has the text in it.
type Check struct {
	Command []string `json:"command"`
	Holds   string   `json:"-"`
}

// File is a file that a harness reads.
type File struct {
	// Path is absolute.
	Path string `json:"path"`
	// Mode is its permissions.
	Mode    Mode   `json:"mode"`
	Content string `json:"content"`
	// OwnFolder says that the folder it is in is made for it, in one of the harness's.
	OwnFolder bool `json:"-"`
}

// Mode is a file's permissions. In JSON it is as chmod takes it, such as "0400".
type Mode fs.FileMode

// readOnly is for a text that only its owner reads and nobody changes.
const readOnly Mode = 0o400

// MarshalText implements encoding.TextMarshaler.
func (m Mode) MarshalText() ([]byte, error) { return []byte(m.String()), nil }

func (m Mode) String() string {
	const octal = "01234567"

	return string([]byte{'0', octal[m>>6&7], octal[m>>3&7], octal[m&7]})
}

// Field is a field of the agent's document, and why it changes nothing.
type Field struct {
	Name   string `json:"field"`
	Reason string `json:"reason"`
}

// startedOn is a briefing with the engine it is about to have, and its text.
func startedOn(chosen Harness, brief *briefing.Briefing, version, model string) (started *briefing.Briefing, text string, err error) {
	made := *brief
	made.Engine = &briefing.Engine{Harness: &briefing.Product{Name: chosen.Product(), Version: version}}

	if model != "" {
		made.Engine.Model = &briefing.Product{Name: model}
	}

	if text, err = made.Text(); err != nil {
		return nil, "", err //nolint:wrapcheck // it says what is wrong with the charter
	}

	return &made, text, nil
}

// warnings are the same on every harness.
func warnings(brief *briefing.Briefing) []string {
	if brief.HasCharter() {
		return []string{}
	}

	return []string{"No charter is stated, so the agent is told neither its responsibilities nor its limits"}
}

// Choose finds the harness to run an agent on: the one the person asks for, or else the
// one the agent's document names.
func Choose(asked, stated string) (Harness, error) {
	if asked != "" {
		if found := named(asked); found != nil {
			return found, nil
		}

		return nil, clierrors.UsageFailure("musher cannot run an agent on "+wording.Printable(asked), "Use one of: "+names())
	}

	if stated == "" {
		return nil, clierrors.UsageFailure("The agent's spec names no harness to run it on",
			"Say which with --harness, or as spec.parts.harness.name in the spec. It can be one of: "+names())
	}

	if found := named(stated); found != nil {
		return found, nil
	}

	return nil, clierrors.UsageFailure("The agent's spec asks for the harness "+wording.Printable(stated)+", which musher cannot run an agent on",
		"Choose another with --harness. It can be one of: "+names())
}

// named finds a harness by any way people write its name: Claude Code, claude-code or
// claude.
func named(text string) Harness {
	for _, each := range All() {
		if slices.Contains([]string{plain(each.Name()), plain(each.Product()), plain(each.Program())}, plain(text)) {
			return each
		}
	}

	return nil
}

// plain is a name without its case, spaces and punctuation.
func plain(name string) string {
	return strings.Map(func(char rune) rune {
		if unicode.IsLetter(char) || unicode.IsDigit(char) {
			return unicode.ToLower(char)
		}

		return -1
	}, name)
}

func names() string {
	var known []string
	for _, each := range All() {
		known = append(known, each.Name())
	}

	return strings.Join(known, ", ")
}
