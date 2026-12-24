package main

import (
	"context"
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/google/uuid"
	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
)

// deskAPI is the slice of the platform API the desk commands use, declared
// here for the same reason deploymentReader is.
type deskAPI interface {
	ListDesks(ctx context.Context, orgID string, limit int, cursor string) (*client.Page[client.DeskSummary], error)
	GetDesk(ctx context.Context, orgID, deskID string) (*client.Desk, error)
	StaffDesk(ctx context.Context, orgID, deskID string) (*client.Staffing, error)
	ListOwnStaffings(ctx context.Context, orgID string, limit int, cursor string) (*client.Page[client.Staffing], error)
	EndStaffing(ctx context.Context, orgID, deskID, staffingID string) (*client.Staffing, error)
	ListWork(
		ctx context.Context, orgID, deskID, phase string, limit int, cursor string,
	) (*client.Page[client.WorkRecord], error)
	TakeWork(ctx context.Context, orgID, deskID string, input client.TakeWorkInput) (*client.WorkRecord, error)
	EndWork(
		ctx context.Context, orgID, deskID, workID string, input *client.EndWorkInput,
	) (*client.WorkRecord, error)
}

const (
	// deskPageSize is how many desks one request asks for, the API's most.
	deskPageSize = 100

	// deskPhaseOpen is the phase of a desk that takes work.
	deskPhaseOpen = "OPEN"
)

func newDeskCmd() *cobra.Command {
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
		Args: groupArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}

	cmd.AddCommand(newDeskListCmd(), newDeskGetCmd(), newDeskStaffCmd(), newDeskLeaveCmd(), newDeskWorkCmd())

	return cmd
}

func newDeskListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List the organization's desks",
		Example: `  musher desk list
  musher desk list --json | jq -r '.[] | select(.readiness.ready) | .handle'`,
		Args:        noArgs,
		Annotations: calls("list_organizations", "list_desks"),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return withDesks(cmd, listDesks)
		},
	}
}

func newDeskGetCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "get <desk>",
		Short: "Get what a desk is for and what its staff do",
		Long: `Show a desk: its charter, its channels and what its staff must be able to reach.

Name the desk by its handle or its id.`,
		Example:     `  musher desk get product-engineering`,
		Args:        requireOneArg,
		Annotations: calls("list_organizations", "list_desks", "get_desk"),
		RunE: func(cmd *cobra.Command, args []string) error {
			return withDesks(cmd, func(ctx context.Context, api deskAPI, orgID string, out *output.Writer) error {
				return getDesk(ctx, api, orgID, args[0], out)
			})
		},
	}
}

func newDeskStaffCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "staff <desk>",
		Short: "Staff a desk as the account you are signed in with",
		Long: `Staff a desk, so that you can take work there.

You staff it as the account this CLI is signed in with; check which with
'musher auth status'. The desk has to be open and ready to staff. Staffing a
desk you staff already changes nothing.`,
		Example:     `  musher desk staff product-engineering`,
		Args:        requireOneArg,
		Annotations: calls("list_organizations", "list_desks", "get_desk", "list_own_desk_staffings", "staff_desk"),
		RunE: func(cmd *cobra.Command, args []string) error {
			return withDesks(cmd, func(ctx context.Context, api deskAPI, orgID string, out *output.Writer) error {
				return staffDesk(ctx, api, orgID, args[0], out)
			})
		},
	}
}

func newDeskLeaveCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "leave <desk>",
		Short: "Stop staffing a desk",
		Long: `Stop staffing a desk, so that you take no more work there.

You can still end the work you took. Staff the desk again to take more.`,
		Example:     `  musher desk leave product-engineering`,
		Args:        requireOneArg,
		Annotations: calls("list_organizations", "list_desks", "list_own_desk_staffings", "end_staffing"),
		RunE: func(cmd *cobra.Command, args []string) error {
			return withDesks(cmd, func(ctx context.Context, api deskAPI, orgID string, out *output.Writer) error {
				return leaveDesk(ctx, api, orgID, args[0], out)
			})
		},
	}
}

// withDesks runs action with a signed-in client and the active organization.
func withDesks(
	cmd *cobra.Command,
	action func(ctx context.Context, api deskAPI, orgID string, out *output.Writer) error,
) error {
	ctx := cmd.Context()

	api, err := requireAuthFromContext(ctx)
	if err != nil {
		return err
	}

	orgID, err := resolveOrgID(ctx, api)
	if err != nil {
		return err
	}

	return action(ctx, api, orgID, output.FromContext(ctx))
}

// allDesks reads every page of the organization's desks.
func allDesks(ctx context.Context, api deskAPI, orgID string) ([]client.DeskSummary, error) {
	desks := []client.DeskSummary{}
	cursor := ""

	for {
		page, err := api.ListDesks(ctx, orgID, deskPageSize, cursor)
		if err != nil {
			if isNotFound(err) {
				return nil, &clierrors.CLIError{
					Message: "This organization has no desks to show",
					Hint:    "Desks may not be turned on for it yet. Choose another with 'musher config set context.organization <handle>'",
					Code:    clierrors.ExitGeneral,
				}
			}

			return nil, apiFailure("Could not list desks", err)
		}

		desks = append(desks, page.Data...)

		// A cursor that does not move would read the same page for ever.
		if !page.Meta.HasMore || page.Meta.NextCursor == "" || page.Meta.NextCursor == cursor {
			return desks, nil
		}

		cursor = page.Meta.NextCursor
	}
}

// resolveDeskID turns what a person typed into a desk's id. An id is used as it
// is; anything else is a handle, which never changes.
func resolveDeskID(ctx context.Context, api deskAPI, orgID, wanted string) (string, error) {
	wanted = strings.TrimSpace(wanted)
	if _, err := uuid.Parse(wanted); err == nil {
		return wanted, nil
	}

	desks, err := allDesks(ctx, api, orgID)
	if err != nil {
		return "", err
	}

	for index := range desks {
		if strings.EqualFold(desks[index].Handle, wanted) {
			return desks[index].ID, nil
		}
	}

	return "", noSuchDesk(wanted)
}

func noSuchDesk(wanted string) error {
	return &clierrors.CLIError{
		Message: "No desk with the handle or id " + wanted,
		Hint:    "See what exists with 'musher desk list'",
		Code:    clierrors.ExitGeneral,
	}
}

func listDesks(ctx context.Context, api deskAPI, orgID string, out *output.Writer) error {
	desks, err := allDesks(ctx, api, orgID)
	if err != nil {
		return err
	}

	if out.JSON {
		return writeJSONLine(out, desks)
	}

	if len(desks) == 0 {
		out.Muted("No desks yet. Create one in the Console, under Desks.")

		return nil
	}

	writer := tabwriter.NewWriter(out.Out, 0, 0, 2, ' ', 0)

	fmt.Fprintln(writer, "HANDLE\tNAME\tSTATE\tPURPOSE")

	for index := range desks {
		desk := &desks[index]
		fmt.Fprintf(writer, "%s\t%s\t%s\t%s\n",
			desk.Handle, desk.Name, deskState(desk.Phase, desk.Readiness), orDash(desk.Purpose))
	}

	_ = writer.Flush() //nolint:errcheck // a failed stdout flush is reported by the shell, not by us

	return nil
}

// deskState says in a few words whether a desk can be staffed.
func deskState(phase string, readiness client.DeskReadiness) string {
	switch {
	case phase != deskPhaseOpen:
		return strings.ToLower(orDash(phase))
	case readiness.Ready:
		return "ready to staff"
	default:
		return "setting up"
	}
}

func getDesk(ctx context.Context, api deskAPI, orgID, wanted string, out *output.Writer) error {
	deskID, err := resolveDeskID(ctx, api, orgID, wanted)
	if err != nil {
		return err
	}

	desk, err := api.GetDesk(ctx, orgID, deskID)
	if err != nil {
		if isNotFound(err) {
			return noSuchDesk(wanted)
		}

		return apiFailure("Could not read the desk", err)
	}

	if out.JSON {
		return writeJSONLine(out, desk)
	}

	renderDesk(out, desk)

	return nil
}

// renderDesk writes a desk to stdout as plain text, for a person or an agent to
// read.
func renderDesk(out *output.Writer, desk *client.Desk) {
	fmt.Fprintf(out.Out, "%s (%s), %s\n", desk.Name, desk.Handle, deskState(desk.Phase, desk.Readiness))

	if desk.Purpose != "" {
		fmt.Fprintln(out.Out, desk.Purpose)
	}

	if len(desk.Readiness.Missing) > 0 {
		fmt.Fprintf(out.Out, "Not ready to staff: %s.\n", strings.Join(deskGaps(desk.Readiness.Missing), ", and "))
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
		fmt.Fprintf(out.Out, "  - %s, %s: %s\n", need.System, need.Resource, strings.Join(need.Needs, ", "))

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

func staffDesk(ctx context.Context, api deskAPI, orgID, wanted string, out *output.Writer) error {
	deskID, err := resolveDeskID(ctx, api, orgID, wanted)
	if err != nil {
		return err
	}

	staffing, err := api.StaffDesk(ctx, orgID, deskID)
	if err != nil {
		if isNotFound(err) {
			return noSuchDesk(wanted)
		}

		// The API answers 409 to someone who staffs the desk already, which is
		// what they asked for.
		if client.ProblemOf(err).Slug() == client.SlugResourceConflict {
			return alreadyStaffed(ctx, api, orgID, deskID, wanted, out)
		}

		if client.ProblemOf(err).Slug() == client.SlugDeskNotReady {
			return notReady(ctx, api, orgID, deskID, wanted, err)
		}

		return apiFailure("Could not staff the desk", err)
	}

	if out.JSON {
		return writeJSONLine(out, staffing)
	}

	out.Success("You staff %s", wanted)
	out.Info("Read what it is for with 'musher desk get %s'", wanted)

	return nil
}

// notReady says what a desk lacks before anyone can staff it, and where to give
// it. Confirming what staff can reach is a person's to do, in the Console.
func notReady(ctx context.Context, api deskAPI, orgID, deskID, wanted string, cause error) error {
	failure := &clierrors.CLIError{
		Message: "The desk " + wanted + " is not ready to staff",
		Hint:    "Finish setting it up in the Console, under Desks",
		Code:    clierrors.ExitConflict,
		Cause:   cause,
	}

	desk, err := api.GetDesk(ctx, orgID, deskID)
	if err != nil || len(desk.Readiness.Missing) == 0 {
		return failure
	}

	failure.Message += ": " + strings.Join(deskGaps(desk.Readiness.Missing), ", and ")
	failure.Cause = nil

	if desk.ConsoleURL != "" {
		failure.Hint = "Finish setting it up at " + desk.ConsoleURL
	}

	return failure
}

// deskGaps says in plain words what a desk lacks. One this CLI does not know is
// said as the platform names it.
func deskGaps(missing []string) []string {
	gaps := make([]string, len(missing))

	for index, gap := range missing {
		switch gap {
		case "MISSION":
			gaps[index] = "it does not say why the work matters"
		case "ACCESS_REQUIREMENTS":
			gaps[index] = "a person has yet to confirm what its staff must be able to reach"
		default:
			gaps[index] = "it lacks " + strings.ToLower(strings.ReplaceAll(gap, "_", " "))
		}
	}

	return gaps
}

// alreadyStaffed answers a second staffing with the one that stands.
func alreadyStaffed(ctx context.Context, api deskAPI, orgID, deskID, wanted string, out *output.Writer) error {
	staffing, err := ownStaffing(ctx, api, orgID, deskID)
	if err != nil {
		return err
	}

	if staffing == nil {
		return noStaffing(wanted)
	}

	if out.JSON {
		return writeJSONLine(out, staffing)
	}

	out.Success("You staff %s already", wanted)

	return nil
}

// ownStaffing is the caller's active staffing of the desk, or nil.
func ownStaffing(ctx context.Context, api deskAPI, orgID, deskID string) (*client.Staffing, error) {
	cursor := ""

	for {
		page, err := api.ListOwnStaffings(ctx, orgID, deskPageSize, cursor)
		if err != nil {
			return nil, apiFailure("Could not read which desks you staff", err)
		}

		for index := range page.Data {
			if page.Data[index].DeskID == deskID {
				return &page.Data[index], nil
			}
		}

		if !page.Meta.HasMore || page.Meta.NextCursor == "" || page.Meta.NextCursor == cursor {
			return nil, nil //nolint:nilnil // staffing no such desk is an answer, not a failure
		}

		cursor = page.Meta.NextCursor
	}
}

func noStaffing(wanted string) error {
	return &clierrors.CLIError{
		Message: "You do not staff the desk " + wanted,
		Hint:    "Staff it with 'musher desk staff " + wanted + "'",
		Code:    clierrors.ExitGeneral,
	}
}

func leaveDesk(ctx context.Context, api deskAPI, orgID, wanted string, out *output.Writer) error {
	deskID, err := resolveDeskID(ctx, api, orgID, wanted)
	if err != nil {
		return err
	}

	staffing, err := ownStaffing(ctx, api, orgID, deskID)
	if err != nil {
		return err
	}

	if staffing == nil {
		return noStaffing(wanted)
	}

	ended, err := api.EndStaffing(ctx, orgID, deskID, staffing.ID)
	if err != nil {
		return apiFailure("Could not leave the desk", err)
	}

	if out.JSON {
		return writeJSONLine(out, ended)
	}

	out.Success("You no longer staff %s", wanted)

	return nil
}
