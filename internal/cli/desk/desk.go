// Package desk makes the commands of the desks an organization staffs, and of the
// worklist each keeps on the platform.
package desk

import (
	"context"
	"fmt"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/musher-dev/musher-cli/internal/buildinfo"
	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/cli/meta"
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/platform"
	"github.com/musher-dev/musher-cli/internal/wording"
)

// deskPhaseOpen is the phase of a desk that takes work.
const deskPhaseOpen = "OPEN"

// New makes `musher desk`, with more that another package makes.
func New(factory kit.Factory, more ...*cobra.Command) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "desk",
		Short: "Staff a desk and do its work",
		Long: `Staff a desk and record the work done there.

A desk is a place for one area of ongoing work: what the work is for, what its
staff look after, and what they must be able to reach. Whoever is signed in is
the one who staffs it, so an agent works from a desk by running these commands
under the account it is signed in with.`,
		Example: `  musher desk list
  musher desk get product-engineering
  musher desk staff product-engineering
  musher desk work take --desk product-engineering \
    --title "Keep filters when switching tabs" --link https://github.com/acme/app/issues/12
  musher desk leave product-engineering`,
		Args: meta.GroupArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}

	cmd.AddCommand(newDeskListCmd(factory), newDeskGetCmd(factory), newDeskStaffCmd(factory), newDeskLeaveCmd(factory), newDeskWorkCmd(factory))
	cmd.AddCommand(more...)

	return meta.NeedsOffering(cmd, meta.OfferingDesks)
}

func newDeskListCmd(factory kit.Factory) *cobra.Command {
	return kit.NewListCmd(factory, &kit.ListSpec[client.DeskSummary]{
		Use:   "list",
		Short: "List the organization's desks",
		Example: `  musher desk list
  musher desk list --all --json | jq -r '.data[] | select(.readiness.ready) | .handle'`,
		Operations: []string{"list_organizations", "list_desks"},
		Things:     "desks",
		Empty:      "No desks yet. " + buildinfo.ByEdition("Create one with 'musher desk create'.", "Create one in the Console, under Desks."),
		Columns: []kit.Column[client.DeskSummary]{
			{Title: "HANDLE", Value: func(d *client.DeskSummary) string { return d.Handle }},
			{Title: "NAME", Value: func(d *client.DeskSummary) string { return d.Name }},
			{Title: "STATE", Value: func(d *client.DeskSummary) string { return deskState(d.Phase, d.Readiness) }},
			{Title: "PURPOSE", Value: func(d *client.DeskSummary) string { return d.Purpose }},
		},
		Fetch: func(ctx context.Context, c *kit.Call, page platform.PageInput) (*client.Page[client.DeskSummary], error) {
			return c.ListDesks(ctx, page)
		},
	})
}

func newDeskGetCmd(factory kit.Factory) *cobra.Command {
	return kit.NewGetCmd(factory, &kit.GetSpec[*client.Desk]{
		Use:   "get <desk>",
		Short: "Get what a desk is for and what its staff do",
		Long: `Get a desk: its charter, its channels and what its staff must be able to reach.

Name the desk by its handle, its name or its id.`,
		Example:    `  musher desk get product-engineering`,
		Operations: []string{"list_organizations", "list_desks", "get_desk"},
		Fetch:      func(ctx context.Context, c *kit.Call) (*client.Desk, error) { return c.GetDesk(ctx, c.Name) },
		Text:       renderDesk,
	})
}

func newDeskStaffCmd(factory kit.Factory) *cobra.Command {
	var through string

	return kit.NewActionCmd(factory, &kit.ActionSpec[*platform.DeskStaffing]{
		Use:   "staff <desk>",
		Short: "Staff a desk as the account you are signed in with",
		Long: `Staff a desk, so that you can take work there.

You staff it as the account this CLI is signed in with; check which with
'musher auth status'. The desk has to be open and ready to staff. Staffing a
desk you staff already changes nothing.

--through says what you do the work through, for everyone who sees the desk.
Musher does not check it. To change it, leave the desk and staff it again.`,
		Example: `  musher desk staff product-engineering
  musher desk staff product-engineering --through "Claude Code on a laptop"`,
		Operations: []string{
			"list_organizations", "list_desks", "get_desk", "list_own_desk_staffings", "staff_desk",
		},
		Flags: func(set *pflag.FlagSet) {
			set.StringVar(&through, "through", "", "What you do the work through, in up to 80 characters")
		},
		Run: func(ctx context.Context, c *kit.Call) (*platform.DeskStaffing, error) {
			return c.StaffDesk(ctx, c.Name, through)
		},
		Text: func(out *output.Writer, done *platform.DeskStaffing) {
			if done.Already {
				out.Success("You staff %s already", done.Desk)

				if wanted := strings.TrimSpace(through); wanted != "" && wanted != done.DoneThrough {
					out.Info("--through was not changed. To change it, run 'musher desk leave %s', then staff it again", done.Desk)
				}

				return
			}

			out.Success("You staff %s", done.Desk)
			out.Info("Read what it is for with 'musher desk get %s'", done.Desk)
		},
	})
}

func newDeskLeaveCmd(factory kit.Factory) *cobra.Command {
	return kit.NewActionCmd(factory, &kit.ActionSpec[*platform.DeskStaffing]{
		Use:   "leave <desk>",
		Short: "Stop staffing a desk",
		Long: `Stop staffing a desk, so that you take no more work there.

End the work you hold first. What you still hold goes back to the desk's worklist.`,
		Example:    `  musher desk leave product-engineering`,
		Operations: []string{"list_organizations", "list_desks", "list_own_desk_staffings", "end_staffing"},
		Run: func(ctx context.Context, c *kit.Call) (*platform.DeskStaffing, error) {
			return c.LeaveDesk(ctx, c.Name)
		},
		Text: func(out *output.Writer, done *platform.DeskStaffing) {
			out.Success("You no longer staff %s", done.Desk)
		},
	})
}

// deskState says in a few words whether a desk can be staffed.
func deskState(phase string, readiness client.DeskReadiness) string {
	switch {
	case phase != deskPhaseOpen:
		return strings.ToLower(wording.OrDash(phase))
	case readiness.Ready:
		return "ready to staff"
	default:
		return "setting up"
	}
}

// renderDesk writes a desk to stdout as plain text, for a person or an agent to
// read.
func renderDesk(out *output.Writer, desk *client.Desk) {
	fmt.Fprintf(out.Out, "%s (%s), %s\n", desk.Name, desk.Handle, deskState(desk.Phase, desk.Readiness))

	if desk.Purpose != "" {
		fmt.Fprintln(out.Out, desk.Purpose)
	}

	if len(desk.Readiness.Missing) > 0 {
		fmt.Fprintf(out.Out, "Not ready to staff: %s.\n", strings.Join(platform.DeskGaps(desk.Readiness.Missing), ", and "))
	}

	if desk.Charter.Mission != "" {
		fmt.Fprintf(out.Out, "\nWhy it matters\n  %s\n", indentLines(desk.Charter.Mission))
	}

	renderList(out, "Going well when", desk.Charter.SuccessCriteria)
	renderText(out, "Staff look after", desk.Charter.Owns)
	renderText(out, "Staff leave to others", desk.Charter.DoesNotOwn)
	renderText(out, "Staff put first", desk.Charter.Priorities)
	renderText(out, "Staff stop and ask when", desk.Charter.StopsAndAsks)
	renderText(out, "Staff never", desk.Charter.Never)

	if len(desk.Channels) > 0 {
		fmt.Fprintln(out.Out, "\nChannels")
	}

	for index := range desk.Channels {
		channel := &desk.Channels[index]
		fmt.Fprintf(out.Out, "  - %s, %s: %s\n    %s\n", channel.System, channel.Name, channel.UsedFor, channel.Link)
	}

	if len(desk.AccessRequirements) > 0 {
		fmt.Fprintln(out.Out, "\nStaff must be able to reach")
	}

	for index := range desk.AccessRequirements {
		need := &desk.AccessRequirements[index]
		fmt.Fprintf(out.Out, "  - %s, %s\n", need.System, need.Resource)

		if reason := strings.TrimSpace(need.Reason); reason != "" {
			fmt.Fprintf(out.Out, "    what staff do there: %s\n", strings.ReplaceAll(reason, "\n", "\n    "))
		}

		if len(need.Needs) > 0 {
			fmt.Fprintf(out.Out, "    needs: %s\n", strings.Join(need.Needs, ", "))
		}

		if len(need.AsksFirst) > 0 {
			fmt.Fprintf(out.Out, "    asks first: %s\n", strings.Join(need.AsksFirst, ", "))
		}
	}

	if desk.ConsoleURL != "" {
		fmt.Fprintf(out.Out, "\nIn the Console\n  %s\n", desk.ConsoleURL)
	}
}

// renderText writes one part of a charter, or nothing when nobody wrote it.
func renderText(out *output.Writer, title, text string) {
	if strings.TrimSpace(text) != "" {
		fmt.Fprintf(out.Out, "\n%s\n  %s\n", title, indentLines(text))
	}
}

func renderList(out *output.Writer, title string, items []string) {
	if len(items) == 0 {
		return
	}

	fmt.Fprintf(out.Out, "\n%s\n", title)

	for _, item := range items {
		fmt.Fprintf(out.Out, "  - %s\n", indentLines(item))
	}
}

// indentLines keeps the later lines of a value under its first one.
func indentLines(text string) string {
	return strings.ReplaceAll(strings.TrimSpace(text), "\n", "\n  ")
}
