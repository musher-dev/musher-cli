package main

import (
	"slices"
	"strings"

	"github.com/spf13/cobra"
)

// lifecycle is how a command runs and what the root's hooks do around it. The zero
// value is an ordinary command: a person runs it and it ends by itself.
type lifecycle struct {
	// Service marks a command that runs until it is stopped, with nobody watching.
	Service bool
	// NoConfig marks a command that reads no config file, profile or stored
	// credential. It does not look for updates either: how often is in the config.
	NoConfig bool
	// NoUpdates marks a command that neither looks for a new version of musher nor
	// says that there is one.
	NoUpdates bool
	// RootOK marks a command that may well be run as root, so nobody is warned.
	RootOK bool
}

// annotationLifecycle holds a command's lifecycle, as the words of lifecycleWords.
const annotationLifecycle = "musher.dev/lifecycle"

// lifecycleWords names the properties of a lifecycle in its annotation.
var lifecycleWords = []struct {
	word  string
	field func(*lifecycle) *bool
}{
	{"service", func(l *lifecycle) *bool { return &l.Service }},
	{"no-config", func(l *lifecycle) *bool { return &l.NoConfig }},
	{"no-updates", func(l *lifecycle) *bool { return &l.NoUpdates }},
	{"root-ok", func(l *lifecycle) *bool { return &l.RootOK }},
}

// withLifecycle declares how cmd, and each command under it that declares nothing
// itself, runs. An ordinary command needs none.
func withLifecycle(cmd *cobra.Command, declared lifecycle) *cobra.Command {
	var words []string

	for _, property := range lifecycleWords {
		if *property.field(&declared) {
			words = append(words, property.word)
		}
	}

	if cmd.Annotations == nil {
		cmd.Annotations = map[string]string{}
	}

	cmd.Annotations[annotationLifecycle] = strings.Join(words, " ")

	return cmd
}

// lifecycleOf reads what cmd declares, or else the nearest command above it.
func lifecycleOf(cmd *cobra.Command) lifecycle {
	for ; cmd != nil; cmd = cmd.Parent() {
		// Cobra makes this one while it executes, and it can declare nothing.
		if cmd.Name() == cobra.ShellCompRequestCmd {
			return lifecycle{NoUpdates: true}
		}

		words, declared := cmd.Annotations[annotationLifecycle]
		if !declared {
			continue
		}

		var found lifecycle

		for _, property := range lifecycleWords {
			*property.field(&found) = slices.Contains(strings.Fields(words), property.word)
		}

		return found
	}

	return lifecycle{}
}
