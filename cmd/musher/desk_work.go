package main

import (
	"context"
	"fmt"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
)

// workPageSize is how much work one `musher desk work list` shows.
const workPageSize = 20

func newDeskWorkCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "work",
		Short: "List, take and end work at a desk",
		Long: `List the work at a desk, take a piece of it, and say how it ended.

What a record says is what whoever took the work reported. Musher does not
check it.`,
	}

	cmd.AddCommand(newDeskWorkListCmd(), newDeskWorkTakeCmd(), newDeskWorkEndCmd())

	return cmd
}

func newDeskWorkListCmd() *cobra.Command {
	var (
		phase string
		limit int
	)

	cmd := &cobra.Command{
		Use:     "list <desk>",
		Aliases: []string{"ls"},
		Short:   "List a desk's work, in progress first",
		Example: `  musher desk work list product-engineering
  musher desk work list product-engineering --phase in-progress --json`,
		Args: requireOneArg,
		RunE: func(cmd *cobra.Command, args []string) error {
			wire, err := wireWord("--phase", phase, client.WorkInProgress, client.WorkDone, client.WorkUnfinished)
			if err != nil {
				return err
			}

			return withDesks(cmd, func(ctx context.Context, api deskAPI, orgID string, out *output.Writer) error {
				return listWork(ctx, api, orgID, args[0], wire, limit, out)
			})
		},
	}

	cmd.Flags().StringVar(&phase, "phase", "", "Only work that is in-progress, done or unfinished")
	cmd.Flags().IntVar(&limit, "limit", workPageSize, "Maximum number of records to show, up to 100")

	return cmd
}

func newDeskWorkTakeCmd() *cobra.Command {
	var input client.TakeWorkInput

	cmd := &cobra.Command{
		Use:   "take <desk>",
		Short: "Take a piece of work at a desk you staff",
		Long: `Record that you took a piece of work, and print its id on stdout.

--kind is the key of one of the desk's kinds of work, as 'musher desk show'
prints it. --link is where the work lives, such as the issue it answers.`,
		Example: `  musher desk work take product-engineering --kind bug-fix \
    --title "Keep filters when switching tabs" --link https://github.com/acme/app/issues/12`,
		Args: requireOneArg,
		RunE: func(cmd *cobra.Command, args []string) error {
			for _, flag := range []struct{ name, value string }{
				{"--kind", input.WorkKey}, {"--title", input.Title}, {"--link", input.WorkLink},
			} {
				if strings.TrimSpace(flag.value) == "" {
					return usageError(flag.name+" is needed to take work", "See 'musher desk work take --help'")
				}
			}

			return withDesks(cmd, func(ctx context.Context, api deskAPI, orgID string, out *output.Writer) error {
				return takeWork(ctx, api, orgID, args[0], input, out)
			})
		},
	}

	cmd.Flags().StringVar(&input.WorkKey, "kind", "", "Key of the kind of work it is")
	cmd.Flags().StringVar(&input.Title, "title", "", "What the work is, in one line")
	cmd.Flags().StringVar(&input.WorkLink, "link", "", "URL of where the work lives")

	return cmd
}

// endFlags holds the parsed command line for `musher desk work end`.
type endFlags struct {
	done       bool
	unfinished string
	summary    string
	links      []string
}

func newDeskWorkEndCmd() *cobra.Command {
	flags := &endFlags{}

	cmd := &cobra.Command{
		Use:   "end <desk> <work-id>",
		Short: "Say how a piece of work you took ended",
		Long: `End a piece of work you took. It cannot be changed afterwards.

Say --done, or --unfinished with the reason: blocked, handed-back or dropped.`,
		Example: `  musher desk work end product-engineering 01a2… --done \
    --summary "Filters stay when you switch tabs" --result https://github.com/acme/app/pull/14
  musher desk work end product-engineering 01a2… --unfinished blocked --summary "No access to staging"`,
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) != 2 {
				return usageError(
					fmt.Sprintf("'%s' needs a desk and a work id", cmd.CommandPath()), "Usage: "+cmd.UseLine())
			}

			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			input, err := flags.input()
			if err != nil {
				return err
			}

			return withDesks(cmd, func(ctx context.Context, api deskAPI, orgID string, out *output.Writer) error {
				return endWork(ctx, api, orgID, args[0], args[1], input, out)
			})
		},
	}

	cmd.Flags().BoolVar(&flags.done, "done", false, "The work is done")
	cmd.Flags().StringVar(&flags.unfinished, "unfinished", "", "Why it ended unfinished: blocked, handed-back or dropped")
	cmd.Flags().StringVar(&flags.summary, "summary", "", "What came of it, up to 2,000 characters")
	cmd.Flags().StringArrayVar(&flags.links, "result", nil, "URL of something the work produced; repeat for more, up to ten")

	return cmd
}

// input turns the flags into what the API takes.
func (f *endFlags) input() (*client.EndWorkInput, error) {
	if f.done == (f.unfinished != "") {
		return nil, usageError(
			"Say how the work ended: --done, or --unfinished with a reason",
			"The reasons are blocked, handed-back and dropped")
	}

	input := &client.EndWorkInput{EndsAs: client.WorkDone, Summary: f.summary, ResultLinks: f.links}
	if f.done {
		return input, nil
	}

	reason, err := wireWord("--unfinished", f.unfinished, "BLOCKED", "HANDED_BACK", "DROPPED")
	if err != nil {
		return nil, err
	}

	input.EndsAs, input.UnfinishedReason = client.WorkUnfinished, reason

	return input, nil
}

// wireWord turns a flag's word, such as "handed-back", into the API's. A blank
// one stays blank.
func wireWord(flag, typed string, allowed ...string) (string, error) {
	if typed == "" {
		return "", nil
	}

	wire := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(typed), "-", "_"))
	words := make([]string, 0, len(allowed))

	for _, word := range allowed {
		if wire == word {
			return word, nil
		}

		words = append(words, plainWord(word))
	}

	return "", usageError(flag+" does not take "+typed, "Use one of: "+strings.Join(words, ", "))
}

// plainWord is an API word as the command line spells it.
func plainWord(wire string) string {
	return strings.ToLower(strings.ReplaceAll(wire, "_", "-"))
}

func usageError(message, hint string) error {
	return &clierrors.CLIError{Message: message, Hint: hint, Code: clierrors.ExitUsage}
}

func listWork(
	ctx context.Context, api deskAPI, orgID, wanted, phase string, limit int, out *output.Writer,
) error {
	deskID, err := resolveDeskID(ctx, api, orgID, wanted)
	if err != nil {
		return err
	}

	page, err := api.ListWork(ctx, orgID, deskID, phase, limit, "")
	if err != nil {
		if isNotFound(err) {
			return noSuchDesk(wanted)
		}

		return apiFailure("Could not list the desk's work", err)
	}

	if out.JSON {
		return writeJSONLine(out, page.Data)
	}

	if len(page.Data) == 0 {
		out.Muted("No work to show.")

		return nil
	}

	renderWorkTable(out, page.Data, time.Now())

	if page.Meta.HasMore {
		out.Muted("There is more. Raise --limit to see it.")
	}

	return nil
}

func renderWorkTable(out *output.Writer, records []client.WorkRecord, now time.Time) {
	writer := tabwriter.NewWriter(out.Out, 0, 0, 2, ' ', 0)

	fmt.Fprintln(writer, "ID\tSTATE\tKIND\tTAKEN\tTITLE")

	for index := range records {
		record := &records[index]
		fmt.Fprintf(writer, "%s\t%s\t%s\t%s\t%s\n",
			record.ID, workState(record), orDash(record.KindOfWorkName),
			relativeAge(record.TakenAt.Time, now), record.Title)
	}

	_ = writer.Flush() //nolint:errcheck // a failed stdout flush is reported by the shell, not by us
}

// workState says where a piece of work stands, with the reason if it ended
// unfinished.
func workState(record *client.WorkRecord) string {
	state := strings.ReplaceAll(plainWord(record.Phase), "-", " ")
	if record.UnfinishedReason == "" {
		return state
	}

	return state + ", " + strings.ReplaceAll(plainWord(record.UnfinishedReason), "-", " ")
}

func takeWork(
	ctx context.Context, api deskAPI, orgID, wanted string, input client.TakeWorkInput, out *output.Writer,
) error {
	deskID, err := resolveDeskID(ctx, api, orgID, wanted)
	if err != nil {
		return err
	}

	record, err := api.TakeWork(ctx, orgID, deskID, input)
	if err != nil {
		if isNotFound(err) {
			return &clierrors.CLIError{
				Message: "You do not staff the desk " + wanted,
				Hint:    "Staff it with 'musher desk staff " + wanted + "'",
				Code:    clierrors.ExitGeneral,
				Cause:   err,
			}
		}

		return apiFailure("Could not take the work", err)
	}

	if out.JSON {
		return writeJSONLine(out, record)
	}

	out.Success("Took %s", record.Title)
	fmt.Fprintln(out.Out, record.ID)

	return nil
}

func endWork(
	ctx context.Context, api deskAPI, orgID, wanted, workID string, input *client.EndWorkInput, out *output.Writer,
) error {
	deskID, err := resolveDeskID(ctx, api, orgID, wanted)
	if err != nil {
		return err
	}

	record, err := api.EndWork(ctx, orgID, deskID, workID, input)
	if err != nil {
		if isNotFound(err) {
			return &clierrors.CLIError{
				Message: "You took no work with the id " + workID + " at " + wanted,
				Hint:    "See the desk's work with 'musher desk work list " + wanted + "'",
				Code:    clierrors.ExitGeneral,
				Cause:   err,
			}
		}

		return apiFailure("Could not end the work", err)
	}

	if out.JSON {
		return writeJSONLine(out, record)
	}

	out.Success("Ended %s: %s", record.Title, workState(record))

	return nil
}
