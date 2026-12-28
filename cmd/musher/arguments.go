package main

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/env"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/wording"
)

// What a command line may say: how many arguments, which words, and what a flag or
// a variable turns on.

// usageFailure is a command line that is wrong.
func usageFailure(message, hint string) error {
	return &clierrors.CLIError{Message: message, Hint: hint, Code: clierrors.ExitUsage}
}

// argumentsOf reads the argument validator from a usage line.
func argumentsOf(use string) cobra.PositionalArgs {
	required, optional := strings.Count(use, "<"), strings.Count(use, "[")

	return func(cmd *cobra.Command, args []string) error {
		return countArgs(cmd, args, required, required+optional)
	}
}

// noArgs accepts no arguments.
func noArgs(cmd *cobra.Command, args []string) error {
	return countArgs(cmd, args, 0, 0)
}

// countArgs is Cobra's argument count check with the usage exit code.
func countArgs(cmd *cobra.Command, args []string, least, most int) error {
	if len(args) >= least && len(args) <= most {
		return nil
	}

	wants := "exactly " + strconv.Itoa(most) + " arguments"

	switch {
	case most == 0:
		wants = "no arguments"
	case least == 0:
		wants = "at most one argument"
	case most == 1:
		wants = "exactly one argument"
	}

	return usageFailure(
		fmt.Sprintf("'%s' takes %s, and got %d", cmd.CommandPath(), wants, len(args)),
		fmt.Sprintf("Usage: %s\nRun '%s --help' for details", cmd.UseLine(), cmd.CommandPath()),
	)
}

// movedCommands names the new form of commands that were renamed. They are not
// aliases: the old name fails, and says what to type.
var movedCommands = map[string]string{
	"musher list":                  "musher deployment list",
	"musher ls":                    "musher deployment list",
	"musher config profile active": "musher config profile get",
}

// groupArgs is the argument validator of a command that only holds others: any
// argument is a subcommand it does not have.
func groupArgs(cmd *cobra.Command, args []string) error {
	if len(args) == 0 {
		return nil
	}

	hint := fmt.Sprintf("Run '%s --help' for its commands", cmd.CommandPath())
	if moved, ok := movedCommands[cmd.CommandPath()+" "+args[0]]; ok {
		hint = fmt.Sprintf("Use '%s'", moved)
	}

	return &clierrors.CLIError{
		Message: fmt.Sprintf("Unknown command '%s' for '%s'", args[0], cmd.CommandPath()),
		Hint:    hint,
		Code:    clierrors.ExitUsage,
	}
}

// wireWord turns a flag's word, such as "handed-back", into the API's. A blank
// one stays blank.
func wireWord(flag, typed string, allowed ...string) (string, error) {
	if typed == "" {
		return "", nil
	}

	wire := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(typed), "-", "_"))
	words := make([]string, 0, len(allowed))

	for _, word := range allowed {
		if wire == word {
			return word, nil
		}

		words = append(words, wording.PlainWord(word))
	}

	return "", usageFailure(flag+" does not take "+typed, "Use one of: "+strings.Join(words, ", "))
}

func pickBoolFlagOrEnv(flagValue bool, envKeys ...string) bool {
	if flagValue {
		return true
	}

	for _, envKey := range envKeys {
		v := strings.ToLower(strings.TrimSpace(env.Get(envKey)))
		if v == "1" || v == "true" || v == "yes" {
			return true
		}
	}

	return false
}

func pickFlagOrEnv(flagValue, envKey, fallback string) string {
	trimmed := strings.TrimSpace(flagValue)
	if trimmed != "" {
		return trimmed
	}

	if envValue := strings.TrimSpace(env.Get(envKey)); envValue != "" {
		return envValue
	}

	return fallback
}
