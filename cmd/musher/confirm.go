package main

import (
	"strings"

	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/prompt"
)

// confirmation is what is asked before something is destroyed.
type confirmation struct {
	// Question says what will happen, as a question.
	Question string
	// TypeName is the name to type instead of yes, for what cannot be made again:
	// a deployment or a volume.
	TypeName string
}

// confirmPrompter asks a person.
type confirmPrompter interface {
	CanPrompt() bool
	Confirm(message string, defaultValue bool) (bool, error)
	Input(message, defaultValue string) (string, error)
}

// newConfirmPrompter asks on stderr, even when --quiet or --json hides what a
// command says: stdout has the answer, and a question nobody sees looks like a
// command that hangs.
func newConfirmPrompter(out *output.Writer) confirmPrompter {
	asking := *out
	asking.Out = out.Err
	asking.Quiet = false

	return prompt.New(&asking)
}

// confirm asks the question, and fails unless the answer is yes. Without a
// terminal to ask on it refuses, because nobody said yes: --yes says it.
func confirm(prompter confirmPrompter, asked confirmation) error {
	if !prompter.CanPrompt() {
		return &clierrors.CLIError{
			Message:   "Confirmation needed: " + asked.Question,
			Hint:      "Add --yes to go ahead without being asked",
			Code:      clierrors.ExitConfirmation,
			ErrorCode: "ERR-CONFIRMATION-NEEDED",
		}
	}

	var (
		agreed bool
		err    error
	)

	if asked.TypeName == "" {
		agreed, err = prompter.Confirm(asked.Question, false)
	} else {
		var typed string

		typed, err = prompter.Input(asked.Question+" Type "+asked.TypeName+" to confirm", "")
		agreed = strings.TrimSpace(typed) == asked.TypeName
	}

	if err != nil {
		return clierrors.Wrap(clierrors.ExitGeneral, "Could not read the confirmation", err)
	}

	if !agreed {
		return &clierrors.CLIError{
			Message:   "Not confirmed, so nothing was changed",
			Code:      clierrors.ExitConfirmation,
			ErrorCode: "ERR-CONFIRMATION-NEEDED",
		}
	}

	return nil
}
