package main

import (
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// What a command says about itself for contracts/cli/commands.json, which the
// product docs are made from. None of it changes what the command does.
const (
	// annotationOfferings holds the ID of the platform offering that a command, with
	// all below it, or a flag needs. The docs leave out what is not offered yet.
	annotationOfferings = "musher.dev/offerings"
	// annotationAudience is audienceMachine on a command, with all below it, that
	// another program starts.
	annotationAudience = "musher.dev/audience"

	audienceUser    = "user"
	audienceMachine = "machine"

	offeringDesks  = "FT-100"
	offeringAgents = "FT-101"
	offeringIdle   = "FT-35"
)

func annotate(cmd *cobra.Command, name, value string) *cobra.Command {
	if cmd.Annotations == nil {
		cmd.Annotations = map[string]string{}
	}

	cmd.Annotations[name] = value

	return cmd
}

// annotationOperations names the public API operations a command calls, by
// operationId and separated by spaces. Every command that runs carries it, empty
// when it calls none, and command_policy_test.go checks it against
// contracts/cli/coverage.json.
const annotationOperations = "musher.dev/operations"

// calls is the annotation of a command that calls these operations itself. The
// renewal of an expired sign-in is the client's and is not listed.
func calls(operations ...string) map[string]string {
	return map[string]string{annotationOperations: strings.Join(operations, " ")}
}

// needsOffering says that cmd and all below it work only with the offering.
func needsOffering(cmd *cobra.Command, offering string) *cobra.Command {
	return annotate(cmd, annotationOfferings, offering)
}

// flagsNeedOffering says that these flags work only with the offering.
func flagsNeedOffering(set *pflag.FlagSet, offering string, names ...string) {
	for _, name := range names {
		_ = set.SetAnnotation(name, annotationOfferings, []string{offering}) //nolint:errcheck // it fails only for a flag that does not exist, and the list then lacks the offering
	}
}

// forMachines says that another program starts cmd and all below it.
func forMachines(cmd *cobra.Command) *cobra.Command {
	return annotate(cmd, annotationAudience, audienceMachine)
}

// inherited is an annotation of cmd, or else of the nearest command above it.
func inherited(cmd *cobra.Command, name string) string {
	for ; cmd != nil; cmd = cmd.Parent() {
		if value, ok := cmd.Annotations[name]; ok {
			return value
		}
	}

	return ""
}
