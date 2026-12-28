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
		Long: `List the work on a desk's worklist, take a piece of it, and say how it ended.

What the worklist says is what the desk's staff reported. Musher does not check
it.`,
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

	return newListCmd(&listSpec[platform.WorkRecord]{
		Use:   "list",
		Short: "List the work taken at a desk, in progress first",
		Long: `List the work that somebody took at a desk: what is in progress, in the order of the
desk's worklist, and then what has ended, the last ended first.

Work on the worklist that nobody holds is listed with --phase backlog, before it is
shaped, and --phase ready, after.`,
		Example: `  musher desk work list --desk product-engineering
  musher desk work list --desk product-engineering --phase in-progress --json`,
		Operations: []string{"list_organizations", "list_desks", "list_work_items"},
		Flags: func(set *pflag.FlagSet) {
			addDeskFlag(set, &desk)
			set.StringVar(&phase, "phase", "", "Only work that is backlog, ready, in-progress, done or unfinished")
		},
		Check: func() error {
			if err := needFlag("desk", desk, "list"); err != nil {
				return err
			}

			word, err := wireWord("--phase", phase,
				client.WorkBacklog, client.WorkReady, platform.WorkInProgress, platform.WorkDone, platform.WorkUnfinished)
			wire = word

			return err
		},
		Things: "records of work",
		Empty:  "No work to show.",
		Columns: []column[platform.WorkRecord]{
			{Title: "ID", Value: func(r *platform.WorkRecord) string { return r.ID }},
			{Title: "REF", Value: func(r *platform.WorkRecord) string { return r.Ref }},
			{Title: "STATE", Value: workState},
			{Title: "TAKEN", Value: takenAge},
			{Title: "TITLE", Value: func(r *platform.WorkRecord) string { return oneLine(r.Title) }},
		},
		Fetch: func(ctx context.Context, c *call, page platform.PageInput) (*client.Page[platform.WorkRecord], error) {
			return c.ListWork(ctx, platform.ListWorkInput{PageInput: page, Desk: desk, Phase: wire})
		},
	})
}

func newDeskWorkGetCmd() *cobra.Command {
	var desk string

	return newGetCmd(&getSpec[*client.WorkItem]{
		Use:   "get <work-id>",
		Short: "Get a piece of a desk's work and its checks",
		Long: `Get a piece of work by its id or its ref: what it is, where it stands, and the checks
that say when it is done.

--json prints these with the worklist's own names, which are not those of list.`,
		Example:    `  musher desk work get w-7k3f --desk product-engineering`,
		Operations: []string{"list_organizations", "list_desks", "list_work_items", "get_work_item"},
		Flags:      func(set *pflag.FlagSet) { addDeskFlag(set, &desk) },
		Check:      func() error { return needFlag("desk", desk, "get") },
		Fetch:      func(ctx context.Context, c *call) (*client.WorkItem, error) { return c.GetWork(ctx, desk, c.Name) },
		Text:       renderDeskWork,
	})
}

// renderDeskWork writes an item to stdout. Its text may come from a stranger.
func renderDeskWork(out *output.Writer, item *client.WorkItem) {
	record := platform.WorkRecordOf(item)

	fmt.Fprintf(out.Out, "%s, %s\n%s\n", item.Ref, workState(record), oneLine(item.Title))

	renderText(out, "What will be different", paragraph(item.Summary))
	renderText(out, "Where it stands", paragraph(item.Standing))

	checks := make([]string, len(item.Checks))
	for index := range item.Checks {
		check := &item.Checks[index]
		checks[index] = phrase(check.State) + ": " + oneLine(check.Sentence)

		for _, said := range []string{check.Evidence, check.EvidenceLink, check.Reason} {
			if said != "" {
				checks[index] += "\n  " + oneLine(said)
			}
		}
	}

	renderList(out, "Done when", checks)

	blocks := make([]string, len(item.Blocks))
	for index := range item.Blocks {
		block := &item.Blocks[index]
		blocks[index] = strings.TrimSpace(oneLine(block.Note) + " " + oneLine(block.Link+" "+block.Item))
	}

	renderList(out, "Waits for", blocks)

	links := make([]string, len(item.Links))
	for index, link := range item.Links {
		links[index] = oneLine(link.Link)
		if link.Label != "" {
			links[index] = oneLine(link.Label) + ": " + links[index]
		}
	}

	renderList(out, "Links", links)
	renderText(out, "Notes", paragraph(item.Notes))
	renderText(out, "What came of it", paragraph(record.Summary))
}

func newDeskWorkTakeCmd() *cobra.Command {
	var (
		desk  string
		input platform.TakeWorkInput
	)

	return newActionCmd(&actionSpec[*platform.WorkRecord]{
		Use:   "take",
		Short: "Take a piece of work at a desk you staff",
		Long: `Record that you took a piece of work, and print its id on stdout.

--link is where the work lives, such as the issue it answers. It has to be https.

An open item of the worklist with this title and link is taken as it is. If there
is none, one is added. So running the same command again takes nothing twice.

A platform API before 52.0.0 has no worklists. There, every run records the work once
more.`,
		Example: `  musher desk work take --desk product-engineering \
    --title "Keep filters when switching tabs" --link https://github.com/acme/app/issues/12`,
		Operations: []string{
			"list_organizations", "list_desks", "list_work_items", "add_work_item", "take_work_item",
		},
		Flags: func(set *pflag.FlagSet) {
			addDeskFlag(set, &desk)
			set.StringVar(&input.Title, "title", "", "What the work is, in one line")
			set.StringVar(&input.WorkLink, "link", "", "https URL of where the work lives")
		},
		Check: func() error {
			for _, flag := range []struct{ name, value string }{
				{"desk", desk}, {"title", input.Title}, {"link", input.WorkLink},
			} {
				if err := needFlag(flag.name, flag.value, "take"); err != nil {
					return err
				}
			}

			return needHTTPS("--link", input.WorkLink)
		},
		Run: func(ctx context.Context, c *call) (*platform.WorkRecord, error) { return c.TakeWork(ctx, desk, input) },
		Text: func(out *output.Writer, record *platform.WorkRecord) {
			out.Success("Took %s", oneLine(record.Title))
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
	var input *platform.EndWorkInput

	flags := &endFlags{}

	return newActionCmd(&actionSpec[*platform.WorkRecord]{
		Use:   "end <work-id>",
		Short: "Say how a piece of work you took ended",
		Long: `End a piece of work you took. It cannot be changed afterwards.

Say --done, or --unfinished with the reason: blocked, handed-back or dropped. Work
that has an open check cannot end as --done. Name the work by its id or its ref.

On the worklist, --done closes the item as COMPLETED, handed-back as HANDED_OFF, and
blocked and dropped as NOT_PLANNED. The links of --result join the item's own.`,
		Example: `  musher desk work end 01a2… --desk product-engineering --done \
    --summary "Filters stay when you switch tabs" --result https://github.com/acme/app/pull/14
  musher desk work end 01a2… --desk product-engineering --unfinished blocked \
    --summary "No access to staging"`,
		Operations: []string{
			"list_organizations", "list_desks", "list_work_items", "get_work_item", "take_work_item",
			"describe_work_item", "close_work_item",
		},
		Flags: func(set *pflag.FlagSet) {
			addDeskFlag(set, &flags.desk)
			set.BoolVar(&flags.done, "done", false, "The work is done")
			set.StringVar(&flags.unfinished, "unfinished", "", "Why it ended unfinished: blocked, handed-back or dropped")
			set.StringVar(&flags.summary, "summary", "", "What came of it, up to 2,000 characters, or 1,985 with --unfinished blocked")
			set.StringArrayVar(&flags.links, "result", nil, "https URL of something the work produced; repeat for more")
		},
		Check: func() error {
			if err := needFlag("desk", flags.desk, "end"); err != nil {
				return err
			}

			parsed, err := flags.input()
			input = parsed

			return err
		},
		Run: func(ctx context.Context, c *call) (*platform.WorkRecord, error) {
			return c.EndWork(ctx, flags.desk, c.Name, input)
		},
		Text: func(out *output.Writer, record *platform.WorkRecord) {
			out.Success("Ended %s: %s", oneLine(record.Title), workState(record))
		},
	})
}

// input turns the flags into what the API takes.
func (f *endFlags) input() (*platform.EndWorkInput, error) {
	if f.done == (f.unfinished != "") {
		return nil, usageFailure(
			"Say how the work ended: --done, or --unfinished with a reason",
			"The reasons are blocked, handed-back and dropped")
	}

	for _, link := range f.links {
		if err := needHTTPS("--result", link); err != nil {
			return nil, err
		}
	}

	input := &platform.EndWorkInput{EndsAs: platform.WorkDone, Summary: f.summary, ResultLinks: f.links}
	if f.done {
		return validEnd(input)
	}

	reason, err := wireWord("--unfinished", f.unfinished,
		platform.UnfinishedBlocked, platform.UnfinishedHandedBack, platform.UnfinishedDropped)
	if err != nil {
		return nil, err
	}

	input.EndsAs, input.UnfinishedReason = platform.WorkUnfinished, reason

	return validEnd(input)
}

func validEnd(input *platform.EndWorkInput) (*platform.EndWorkInput, error) {
	if err := input.Validate(); err != nil {
		return nil, err //nolint:wrapcheck // it says what to change
	}

	return input, nil
}

// needHTTPS refuses a link that a worklist does not take.
func needHTTPS(flag, link string) error {
	if strings.HasPrefix(strings.TrimSpace(link), "https://") {
		return nil
	}

	return usageFailure(flag+" has to be an https URL, and "+link+" is not", "A desk's worklist takes no other links")
}

// takenAge is how long ago work was first taken, or "" for work nobody has taken.
func takenAge(record *platform.WorkRecord) string {
	if record.TakenAt.IsZero() {
		return ""
	}

	return relativeAge(record.TakenAt.Time, time.Now())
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
func workState(record *platform.WorkRecord) string {
	state := strings.ReplaceAll(plainWord(record.Phase), "-", " ")
	if record.UnfinishedReason == "" {
		return state
	}

	return state + ", " + strings.ReplaceAll(plainWord(record.UnfinishedReason), "-", " ")
}
