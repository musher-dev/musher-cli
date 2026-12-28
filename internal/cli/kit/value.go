package kit

import (
	"encoding/json"
	"strings"

	"github.com/spf13/pflag"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/prompt"
)

// The value of a variable is text, or any JSON.
const (
	valueText = "text"
	valueJSON = "json"
)

// ValuePrompter asks a person for a value.
type ValuePrompter interface {
	CanPrompt() bool
	Input(message, defaultValue string) (string, error)
	Password(message string) (string, error)
}

// NewValuePrompter asks on stderr, as newConfirmPrompter does.
func NewValuePrompter(out *output.Writer) ValuePrompter {
	return prompt.New(out.ForPerson())
}

// ValueSource is where a value comes from: a file, standard input or a person.
type ValueSource struct {
	// What is asked for, such as "Password for ghcr.io".
	What string
	// Secret hides what a person types.
	Secret bool
	// Path is the file it is in, or - for standard input, or empty to ask.
	Path string
	// Flag is the one that gives Path, for the hint.
	Flag string
}

// Read reads the value. An empty one is a mistake: a file that was not written, or
// Enter too early.
func (s *ValueSource) Read(prompter ValuePrompter) (string, error) {
	value, err := s.text(prompter)
	if err != nil {
		return "", err
	}

	if strings.TrimSpace(value) == "" {
		return "", clierrors.UsageFailure(s.What+" is empty", "Nothing was changed")
	}

	return value, nil
}

func (s *ValueSource) text(prompter ValuePrompter) (string, error) {
	if s.Path != "" {
		return ReadValue(s.Path)
	}

	if !prompter.CanPrompt() {
		return "", clierrors.UsageFailure(s.What+" is needed, and there is no terminal to ask on",
			"Give it with "+s.Flag+" PATH, or with - as the path to read standard input")
	}

	ask := func(message string) (string, error) { return prompter.Input(message, "") }
	if s.Secret {
		ask = prompter.Password
	}

	value, err := ask(s.What)
	if err != nil {
		return "", clierrors.Wrap(clierrors.ExitGeneral, "Could not read "+s.What, err)
	}

	return value, nil
}

// ValueFlags are the flags that give a variable its value.
type ValueFlags struct {
	Set  *pflag.FlagSet
	text string
	path string
	Kind string
}

// Register adds --value, --value-file and --type.
func (f *ValueFlags) Register(set *pflag.FlagSet) {
	f.Set = set
	set.StringVar(&f.text, "value", "", "The value; not for a secret")
	set.StringVar(&f.path, "value-file", "", "File to read the value from, or - for standard input")
	set.StringVar(&f.Kind, "type", "", "How to read the value: text, or json for a number, true, false, a list or an object")
}

// Given reports whether a flag gives a value.
func (f *ValueFlags) Given() bool { return f.Set.Changed("value") || f.path != "" }

// Check refuses a value that is given twice, and a type that is not one.
func (f *ValueFlags) Check() error {
	switch {
	case f.Set.Changed("value") && f.path != "":
		return clierrors.UsageFailure("--value and --value-file cannot be used together", "Give the value once")
	case f.Kind != "" && f.Kind != valueText && f.Kind != valueJSON:
		return clierrors.UsageFailure("--type does not take "+f.Kind, "Use text or json")
	default:
		return nil
	}
}

// Read reads the value of the variable at path. replaced is the one it takes the
// place of, if that can be seen. The new one is of the same type unless --type says
// otherwise: 5433 as text would break an app that reads a port as a number.
func (f *ValueFlags) Read(prompter ValuePrompter, path string, secret bool, replaced client.JSON) (client.JSON, error) {
	text := f.text

	switch {
	case !f.Set.Changed("value"):
		source := &ValueSource{What: "The value of " + path, Secret: secret, Path: f.path, Flag: "--value-file"}

		var err error
		if text, err = source.Read(prompter); err != nil {
			return "", err
		}
	case secret:
		return "", clierrors.UsageFailure(path+" is a secret, and --value would leave it in your shell's history",
			"Leave --value out to be asked for it, or give it with --value-file PATH, or with - as the path to read standard input")
	}

	kind := f.Kind
	if kind == "" && replaced != "" && !strings.HasPrefix(string(replaced), `"`) {
		kind = valueJSON
	}

	if kind != valueJSON {
		quoted, err := json.Marshal(text)
		if err != nil {
			return "", clierrors.Wrap(clierrors.ExitUsage, "The value cannot be stored", err)
		}

		return client.JSON(quoted), nil
	}

	text = strings.TrimSpace(text)
	if !json.Valid([]byte(text)) || text == string(client.JSONNull) {
		hint := "Write a number or true or false plainly, and a list or an object as JSON"
		if f.Kind == "" {
			hint = "The value it replaces is not text. To store text, add --type text"
		}

		return "", clierrors.UsageFailure("The value of "+path+" is not JSON", hint)
	}

	return client.JSON(text), nil
}

// ShowValue writes a value for a person: text as it is, and anything else as JSON.
func ShowValue(value client.JSON) string {
	var text string
	if json.Unmarshal([]byte(value), &text) == nil {
		return text
	}

	return string(value)
}

// LooksLikeJSON reports whether text that was stored as text reads like a number
// or a yes or no, which an app may want as that.
func LooksLikeJSON(value client.JSON) bool {
	var (
		inner any
		text  = ShowValue(value)
	)

	if string(value) == text || json.Unmarshal([]byte(text), &inner) != nil {
		return false
	}

	switch inner.(type) {
	case float64, bool:
		return true
	default:
		return false
	}
}
