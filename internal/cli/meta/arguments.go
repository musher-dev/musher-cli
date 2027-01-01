package meta

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/env"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/wording"
)

// What a command line may say: how many arguments, which words, and what a flag or
// a variable turns on.

// ArgumentsOf reads the argument validator from a usage line.
func ArgumentsOf(use string) cobra.PositionalArgs {
	required, optional := strings.Count(use, "<"), strings.Count(use, "[")

	return func(cmd *cobra.Command, args []string) error {
		return CountArgs(cmd, args, required, required+optional)
	}
}

// NoArgs accepts no arguments.
func NoArgs(cmd *cobra.Command, args []string) error {
	return CountArgs(cmd, args, 0, 0)
}

// CountArgs is Cobra's argument count check with the usage exit code.
func CountArgs(cmd *cobra.Command, args []string, least, most int) error {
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

	return clierrors.UsageFailure(
		fmt.Sprintf("'%s' takes %s, and got %d", cmd.CommandPath(), wants, len(args)),
		fmt.Sprintf("Usage: %s\nRun '%s --help' for details", cmd.UseLine(), cmd.CommandPath()),
	)
}

// MovedCommands names the new form of commands that were renamed or replaced, with the
// argument and the flags that it needs to do the same. They are not aliases: the old name
// fails, and says what to type.
var MovedCommands = map[string]string{
	"musher list":                  "musher deployment list",
	"musher ls":                    "musher deployment list",
	"musher config profile active": "musher config profile get",
	"musher work":                  "musher desk work list --local",
	"musher work list":             "musher desk work list --local",
	"musher work get":              "musher desk work get <ref> --local",
	"musher hosted-agent list":     "musher agent list",
	"musher hosted-agent get":      "musher agent get <agent>",
	"musher hosted-agent create":   "musher agent create <name>",
	"musher hosted-agent update":   "musher agent update <agent>",
	"musher hosted-agent stop":     "musher agent stop <agent>",
	"musher hosted-agent resume":   "musher agent resume <agent>",
	"musher hosted-agent restart":  "musher agent restart <agent>",
	"musher hosted-agent delete":   "musher agent delete <agent>",
}

// movedTo is the new form of the command that a group was given as args, or "" when it
// never had one. What follows an old command can be its argument, so the longest name of
// one is meant.
func movedTo(group *cobra.Command, args []string) string {
	for end := len(args); end > 0; end-- {
		moved, ok := MovedCommands[group.CommandPath()+" "+strings.Join(args[:end], " ")]
		if ok && hasCommand(group.Root(), moved) {
			return moved
		}
	}

	return ""
}

// hasCommand reports whether the program has the command of a line, written with its
// `musher`. An edition can lack what a renamed command is called now.
func hasCommand(root *cobra.Command, line string) bool {
	names := strings.Fields(line)[1:]

	if end := slices.IndexFunc(names, func(word string) bool { return strings.ContainsAny(word[:1], "<-") }); end >= 0 {
		names = names[:end]
	}

	_, rest, err := root.Find(names)

	return err == nil && len(rest) == 0
}

// GroupArgs is the argument validator of a command that only holds others: any
// argument is a subcommand it does not have.
func GroupArgs(cmd *cobra.Command, args []string) error {
	if len(args) == 0 {
		return nil
	}

	hint := fmt.Sprintf("Run '%s --help' for its commands", cmd.CommandPath())
	if moved := movedTo(cmd, args); moved != "" {
		hint = fmt.Sprintf("Use '%s'", moved)
	}

	return &clierrors.CLIError{
		Message: fmt.Sprintf("Unknown command '%s' for '%s'", args[0], cmd.CommandPath()),
		Hint:    hint,
		Code:    clierrors.ExitUsage,
	}
}

// WireWord turns a flag's word, such as "handed-back", into the API's. A blank
// one stays blank.
func WireWord(flag, typed string, allowed ...string) (string, error) {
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

	return "", clierrors.UsageFailure(flag+" does not take "+typed, "Use one of: "+strings.Join(words, ", "))
}

// PickBoolFlagOrEnv is on when the flag is, or when one of the variables says so.
func PickBoolFlagOrEnv(flagValue bool, envKeys ...string) bool {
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

// PickFlagOrEnv is the flag, or else the variable, or else fallback.
func PickFlagOrEnv(flagValue, envKey, fallback string) string {
	trimmed := strings.TrimSpace(flagValue)
	if trimmed != "" {
		return trimmed
	}

	if envValue := strings.TrimSpace(env.Get(envKey)); envValue != "" {
		return envValue
	}

	return fallback
}
