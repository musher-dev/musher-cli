// Package desksetup makes the commands with which people set a desk up.
//
// They are not in the slim edition: who works at a desk does not say what it is for.
package desksetup

import (
	"context"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/platform"
)

const (
	sponsorHelp   = "Member who answers for the desk, by email or user id"
	reportsToHelp = "Role the desk reports to, in words, such as \"Head of R&D\""
)

// Commands are the ones that go below `musher desk`.
func Commands(factory kit.Factory) []*cobra.Command {
	return []*cobra.Command{newCreateCmd(factory), newUpdateCmd(factory)}
}

func newCreateCmd(factory kit.Factory) *cobra.Command {
	var (
		details client.DeskDetails
		sponsor string
	)

	return kit.NewActionCmd(factory, &kit.ActionSpec[*client.Desk]{
		Use:   "create <handle>",
		Short: "Create a desk",
		Long: `Create a desk: a place for one area of ongoing work, which agents then staff.

Its handle is how commands and agents name it. It has 2 to 63 letters, digits and -,
and never changes. You answer for the desk, unless --sponsor names another member.

A new desk is not ready to staff. Give it a mission with 'musher desk update', and
confirm in the Console what its staff must be able to reach.`,
		Example: `  musher desk create support --name Support --purpose "Answer what customers ask"
  musher desk create support --name Support --purpose "Answer what customers ask" \
    --sponsor ada@acme.com --reports-to "Head of Operations"`,
		Operations: []string{"list_organizations", "list_organization_members", "open_desk"},
		Flags: func(set *pflag.FlagSet) {
			set.StringVar(&details.Name, "name", "", "How people name the desk (required)")
			set.StringVar(&details.Purpose, "purpose", "", "What the work is, in one line (required)")
			set.StringVar(&sponsor, "sponsor", "", sponsorHelp+" (default: you)")
			set.StringVar(&details.ReportsTo, "reports-to", "", reportsToHelp)
		},
		Check: func() error {
			if strings.TrimSpace(details.Name) == "" || strings.TrimSpace(details.Purpose) == "" {
				return clierrors.UsageFailure("What is the desk called, and what is its work?", "Say it with --name and --purpose")
			}

			return nil
		},
		Run: func(ctx context.Context, c *kit.Call) (*client.Desk, error) {
			return c.CreateDesk(ctx, c.Name, strings.TrimSpace(sponsor), details)
		},
		Text: func(out *output.Writer, desk *client.Desk) {
			out.Success("Created the desk %s", desk.Handle)
			nextSteps(out, desk)
		},
	})
}

func newUpdateCmd(factory kit.Factory) *cobra.Command {
	var (
		flags  updateFlags
		change *platform.DeskChange
	)

	return kit.NewActionCmd(factory, &kit.ActionSpec[*client.Desk]{
		Use:   "update <desk>",
		Short: "Change what a desk is for and how its staff work",
		Long: `Change a desk: its details, its charter or its channels, one of the three at a time.

--charter-file is YAML or JSON with the parts to change. A part that is left out
stays, and an empty one is cleared:

  mission: Customers get an answer the same day.
  successCriteria:
    - No question waits longer than a day
  owns: The support inbox.
  doesNotOwn: Refunds. Finance decides those.
  priorities: Outages first.
  never: Promise a date.
  stopsAndAsks: Before anything that costs money.

--channels-file is a list, which takes the place of the one before. Each channel has
system, name, link and usedFor. [] clears them.

What its staff must be able to reach is changed and confirmed in the Console.`,
		Example: `  musher desk update support --charter-file charter.yaml
  musher desk update support --purpose "Answer what customers ask" --reports-to ""
  musher desk get support --json | jq .channels > channels.json
  musher desk update support --channels-file channels.json`,
		Operations: []string{
			"list_organizations", "list_desks", "get_desk", "list_organization_members",
			"change_desk_details", "change_desk_charter", "change_desk_channels",
		},
		Flags: flags.add,
		Check: func() (err error) {
			change, err = flags.change()

			return err
		},
		Run: func(ctx context.Context, c *kit.Call) (*client.Desk, error) { return c.UpdateDesk(ctx, c.Name, change) },
		Text: func(out *output.Writer, desk *client.Desk) {
			out.Success("Updated the desk %s", desk.Handle)
			nextSteps(out, desk)
		},
	})
}

// updateFlags are what to change of a desk.
type updateFlags struct {
	set *pflag.FlagSet

	name, purpose, sponsor, reportsTo string
	charterFile, channelsFile         string
}

func (f *updateFlags) add(set *pflag.FlagSet) {
	f.set = set
	set.StringVar(&f.name, "name", "", "How people name the desk")
	set.StringVar(&f.purpose, "purpose", "", "What the work is, in one line")
	set.StringVar(&f.sponsor, "sponsor", "", sponsorHelp)
	set.StringVar(&f.reportsTo, "reports-to", "", reportsToHelp+", or \"\" for none")
	set.StringVar(&f.charterFile, "charter-file", "", "File with parts of the charter, or - for standard input")
	set.StringVar(&f.channelsFile, "channels-file", "", "File with all channels, or - for standard input")
}

// change is the one change that the flags ask for. A detail that is given as "" is one too.
func (f *updateFlags) change() (change *platform.DeskChange, err error) {
	change = &platform.DeskChange{}
	hasDetails := false

	for _, detail := range []struct {
		flag  string
		value *string
		into  **string
	}{
		{"name", &f.name, &change.Name},
		{"purpose", &f.purpose, &change.Purpose},
		{"sponsor", &f.sponsor, &change.Sponsor},
		{"reports-to", &f.reportsTo, &change.ReportsTo},
	} {
		if f.set.Changed(detail.flag) {
			*detail.into, hasDetails = detail.value, true
		}
	}

	switch {
	case hasDetails && f.charterFile == "" && f.channelsFile == "":
		return change, nil
	case !hasDetails && f.charterFile != "" && f.channelsFile == "":
		change.Charter, err = readCharter(f.charterFile)
	case !hasDetails && f.charterFile == "" && f.channelsFile != "":
		change.Channels, err = readChannels(f.channelsFile)
	default:
		return nil, clierrors.UsageFailure("Give the details, --charter-file or --channels-file",
			"Musher changes one of the three at a time. The details are --name, --purpose, --sponsor and --reports-to, together or alone")
	}

	return change, err
}

// nextSteps says what a desk lacks before anybody can staff it, and where to give it.
func nextSteps(out *output.Writer, desk *client.Desk) {
	for index, gap := range platform.DeskGaps(desk.Readiness.Missing) {
		where := "Do that at " + desk.ConsoleURL
		if desk.Readiness.Missing[index] == platform.DeskLacksMission {
			where = "Give it a mission with 'musher desk update " + desk.Handle + " --charter-file <file>'"
		}

		out.Info("It is not ready to staff: %s. %s", gap, where)
	}
}
