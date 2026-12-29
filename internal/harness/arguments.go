package harness

import (
	"regexp"
	"slices"
	"strings"
)

// modelName is what a model's name may be made of. It comes from a document and becomes
// an argument, so one that could be read as a flag is not passed on.
var modelName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/@\[\]-]*$`)

// ownArguments are those that a harness reads as flags or their values: what follows
// "--" is a prompt.
func ownArguments(arguments []string) []string {
	if end := slices.Index(arguments, "--"); end >= 0 {
		return arguments[:end]
	}

	return arguments
}

// states reports whether the arguments hold a flag, as --flag or --flag=value, or a
// command. A value that reads like it counts too, which refuses more than it has to.
func states(arguments []string, flag string) bool {
	return slices.ContainsFunc(ownArguments(arguments), func(argument string) bool {
		return argument == flag || strings.HasPrefix(argument, flag+"=")
	})
}
