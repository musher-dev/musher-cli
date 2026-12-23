package main

import (
	"context"
	"errors"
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

A desk is a standing area of work in an organization: what it is for, the kinds
of work it takes, and what that work has to reach. Whoever is signed in is the
one who staffs it, so an agent works from a desk by running these commands
under the account it is signed in with.`,
		Example: `  musher desk list
  musher desk show product-engineering
  musher desk staff product-engineering
  musher desk work take product-engineering --kind bug-fix \
    --title "Keep filters when switching tabs" --link https://github.com/acme/app/issues/12`,
	}

	cmd.AddCommand(newDeskListCmd(), newDeskShowCmd(), newDeskStaffCmd(), newDeskWorkCmd())

	return cmd
}

func newDeskListCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List the organization's desks",
		Example: `  musher desk list
  musher desk list --json | jq -r '.[] | select(.readiness.ready) | .handle'`,
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return withDesks(cmd, func(ctx context.Context, api deskAPI, orgID string, out *output.Writer) error {
				return listDesks(ctx, api, orgID, out)
			})
		},
	}
}

func newDeskShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show <desk>",
		Short: "Show what a desk is for and the work it takes",
		Long: `Show a desk: its charter, its kinds of work and what the work has to reach.

Name the desk by its handle or its id.`,
		Example: `  musher desk show product-engineering`,
		Args:    requireOneArg,
		RunE: func(cmd *cobra.Command, args []string) error {
			return withDesks(cmd, func(ctx context.Context, api deskAPI, orgID string, out *output.Writer) error {
				return showDesk(ctx, api, orgID, args[0], out)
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
'musher auth status'. The desk has to be open and ready to staff.`,
		Example: `  musher desk staff product-engineering`,
		Args:    requireOneArg,
		RunE: func(cmd *cobra.Command, args []string) error {
			return withDesks(cmd, func(ctx context.Context, api deskAPI, orgID string, out *output.Writer) error {
				return staffDesk(ctx, api, orgID, args[0], out)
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

// isNotFound reports whether the platform answered 404.
func isNotFound(err error) bool {
	var statusErr *client.HTTPStatusError

	return errors.As(err, &statusErr) && statusErr.Status == statusNotFound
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

func showDesk(ctx context.Context, api deskAPI, orgID, wanted string, out *output.Writer) error {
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

	if desk.Charter.Mission != "" {
		fmt.Fprintf(out.Out, "\nMission\n  %s\n", indentLines(desk.Charter.Mission))
	}

	renderList(out, "Owns", desk.Charter.Owns)
	renderList(out, "Does not own", desk.Charter.DoesNotOwn)
	renderList(out, "Priorities", desk.Charter.Priorities)
	renderList(out, "Never", desk.Charter.Never)
	renderList(out, "Stops and asks", desk.Charter.StopsAndAsks)

	if len(desk.KindsOfWork) > 0 {
		fmt.Fprintln(out.Out, "\nKinds of work")
	}

	for index := range desk.KindsOfWork {
		renderKindOfWork(out, &desk.KindsOfWork[index])
	}

	if len(desk.AccessRequirements) > 0 {
		fmt.Fprintln(out.Out, "\nHas to reach")
	}

	for index := range desk.AccessRequirements {
		need := &desk.AccessRequirements[index]
		fmt.Fprintf(out.Out, "  - %s, %s: %s\n", need.System, need.Resource, strings.Join(need.Needs, ", "))

		if len(need.AsksFirst) > 0 {
			fmt.Fprintf(out.Out, "    asks first: %s\n", strings.Join(need.AsksFirst, ", "))
		}
	}
}

func renderKindOfWork(out *output.Writer, kind *client.KindOfWork) {
	fmt.Fprintf(out.Out, "  %s: %s\n", kind.WorkKey, kind.Name)

	comesIn := kind.Intake.System + ", " + kind.Intake.Occurrence
	if kind.Intake.OnlyWhen != "" {
		comesIn += ", only when " + kind.Intake.OnlyWhen
	}

	fmt.Fprintf(out.Out, "    comes in: %s\n", comesIn)
	fmt.Fprintf(out.Out, "    goes out: %s\n", kind.Result.Deliverable)
	fmt.Fprintf(out.Out, "    done when: %s\n", kind.Result.DoneWhen)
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
	return strings.ReplaceAll(strings.TrimSpace(text), "\n", "\n    ")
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

		return apiFailure("Could not staff the desk", err)
	}

	if out.JSON {
		return writeJSONLine(out, staffing)
	}

	out.Success("You staff %s", wanted)
	out.Info("Read what it is for with 'musher desk show %s'", wanted)

	return nil
}
