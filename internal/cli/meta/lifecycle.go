// Package meta is what a command says about itself: the arguments it takes, how it
// runs, the operations it calls and the offering it needs.
package meta

import (
	"slices"
	"strings"

	"github.com/spf13/cobra"
)

// Lifecycle is how a command runs and what the root's hooks do around it. The zero
// value is an ordinary command: a person runs it and it ends by itself.
type Lifecycle struct {
	// Service marks a command that runs until it is stopped, with nobody watching.
	Service bool
	// NoConfig marks a command that reads no config file, profile or stored
	// credential. It does not look for updates either: how often is in the config.
	NoConfig bool
	// NoUpdates marks a command that neither looks for a new version of musher nor
	// says that there is one.
	NoUpdates bool
	// HandsOver marks a command that gives its terminal to another program. Logs then go
	// to the log file, and never to the terminal.
	HandsOver bool
	// RootOK marks a command that may well be run as root, so nobody is warned.
	RootOK bool
}

// annotationLifecycle holds a command's lifecycle, as the words of lifecycleWords.
const annotationLifecycle = "musher.dev/lifecycle"

// lifecycleWords names the properties of a lifecycle in its annotation.
var lifecycleWords = []struct {
	word  string
	field func(*Lifecycle) *bool
}{
	{"service", func(l *Lifecycle) *bool { return &l.Service }},
	{"no-config", func(l *Lifecycle) *bool { return &l.NoConfig }},
	{"no-updates", func(l *Lifecycle) *bool { return &l.NoUpdates }},
	{"hands-over", func(l *Lifecycle) *bool { return &l.HandsOver }},
	{"root-ok", func(l *Lifecycle) *bool { return &l.RootOK }},
}

// annotationOffline names the flag with which a command works on this machine alone.
const annotationOffline = "musher.dev/offline-flag"

// OfflineWith declares that cmd reads no config and looks for no update when its flag is
// given. Without the flag it runs as it declares otherwise.
func OfflineWith(cmd *cobra.Command, flag string) *cobra.Command {
	return annotate(cmd, annotationOffline, flag)
}

// WithLifecycle declares how cmd, and each command under it that declares nothing
// itself, runs. An ordinary command needs none.
func WithLifecycle(cmd *cobra.Command, declared Lifecycle) *cobra.Command {
	var words []string

	for _, property := range lifecycleWords {
		if *property.field(&declared) {
			words = append(words, property.word)
		}
	}

	return annotate(cmd, annotationLifecycle, strings.Join(words, " "))
}

// LifecycleOf reads what cmd declares, or else the nearest command above it.
func LifecycleOf(cmd *cobra.Command) Lifecycle {
	if cmd != nil {
		if flag := cmd.Flags().Lookup(cmd.Annotations[annotationOffline]); flag != nil && flag.Value.String() == "true" {
			return Lifecycle{NoConfig: true, NoUpdates: true}
		}
	}

	for ; cmd != nil; cmd = cmd.Parent() {
		// Cobra makes this one while it executes, and it can declare nothing.
		if cmd.Name() == cobra.ShellCompRequestCmd {
			return Lifecycle{NoUpdates: true}
		}

		words, declared := cmd.Annotations[annotationLifecycle]
		if !declared {
			continue
		}

		var found Lifecycle

		for _, property := range lifecycleWords {
			*property.field(&found) = slices.Contains(strings.Fields(words), property.word)
		}

		return found
	}

	return Lifecycle{}
}
