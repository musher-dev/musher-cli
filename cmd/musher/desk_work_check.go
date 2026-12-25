package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/platform"
)

func newDeskWorkCheckCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "work-check",
		Short: "Say when a desk's work is done, and that it is",
		Long: `Add, meet and drop the checks on a piece of work.

A check is one sentence that says when the work is done and that someone else
could verify. Work ends as done only once it has a check and none is open.
Musher does not verify a check: it keeps what the desk's staff report.`,
		Args: groupArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}

	cmd.AddCommand(newDeskWorkCheckAddCmd(), newDeskWorkCheckMeetCmd(), newDeskWorkCheckDropCmd())

	return cmd
}

// addCheckFlags names the work whose checks a command is about.
func addCheckFlags(set *pflag.FlagSet, target *platform.WorkCheckTarget) {
	addDeskFlag(set, &target.Desk)
	set.StringVar(&target.Work, "work", "", "Id of the work the check is on (required)")
}

// needCheckFlags refuses a blank --desk or --work, and a blank value of the flag
// that verb needs besides them.
func needCheckFlags(verb string, target *platform.WorkCheckTarget, name, value string) error {
	for _, flag := range []struct{ name, value string }{
		{"desk", target.Desk}, {"work", target.Work}, {name, value},
	} {
		if strings.TrimSpace(flag.value) == "" {
			return usageFailure("--"+flag.name+" is needed to "+verb+" a check", "See 'musher desk work-check "+verb+" --help'")
		}
	}

	return nil
}

func newDeskWorkCheckAddCmd() *cobra.Command {
	var (
		target   platform.WorkCheckTarget
		sentence string
	)

	return newActionCmd(&actionSpec[*client.WorkCheck]{
		Use:   "add",
		Short: "Add a check to a piece of work",
		Long:  `Say one thing that must be true for the work to be done, and print the check's id on stdout.`,
		Example: `  musher desk work-check add --desk product-engineering --work 01a2… \
    --sentence "The export opens in a spreadsheet with every row"`,
		Operations: []string{"list_organizations", "list_desks", "add_work_check"},
		Flags: func(set *pflag.FlagSet) {
			addCheckFlags(set, &target)
			set.StringVar(&sentence, "sentence", "", "What must be true, in one sentence (required)")
		},
		Check: func() error { return needCheckFlags("add", &target, "sentence", sentence) },
		Run: func(ctx context.Context, c *call) (*client.WorkCheck, error) {
			return c.AddWorkCheck(ctx, target, sentence)
		},
		Text: func(out *output.Writer, check *client.WorkCheck) {
			out.Success("Added the check: %s", check.Sentence)
			fmt.Fprintln(out.Out, check.ID)
		},
	})
}

func newDeskWorkCheckMeetCmd() *cobra.Command {
	var (
		target platform.WorkCheckTarget
		input  client.MeetWorkCheckInput
	)

	return newActionCmd(&actionSpec[*client.WorkCheck]{
		Use:   "meet <check-id>",
		Short: "Say a check is met, and how you know",
		Long:  `Say that a check is met, with --how you checked it, --evidence of it, or both.`,
		Example: `  musher desk work-check meet 01a3… --desk product-engineering --work 01a2… \
    --how "Opened it in a spreadsheet" --evidence https://github.com/acme/app/pull/14`,
		Operations: []string{"list_organizations", "list_desks", "meet_work_check"},
		Flags: func(set *pflag.FlagSet) {
			addCheckFlags(set, &target)
			set.StringVar(&input.HowChecked, "how", "", "How you checked it, in one line")
			set.StringVar(&input.EvidenceLink, "evidence", "", "URL of where it shows")
		},
		Check: func() error {
			return needCheckFlags("meet", &target, "how or --evidence", input.HowChecked+input.EvidenceLink)
		},
		Run: func(ctx context.Context, c *call) (*client.WorkCheck, error) {
			target.Check = c.Name

			return c.MeetWorkCheck(ctx, target, input)
		},
		Text: func(out *output.Writer, check *client.WorkCheck) { out.Success("Met the check: %s", check.Sentence) },
	})
}

func newDeskWorkCheckDropCmd() *cobra.Command {
	var (
		target platform.WorkCheckTarget
		reason string
	)

	return newActionCmd(&actionSpec[*client.WorkCheck]{
		Use:   "drop <check-id>",
		Short: "Say why a check no longer applies",
		Long: `Drop a check that no longer applies. It stays on the work with the reason, and
no longer stands in the way of done.`,
		Example: `  musher desk work-check drop 01a3… --desk product-engineering --work 01a2… \
    --because "The export was cut from this release"`,
		Operations: []string{"list_organizations", "list_desks", "drop_work_check"},
		Flags: func(set *pflag.FlagSet) {
			addCheckFlags(set, &target)
			set.StringVar(&reason, "because", "", "Why it no longer applies, in one line (required)")
		},
		Check: func() error { return needCheckFlags("drop", &target, "because", reason) },
		Run: func(ctx context.Context, c *call) (*client.WorkCheck, error) {
			target.Check = c.Name

			return c.DropWorkCheck(ctx, target, reason)
		},
		Text: func(out *output.Writer, check *client.WorkCheck) {
			out.Success("Dropped the check: %s", check.Sentence)
		},
	})
}
