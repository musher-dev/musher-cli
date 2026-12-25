package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/platform"
)

func newDeskWorkCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "work",
		Short: "List, get, take and end work at a desk",
		Long: `List the work at a desk, take a piece of it, and say how it ended.

What a record says is what whoever took the work reported. Musher does not
check it.`,
		Args: groupArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}

	cmd.AddCommand(newDeskWorkListCmd(), newDeskWorkGetCmd(), newDeskWorkTakeCmd(), newDeskWorkEndCmd())

	return cmd
}

// addDeskFlag names the desk whose work a command is about.
func addDeskFlag(set *pflag.FlagSet, desk *string) {
	set.StringVar(desk, "desk", "", "Desk the work is at, by handle, name or id (required)")
}

// needFlag refuses a blank value of a flag that verb cannot do without.
func needFlag(name, value, verb string) error {
	if strings.TrimSpace(value) != "" {
		return nil
	}

	return usageFailure("--"+name+" is needed to "+verb+" work", "See 'musher desk work "+verb+" --help'")
}

func newDeskWorkListCmd() *cobra.Command {
	var desk, phase, wire string

	return newListCmd(&listSpec[client.WorkRecord]{
		Use:   "list",
		Short: "List a desk's work, in progress first",
		Example: `  musher desk work list --desk product-engineering
  musher desk work list --desk product-engineering --phase in-progress --json`,
		Operations: []string{"list_organizations", "list_desks", "list_work"},
		Flags: func(set *pflag.FlagSet) {
			addDeskFlag(set, &desk)
			set.StringVar(&phase, "phase", "", "Only work that is shaping, shaped, in-progress, done or unfinished")
		},
		Check: func() error {
			if err := needFlag("desk", desk, "list"); err != nil {
				return err
			}

			word, err := wireWord("--phase", phase, client.WorkShaping, client.WorkShaped, client.WorkInProgress, client.WorkDone, client.WorkUnfinished)
			wire = word

			return err
		},
		Things: "records of work",
		Empty:  "No work to show.",
		Columns: []column[client.WorkRecord]{
			{Title: "ID", Value: func(r *client.WorkRecord) string { return r.ID }},
			{Title: "STATE", Value: workState},
			{Title: "TAKEN", Value: func(r *client.WorkRecord) string { return relativeAge(r.TakenAt.Time, time.Now()) }},
			{Title: "TITLE", Value: func(r *client.WorkRecord) string { return r.Title }},
		},
		Fetch: func(ctx context.Context, c *call, page platform.PageInput) (*client.Page[client.WorkRecord], error) {
			return c.ListWork(ctx, platform.ListWorkInput{PageInput: page, Desk: desk, Phase: wire})
		},
	})
}

func newDeskWorkGetCmd() *cobra.Command {
	var desk string

	return newGetCmd(&getSpec[*client.WorkRecord]{
		Use:        "get <work-id>",
		Short:      "Get a piece of work and its checks",
		Example:    `  musher desk work get 01a2… --desk product-engineering`,
		Operations: []string{"list_organizations", "list_desks", "get_work"},
		Flags:      func(set *pflag.FlagSet) { addDeskFlag(set, &desk) },
		Check:      func() error { return needFlag("desk", desk, "get") },
		Fetch: func(ctx context.Context, c *call) (*client.WorkRecord, error) {
			return c.GetWork(ctx, desk, c.Name)
		},
		Text: renderWork,
	})
}

func renderWork(out *output.Writer, record *client.WorkRecord) {
	fmt.Fprintf(out.Out, "%s, %s\n", record.Title, workState(record))

	for _, link := range record.Links {
		fmt.Fprintf(out.Out, "  %s: %s\n", link.Label, link.Address)
	}

	if record.Checks == nil {
		return
	}

	if len(record.Checks) == 0 {
		fmt.Fprintln(out.Out, "\nNo checks yet. It cannot end as done without one.")

		return
	}

	fmt.Fprintln(out.Out, "\nDone when, as its staff report it")

	for index := range record.Checks {
		check := &record.Checks[index]
		fmt.Fprintf(out.Out, "  - %s: %s\n    id: %s\n", plainWord(check.Status), check.Sentence, check.ID)

		for _, line := range []struct{ label, value string }{
			{"how it was checked", check.HowChecked}, {"see", check.EvidenceLink}, {"dropped because", check.DroppedBecause},
		} {
			if line.value != "" {
				fmt.Fprintf(out.Out, "    %s: %s\n", line.label, line.value)
			}
		}
	}
}

func newDeskWorkTakeCmd() *cobra.Command {
	var (
		desk  string
		input client.TakeWorkInput
	)

	return newActionCmd(&actionSpec[*client.WorkRecord]{
		Use:   "take",
		Short: "Take a piece of work at a desk you staff",
		Long: `Record that you took a piece of work, and print its id on stdout.

--link is where the work lives, such as the issue it answers. Say when the work
is done with 'musher desk work-check add'.`,
		Example: `  musher desk work take --desk product-engineering \
    --title "Keep filters when switching tabs" --link https://github.com/acme/app/issues/12`,
		Operations: []string{"list_organizations", "list_desks", "take_work"},
		Flags: func(set *pflag.FlagSet) {
			addDeskFlag(set, &desk)
			set.StringVar(&input.Title, "title", "", "What the work is, in one line")
			set.StringVar(&input.WorkLink, "link", "", "URL of where the work lives")
		},
		Check: func() error {
			for _, flag := range []struct{ name, value string }{
				{"desk", desk}, {"title", input.Title},
			} {
				if err := needFlag(flag.name, flag.value, "take"); err != nil {
					return err
				}
			}

			return nil
		},
		Run: func(ctx context.Context, c *call) (*client.WorkRecord, error) { return c.TakeWork(ctx, desk, input) },
		Text: func(out *output.Writer, record *client.WorkRecord) {
			out.Success("Took %s", record.Title)
			fmt.Fprintln(out.Out, record.ID)
		},
	})
}

// endFlags holds the parsed command line for `musher desk work end`.
type endFlags struct {
	desk       string
	done       bool
	unfinished string
	summary    string
	links      []string
}

func newDeskWorkEndCmd() *cobra.Command {
	var input *client.EndWorkInput

	flags := &endFlags{}

	return newActionCmd(&actionSpec[*client.WorkRecord]{
		Use:   "end <work-id>",
		Short: "Say how a piece of work you took ended",
		Long: `End a piece of work you took. It cannot be changed afterwards.

Say --done, or --unfinished with the reason: blocked, handed-back or dropped.

--done needs at least one check, and none open: see 'musher desk work-check'.`,
		Example: `  musher desk work end 01a2… --desk product-engineering --done \
    --summary "Filters stay when you switch tabs" --result https://github.com/acme/app/pull/14
  musher desk work end 01a2… --desk product-engineering --unfinished blocked \
    --summary "No access to staging"`,
		Operations: []string{"list_organizations", "list_desks", "end_work"},
		Flags: func(set *pflag.FlagSet) {
			addDeskFlag(set, &flags.desk)
			set.BoolVar(&flags.done, "done", false, "The work is done, with every check met or dropped")
			set.StringVar(&flags.unfinished, "unfinished", "", "Why it ended unfinished: blocked, handed-back or dropped")
			set.StringVar(&flags.summary, "summary", "", "What came of it, up to 2,000 characters")
			set.StringArrayVar(&flags.links, "result", nil, "URL of something the work produced; repeat for more, up to ten")
		},
		Check: func() error {
			if err := needFlag("desk", flags.desk, "end"); err != nil {
				return err
			}

			parsed, err := flags.input()
			input = parsed

			return err
		},
		Run: func(ctx context.Context, c *call) (*client.WorkRecord, error) {
			return c.EndWork(ctx, flags.desk, c.Name, input)
		},
		Text: func(out *output.Writer, record *client.WorkRecord) {
			out.Success("Ended %s: %s", record.Title, workState(record))
		},
	})
}

// input turns the flags into what the API takes.
func (f *endFlags) input() (*client.EndWorkInput, error) {
	if f.done == (f.unfinished != "") {
		return nil, usageFailure(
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

	return "", usageFailure(flag+" does not take "+typed, "Use one of: "+strings.Join(words, ", "))
}

// plainWord is an API word as the command line spells it.
func plainWord(wire string) string {
	return strings.ToLower(strings.ReplaceAll(wire, "_", "-"))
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
