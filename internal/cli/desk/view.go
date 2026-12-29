package desk

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/musher-dev/musher-cli/internal/deskwork"
	"github.com/musher-dev/musher-cli/internal/wording"
)

// What a person is shown of this machine's worklists, by `musher desk work` with --local
// and by `musher work`. An item's text can come from an issue that anybody wrote, so none
// of it reaches the terminal with a control character in it: see wording.OneLine and
// wording.Paragraph.

// maxTitleWidth is how much of a title a list shows.
const maxTitleWidth = 60

// NoWorklistYet is what a person is told where no desk has a worklist.
const NoWorklistYet = "No worklist on this machine yet. An agent makes one when its MCP client starts 'musher mcp serve'."

// noWork is what a person is told of a desk of whose work nothing was asked for.
const noWork = "No work to show."

// word is a word of the contract, for a person. An item that came from Musher can have
// one that this program does not know.
func word(wire string) string { return wording.OneLine(wording.Phrase(wire)) }

// workSection is a heading and the items under it.
type workSection struct {
	title string
	holds func(item *deskwork.Item) bool
}

// workSections are what a list is told in, what needs a person first. An item is
// under the first that holds it.
var workSections = []workSection{
	{"Needs input", (*deskwork.Item).NeedsInput},
	{"In progress", inPhase(deskwork.PhaseInProgress)},
	{"Ready", inPhase(deskwork.PhaseReady)},
	{"Backlog", inPhase(deskwork.PhaseBacklog)},
	{"Recently closed", inPhase(deskwork.PhaseClosed)},
}

func inPhase(phase deskwork.Phase) func(item *deskwork.Item) bool {
	return func(item *deskwork.Item) bool { return item.Phase == phase }
}

// WorklistsText is worklists for a person. A desk's counts are of all its work, and
// isShown says which items follow. Nil is every item.
func WorklistsText(lists []deskwork.Listing, isShown func(item *deskwork.Item) bool, now time.Time) string {
	texts := make([]string, len(lists))
	for i := range lists {
		texts[i] = worklistText(&lists[i].Worklist, isShown, now)
	}

	return strings.Join(texts, "\n")
}

func worklistText(list *deskwork.Worklist, isShown func(item *deskwork.Item) bool, now time.Time) string {
	var text strings.Builder

	text.WriteString(list.Desk + ": " + capacity(list) + "\n")

	if len(list.Items) == 0 {
		text.WriteString("\nNothing on the list.\n")

		return text.String()
	}

	sections := make([][]*deskwork.Item, len(workSections))
	rows := [][]string{{"REF", "TITLE", "WHO", "CHECKS", "AGE", "IDLE", ""}}

	for i := range list.Items {
		item := &list.Items[i]
		if isShown != nil && !isShown(item) {
			continue
		}

		index := slices.IndexFunc(workSections, func(section workSection) bool { return section.holds(item) })
		sections[index] = append(sections[index], item)
	}

	for _, items := range sections {
		for _, item := range items {
			rows = append(rows, workRow(item, now))
		}
	}

	if len(rows) == 1 {
		text.WriteString("\n" + noWork + "\n")

		return text.String()
	}

	lines := align(rows)
	text.WriteString("\n  " + lines[0] + "\n")

	line := 1

	for i, items := range sections {
		if len(items) == 0 {
			continue
		}

		text.WriteString(workSections[i].title + "\n")

		for _, item := range items {
			text.WriteString("  " + lines[line] + "\n")

			line++

			if item.IsOpen() && item.Standing != "" {
				text.WriteString("    " + wording.OneLine(item.Standing) + "\n")
			}
		}
	}

	return text.String()
}

// capacity says how much the desk has on.
func capacity(list *deskwork.Worklist) string {
	blocked := 0

	for i := range list.Items {
		if len(list.Items[i].Blocks) > 0 {
			blocked++
		}
	}

	inProgress := list.Count(deskwork.PhaseInProgress)
	text := strconv.Itoa(inProgress) + " in progress"

	if list.Limit > 0 {
		text += " of at most " + strconv.Itoa(list.Limit)

		if inProgress > list.Limit {
			text += " (over)"
		}
	}

	return fmt.Sprintf("%s, %d ready, %d in the backlog, %d blocked", text,
		list.Count(deskwork.PhaseReady), list.Count(deskwork.PhaseBacklog), blocked)
}

func workRow(item *deskwork.Item, now time.Time) []string {
	checks := wording.EmptyCell
	if total := len(item.Checks); total > 0 {
		checks = strconv.Itoa(total-item.OpenChecks()) + "/" + strconv.Itoa(total)
	}

	return []string{
		item.Ref, ansi.Truncate(wording.OneLine(item.Title), maxTitleWidth, "…"), wording.OrDash(whoWorks(item)), checks,
		wording.RelativeAge(item.AddedAt, now), wording.RelativeAge(item.UpdatedAt, now), remark(item),
	}
}

func whoWorks(item *deskwork.Item) string {
	if item.Holder == nil {
		return ""
	}

	who := wording.OneLine(item.Holder.Name)
	if item.Delegate != nil {
		who += " > " + wording.OneLine(item.Delegate.Name)
	}

	return who
}

// remark is what the columns leave out: how it ended, or what it waits for and
// where to answer.
func remark(item *deskwork.Item) string {
	if !item.IsOpen() {
		return word(string(item.Outcome))
	}

	var waits []string

	for i := range item.Blocks {
		block := &item.Blocks[i]

		wait := "waits for " + word(string(block.Reason)) + ": " + wording.OneLine(block.Note)
		if block.Reason == deskwork.BlockInput {
			wait += " " + wording.OneLine(block.Link)
		}

		waits = append(waits, wait)
	}

	return strings.Join(waits, "; ")
}

// RecordText is one item whole, for a person.
func RecordText(record *deskwork.Record, now time.Time) string {
	var text strings.Builder

	item := record.Item

	fmt.Fprintf(&text, "%s  %s\n", item.Ref, wording.OneLine(item.Title))

	state := word(string(item.Phase))
	if !item.IsOpen() {
		state += " as " + word(string(item.Outcome))
	}

	state += " at " + record.Desk

	if who := whoWorks(item); who != "" {
		state += ", " + who
	}

	fmt.Fprintf(&text, "%s, added %s ago by %s\n", state, wording.RelativeAge(item.AddedAt, now), wording.OneLine(item.AddedBy.Name))

	section := func(title string, lines ...string) {
		lines = slices.DeleteFunc(lines, func(line string) bool { return line == "" })
		if len(lines) > 0 {
			text.WriteString("\n" + title + "\n" + indent(strings.Join(lines, "\n")))
		}
	}

	section("Summary", wording.Paragraph(item.Summary))
	section("Now and next", wording.Paragraph(item.Standing))
	section("Result", wording.Paragraph(item.Result))
	section("Waits for", blockLines(item.Blocks, now)...)
	section("Done when", checkLines(item.Checks)...)
	section("Source", sourceLines(item.Source, now)...)
	section("Links", linkLines(item.Links)...)
	section("Notes", wording.Paragraph(item.Notes))
	section("History", historyLines(record.History)...)

	return text.String()
}

// indent puts two spaces before each line that has something on it.
func indent(text string) string {
	var indented strings.Builder

	for line := range strings.Lines(text + "\n") {
		if line != "\n" {
			indented.WriteString("  ")
		}

		indented.WriteString(line)
	}

	return indented.String()
}

func blockLines(blocks []deskwork.Block, now time.Time) []string {
	lines := make([]string, len(blocks))

	for i := range blocks {
		block := &blocks[i]
		lines[i] = strings.Join(strings.Fields(fmt.Sprintf("- %s: %s %s %s (%s)", word(string(block.Reason)),
			wording.OneLine(block.Note), wording.OneLine(block.Item), wording.OneLine(block.Link), wording.RelativeAge(block.Since, now))), " ")
	}

	return lines
}

func checkLines(checks []deskwork.Check) []string {
	marks := map[deskwork.CheckState]string{deskwork.CheckOpen: "[ ]", deskwork.CheckMet: "[x]", deskwork.CheckDropped: "[-]"}
	lines := make([]string, len(checks))

	for i := range checks {
		check := &checks[i]
		lines[i] = marks[check.State] + " " + wording.OneLine(check.Sentence)

		for _, detail := range []string{check.Evidence, check.EvidenceLink, check.Reason} {
			if detail != "" {
				lines[i] += "\n      " + wording.OneLine(detail)
			}
		}
	}

	return lines
}

func sourceLines(source *deskwork.Source, now time.Time) []string {
	if source == nil {
		return nil
	}

	facts := []string{wording.OneLine(source.System) + " " + wording.OneLine(source.ExternalID)}
	if source.State != "" {
		facts = append(facts, word(string(source.State))+" there")
	}

	if source.Priority != "" {
		facts = append(facts, word(string(source.Priority))+" priority")
	}

	return []string{
		wording.OneLine(source.Title),
		strings.Join(facts, ", ") + ", read " + wording.RelativeAge(source.ReadAt, now) + " ago",
		wording.OneLine(source.Link),
	}
}

func linkLines(links []deskwork.Link) []string {
	lines := make([]string, len(links))

	for i := range links {
		lines[i] = "- " + wording.OneLine(links[i].Link)
		if links[i].Label != "" {
			lines[i] = "- " + wording.OneLine(links[i].Label) + ": " + wording.OneLine(links[i].Link)
		}
	}

	return lines
}

func historyLines(history []deskwork.Operation) []string {
	rows := make([][]string, len(history))

	for i := range history {
		done := &history[i]
		rows[i] = []string{done.At.UTC().Format("2006-01-02 15:04:05Z"), wording.OneLine(done.Action), wording.OneLine(done.Actor.Name)}
	}

	return align(rows)
}

// align pads the cells of each row to the width of their column. Width is what a
// terminal shows, which for some scripts is not the number of characters.
func align(rows [][]string) []string {
	const gap = 2

	var widths []int

	for _, row := range rows {
		for i, cell := range row {
			if i == len(widths) {
				widths = append(widths, 0)
			}

			widths[i] = max(widths[i], ansi.StringWidth(cell))
		}
	}

	lines := make([]string, len(rows))

	for i, row := range rows {
		var line strings.Builder

		for column, cell := range row {
			line.WriteString(cell + strings.Repeat(" ", widths[column]-ansi.StringWidth(cell)+gap))
		}

		lines[i] = strings.TrimRight(line.String(), " ")
	}

	return lines
}
