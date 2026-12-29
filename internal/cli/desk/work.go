package desk

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/cli/meta"
	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/platform"
	"github.com/musher-dev/musher-cli/internal/wording"
)

func newDeskWorkCmd(factory kit.Factory) *cobra.Command {
	return kit.NewNounCmd("work", "List, get, take, end and sync work at a desk",
		`List the work on a desk's worklist, take a piece of it, and say how it ended. An agent
that keeps the worklist on its own machine sends it with sync.

What the worklist says is what the desk's staff reported. Musher does not check
it.`,
		newDeskWorkListCmd(factory), newDeskWorkGetCmd(factory), newDeskWorkTakeCmd(factory), newDeskWorkEndCmd(factory),
		newDeskWorkSyncCmd(factory))
}

// addDeskFlag names the desk whose work a command is about.
func addDeskFlag(set *pflag.FlagSet, desk *string) {
	set.StringVar(desk, "desk", "", "Desk the work is at, by handle, name or id (required)")
}

// localFlag has a command read this machine's list and use nothing else.
const localFlag = "local"

// placeFlags say whose worklist a command reads, and where.
type placeFlags struct {
	desk  string
	local bool

	set *pflag.FlagSet
}

func (f *placeFlags) register(set *pflag.FlagSet) {
	f.set = set
	set.StringVar(&f.desk, "desk", "", "Desk the work is at, by handle, name or id (required without --local)")
	set.BoolVar(&f.local, localFlag, false, "Read this machine's list, claimed or not, signed out and offline")
}

// check refuses a blank desk, unless it was left out on this machine. A script whose
// variable is empty means one desk, and not all of them.
func (f *placeFlags) check(verb string) error {
	if f.local && !f.set.Changed("desk") {
		return nil
	}

	return needFlag("desk", f.desk, verb)
}

// needFlag refuses a blank value of a flag that verb cannot do without.
func needFlag(name, value, verb string) error {
	if strings.TrimSpace(value) != "" {
		return nil
	}

	return clierrors.UsageFailure("--"+name+" is needed to "+verb+" work", "See 'musher desk work "+verb+" --help'")
}

// workThings is what a list of work is a list of.
const workThings = "records of work"

// workColumns are what a table of work shows.
var workColumns = []kit.Column[platform.WorkRecord]{
	{Title: "ID", Value: func(r *platform.WorkRecord) string { return r.ID }},
	{Title: "REF", Value: func(r *platform.WorkRecord) string { return r.Ref }},
	{Title: "STATE", Value: workState},
	{Title: "TAKEN", Value: takenAge},
	{Title: "TITLE", Value: func(r *platform.WorkRecord) string { return wording.OneLine(r.Title) }},
}

// listFlags holds the parsed command line for `musher desk work list`.
type listFlags struct {
	placeFlags

	phase string
	watch bool
}

func (f *listFlags) register(set *pflag.FlagSet) {
	f.placeFlags.register(set)
	set.StringVar(&f.phase, "phase", "", "Only work that is backlog, ready, in-progress, done or unfinished")
	set.BoolVar(&f.watch, "watch", false, "With --local, keep the list on the screen and up to date, until Ctrl-C")
}

func (f *listFlags) check() error {
	if err := f.placeFlags.check("list"); err != nil {
		return err
	}

	if f.watch && !f.local {
		return clierrors.UsageFailure("--watch is for --local", "Add --local to watch the worklist of this machine")
	}

	word, err := meta.WireWord("--phase", f.phase,
		client.WorkBacklog, client.WorkReady, platform.WorkInProgress, platform.WorkDone, platform.WorkUnfinished)
	f.phase = word

	return err
}

func newDeskWorkListCmd(factory kit.Factory) *cobra.Command {
	var (
		flags listFlags
		here  *localList
		found listAnswer
	)

	return meta.OfflineWith(kit.NewListCmd(factory, &kit.ListSpec[platform.WorkRecord]{
		Use:   "list",
		Short: "List the work taken at a desk, in progress first",
		Long: `List the work that somebody took at a desk: what is in progress, in the order of the
desk's worklist, and then what has ended, the last ended first.

Work on the worklist that nobody holds is listed with --phase backlog, before it is
shaped, and --phase ready, after.

Where an agent keeps the desk's worklist on this machine and sends it to Musher, that
list is read, and nobody has to be signed in. Anywhere else it is Musher's. The answer
says which, when the two were last the same, and what was not sent.

--local reads this machine's list, whether or not Musher was ever told of it, and never
uses the network. It has what nobody took too, and shows what waits for a person first.
Leave out --desk to see every desk with a worklist here. Without --limit you get every
open item and the ten closed last, or with --phase done or unfinished the last 50.

With --json, summary is what came of the work. --local adds itemSummary, which is what
will be different once it is done.`,
		Example: `  musher desk work list --desk product-engineering
  musher desk work list --desk product-engineering --phase in-progress --json
  musher desk work list --local --watch
  musher desk work list --local --desk product-engineering --all --json`,
		Operations:   []string{"list_organizations", "list_desks", "get_desk", "list_work_items"},
		SignsInLater: true,
		Flags:        flags.register,
		Check:        flags.check,
		Things:       workThings,
		Empty:        noWork,
		Columns:      workColumns,
		Fetch: func(ctx context.Context, c *kit.Call, page platform.PageInput) (_ *client.Page[platform.WorkRecord], err error) {
			here = newLocalList(&flags, page)

			switch {
			case flags.watch: // Text reads it, again and again
				return &client.Page[platform.WorkRecord]{}, needTerminal(c.Out)
			case flags.local:
				found, err = here.read(ctx)
			default:
				found, err = listWork(ctx, factory.Service, platform.ListWorkInput{PageInput: page, Desk: flags.desk, Phase: flags.phase})
			}

			if err != nil {
				return nil, err
			}

			return found.records(), nil
		},
		Text: func(ctx context.Context, out *output.Writer) (bool, error) {
			if flags.watch {
				return true, Watch(ctx, out, "musher desk work list --local", here.text)
			}

			return found.show(out), nil
		},
		Answer: func() any { return found },
		After:  func(out *output.Writer) { found.say(out) },
	}), localFlag)
}

func newDeskWorkGetCmd(factory kit.Factory) *cobra.Command {
	var flags placeFlags

	return meta.OfflineWith(kit.NewGetCmd(factory, &kit.GetSpec[*workItem]{
		Use:   "get <work-id>",
		Short: "Get a piece of a desk's work and its checks",
		Long: `Get a piece of work by its id or its ref: what it is, where it stands, and the checks
that say when it is done. It is read from this machine where an agent keeps the
desk's worklist here, as in list. --local reads it from here in any case, with where it
came from and what was done to it, and needs --desk only when two desks have the ref.

--json prints these with the worklist's own names, which are not those of list.`,
		Example: `  musher desk work get w-7k3f --desk product-engineering
  musher desk work get w-7k3f --local`,
		Operations:   []string{"list_organizations", "list_desks", "get_desk", "list_work_items", "get_work_item"},
		SignsInLater: true,
		Flags:        flags.register,
		Check:        func() error { return flags.check("get") },
		Fetch: func(ctx context.Context, c *kit.Call) (*workItem, error) {
			if flags.local {
				return getLocal(ctx, flags.desk, c.Name)
			}

			return getWork(ctx, factory.Service, flags.desk, c.Name)
		},
		Text: func(out *output.Writer, item *workItem) {
			if item.record != nil {
				renderLocalWork(out, item)
			} else {
				renderDeskWork(out, item)
			}
		},
	}), localFlag)
}

// renderDeskWork writes an item to stdout. Its text may come from a stranger.
func renderDeskWork(out *output.Writer, item *workItem) {
	record := platform.WorkRecordOf(item.WorkItem)

	fmt.Fprintf(out.Out, "%s, %s\n%s\n", item.Ref, workState(record), wording.OneLine(item.Title))

	renderText(out, "What will be different", wording.Paragraph(item.Summary))
	renderText(out, "Where it stands", wording.Paragraph(item.Standing))

	checks := make([]string, len(item.Checks))
	for index := range item.Checks {
		check := &item.Checks[index]
		checks[index] = wording.Phrase(check.State) + ": " + wording.OneLine(check.Sentence)

		for _, said := range []string{check.Evidence, check.EvidenceLink, check.Reason} {
			if said != "" {
				checks[index] += "\n  " + wording.OneLine(said)
			}
		}
	}

	renderList(out, "Done when", checks)

	blocks := make([]string, len(item.Blocks))
	for index := range item.Blocks {
		block := &item.Blocks[index]
		blocks[index] = strings.TrimSpace(wording.OneLine(block.Note) + " " + wording.OneLine(block.Link+" "+block.Item))
	}

	renderList(out, "Waits for", blocks)

	links := make([]string, len(item.Links))
	for index, link := range item.Links {
		links[index] = wording.OneLine(link.Link)
		if link.Label != "" {
			links[index] = wording.OneLine(link.Label) + ": " + links[index]
		}
	}

	renderList(out, "Links", links)
	renderText(out, "Notes", wording.Paragraph(item.Notes))
	renderText(out, "What came of it", wording.Paragraph(record.Summary))

	if item.NotApplied != nil {
		renderText(out, "Not applied on Musher", item.NotApplied.text())
	}

	item.Worklist.say(out)
}

func newDeskWorkTakeCmd(factory kit.Factory) *cobra.Command {
	var (
		desk  string
		input platform.TakeWorkInput
	)

	return kit.NewActionCmd(factory, &kit.ActionSpec[*platform.WorkRecord]{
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
		Run: func(ctx context.Context, c *kit.Call) (*platform.WorkRecord, error) {
			return c.TakeWork(ctx, desk, input)
		},
		Text: func(out *output.Writer, record *platform.WorkRecord) {
			out.Success("Took %s", wording.OneLine(record.Title))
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

func newDeskWorkEndCmd(factory kit.Factory) *cobra.Command {
	var input *platform.EndWorkInput

	flags := &endFlags{}

	return kit.NewActionCmd(factory, &kit.ActionSpec[*platform.WorkRecord]{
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
		Run: func(ctx context.Context, c *kit.Call) (*platform.WorkRecord, error) {
			return c.EndWork(ctx, flags.desk, c.Name, input)
		},
		Text: func(out *output.Writer, record *platform.WorkRecord) {
			out.Success("Ended %s: %s", wording.OneLine(record.Title), workState(record))
		},
	})
}

// input turns the flags into what the API takes.
func (f *endFlags) input() (*platform.EndWorkInput, error) {
	if f.done == (f.unfinished != "") {
		return nil, clierrors.UsageFailure(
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

	reason, err := meta.WireWord("--unfinished", f.unfinished,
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

	return clierrors.UsageFailure(flag+" has to be an https URL, and "+link+" is not", "A desk's worklist takes no other links")
}

// takenAge is how long ago work was first taken, or "" for work nobody has taken.
func takenAge(record *platform.WorkRecord) string {
	if record.TakenAt.IsZero() {
		return ""
	}

	return wording.RelativeAge(record.TakenAt.Time, time.Now())
}

// workState says where a piece of work stands, with the reason if it ended
// unfinished.
func workState(record *platform.WorkRecord) string {
	state := strings.ReplaceAll(wording.PlainWord(record.Phase), "-", " ")
	if record.UnfinishedReason == "" {
		return state
	}

	return state + ", " + strings.ReplaceAll(wording.PlainWord(record.UnfinishedReason), "-", " ")
}
