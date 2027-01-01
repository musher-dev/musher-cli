package meta

import (
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// What a command says about itself for contracts/cli/commands.json, which the
// product docs are made from. None of it changes what the command does.
const (
	// AnnotationOfferings holds the ID of the platform offering that a command, with
	// all below it, or a flag needs. The docs leave out what is not offered yet.
	AnnotationOfferings = "musher.dev/offerings"
	// AnnotationAudience is AudienceMachine on a command, with all below it, that
	// another program starts.
	AnnotationAudience = "musher.dev/audience"

	// AudienceUser is who every other command is for.
	AudienceUser = "user"
	// AudienceMachine is another program.
	AudienceMachine = "machine"

	// OfferingDesks is the offering of desks and their worklists.
	OfferingDesks = "FT-100"
	// OfferingHosting is the offering of agents that Musher runs.
	OfferingHosting = "FT-81"
	// OfferingAgents is the offering of agents that run elsewhere, under a name of their own.
	OfferingAgents = "FT-101"
	// OfferingAccessReports is the offering of what an agent says it reaches.
	OfferingAccessReports = "FT-107"
	// OfferingIdle is the offering of stopping a deployment that is idle.
	OfferingIdle = "FT-35"
)

func annotate(cmd *cobra.Command, name, value string) *cobra.Command {
	if cmd.Annotations == nil {
		cmd.Annotations = map[string]string{}
	}

	cmd.Annotations[name] = value

	return cmd
}

// AnnotationOperations names the public API operations a command calls, by
// operationId and separated by spaces. Every command that runs carries it, empty
// when it calls none, and cmd/musher/command_policy_test.go checks it
// against contracts/cli/coverage.json.
const AnnotationOperations = "musher.dev/operations"

// Calls is the annotation of a command that calls these operations itself. The
// renewal of an expired sign-in is the client's and is not listed.
func Calls(operations ...string) map[string]string {
	return map[string]string{AnnotationOperations: strings.Join(operations, " ")}
}

// NeedsOffering says that cmd and all below it work only with the offering.
func NeedsOffering(cmd *cobra.Command, offering string) *cobra.Command {
	return annotate(cmd, AnnotationOfferings, offering)
}

// FlagsNeedOffering says that these flags work only with the offering.
func FlagsNeedOffering(set *pflag.FlagSet, offering string, names ...string) {
	for _, name := range names {
		_ = set.SetAnnotation(name, AnnotationOfferings, []string{offering}) //nolint:errcheck // it fails only for a flag that does not exist, and the list then lacks the offering
	}
}

// ForMachines says that another program starts cmd and all below it.
func ForMachines(cmd *cobra.Command) *cobra.Command {
	return annotate(cmd, AnnotationAudience, AudienceMachine)
}

// Inherited is an annotation of cmd, or else of the nearest command above it.
func Inherited(cmd *cobra.Command, name string) string {
	for ; cmd != nil; cmd = cmd.Parent() {
		if value, ok := cmd.Annotations[name]; ok {
			return value
		}
	}

	return ""
}
