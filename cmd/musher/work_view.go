package main

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/charmbracelet/x/ansi"

	"github.com/musher-dev/musher-cli/internal/deskwork"
	"github.com/musher-dev/musher-cli/internal/output"
)

// What `musher work` shows a person. An item's text can come from an issue that
// anybody wrote, so none of it reaches the terminal with a control character in
// it: see oneLine and paragraph.

const (
	// clearScreen puts the cursor in the corner and clears what is below it.
	clearScreen = "\x1b[H\x1b[2J"

	maxTitleWidth = 60
)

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

func worklistsText(lists []deskwork.Listing, now time.Time) string {
	texts := make([]string, len(lists))
	for i := range lists {
		texts[i] = worklistText(&lists[i].Worklist, now)
	}

	return strings.Join(texts, "\n")
}

func worklistText(list *deskwork.Worklist, now time.Time) string {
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

		index := slices.IndexFunc(workSections, func(section workSection) bool { return section.holds(item) })
		sections[index] = append(sections[index], item)
	}

	for _, items := range sections {
		for _, item := range items {
			rows = append(rows, workRow(item, now))
		}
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
				text.WriteString("    " + oneLine(item.Standing) + "\n")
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
	checks := emptyCell
	if total := len(item.Checks); total > 0 {
		checks = strconv.Itoa(total-item.OpenChecks()) + "/" + strconv.Itoa(total)
	}

	return []string{
		item.Ref, ansi.Truncate(oneLine(item.Title), maxTitleWidth, "…"), orDash(whoWorks(item)), checks,
		relativeAge(item.AddedAt, now), relativeAge(item.UpdatedAt, now), remark(item),
	}
}

func whoWorks(item *deskwork.Item) string {
	if item.Holder == nil {
		return ""
	}

	who := oneLine(item.Holder.Name)
	if item.Delegate != nil {
		who += " > " + oneLine(item.Delegate.Name)
	}

	return who
}

// remark is what the columns leave out: how it ended, or what it waits for and
// where to answer.
func remark(item *deskwork.Item) string {
	if !item.IsOpen() {
		return phrase(string(item.Outcome))
	}

	var waits []string

	for i := range item.Blocks {
		block := &item.Blocks[i]

		wait := "waits for " + phrase(string(block.Reason)) + ": " + oneLine(block.Note)
		if block.Reason == deskwork.BlockInput {
			wait += " " + oneLine(block.Link)
		}

		waits = append(waits, wait)
	}

	return strings.Join(waits, "; ")
}

// recordText is one item whole.
func recordText(record *deskwork.Record, now time.Time) string {
	var text strings.Builder

	item := record.Item

	fmt.Fprintf(&text, "%s  %s\n", item.Ref, oneLine(item.Title))

	state := phrase(string(item.Phase))
	if !item.IsOpen() {
		state += " as " + phrase(string(item.Outcome))
	}

	state += " at " + record.Desk

	if who := whoWorks(item); who != "" {
		state += ", " + who
	}

	fmt.Fprintf(&text, "%s, added %s ago by %s\n", state, relativeAge(item.AddedAt, now), oneLine(item.AddedBy.Name))

	section := func(title string, lines ...string) {
		lines = slices.DeleteFunc(lines, func(line string) bool { return line == "" })
		if len(lines) > 0 {
			text.WriteString("\n" + title + "\n" + indent(strings.Join(lines, "\n")))
		}
	}

	section("Summary", paragraph(item.Summary))
	section("Now and next", paragraph(item.Standing))
	section("Result", paragraph(item.Result))
	section("Waits for", blockLines(item.Blocks, now)...)
	section("Done when", checkLines(item.Checks)...)
	section("Source", sourceLines(item.Source, now)...)
	section("Links", linkLines(item.Links)...)
	section("Notes", paragraph(item.Notes))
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
		lines[i] = strings.Join(strings.Fields(fmt.Sprintf("- %s: %s %s %s (%s)", phrase(string(block.Reason)),
			oneLine(block.Note), block.Item, oneLine(block.Link), relativeAge(block.Since, now))), " ")
	}

	return lines
}

func checkLines(checks []deskwork.Check) []string {
	marks := map[deskwork.CheckState]string{deskwork.CheckOpen: "[ ]", deskwork.CheckMet: "[x]", deskwork.CheckDropped: "[-]"}
	lines := make([]string, len(checks))

	for i := range checks {
		check := &checks[i]
		lines[i] = marks[check.State] + " " + oneLine(check.Sentence)

		for _, detail := range []string{check.Evidence, check.EvidenceLink, check.Reason} {
			if detail != "" {
				lines[i] += "\n      " + oneLine(detail)
			}
		}
	}

	return lines
}

func sourceLines(source *deskwork.Source, now time.Time) []string {
	if source == nil {
		return nil
	}

	facts := []string{oneLine(source.System) + " " + oneLine(source.ExternalID)}
	if source.State != "" {
		facts = append(facts, phrase(string(source.State))+" there")
	}

	if source.Priority != "" {
		facts = append(facts, phrase(string(source.Priority))+" priority")
	}

	return []string{
		oneLine(source.Title),
		strings.Join(facts, ", ") + ", read " + relativeAge(source.ReadAt, now) + " ago",
		oneLine(source.Link),
	}
}

func linkLines(links []deskwork.Link) []string {
	lines := make([]string, len(links))

	for i := range links {
		lines[i] = "- " + oneLine(links[i].Link)
		if links[i].Label != "" {
			lines[i] = "- " + oneLine(links[i].Label) + ": " + oneLine(links[i].Link)
		}
	}

	return lines
}

func historyLines(history []deskwork.Operation) []string {
	rows := make([][]string, len(history))

	for i := range history {
		done := &history[i]
		rows[i] = []string{done.At.UTC().Format("2006-01-02 15:04:05Z"), done.Action, oneLine(done.Actor.Name)}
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

// phrase is a word of the contract as a person reads it: IN_PROGRESS is "in
// progress".
func phrase(word string) string { return strings.ReplaceAll(plainWord(word), "-", " ") }

// oneLine makes a text from an item safe to print in a line: every run of white
// space is one space, and what steers a terminal or reorders its text is gone.
func oneLine(text string) string { return strings.Join(strings.Fields(plainText(text)), " ") }

// paragraph is oneLine for a text that keeps its lines.
func paragraph(text string) string { return strings.TrimSpace(plainText(text)) }

func plainText(text string) string {
	return strings.Map(func(char rune) rune {
		switch {
		case char == '\n':
			return char
		case char == '\t':
			return ' '
		case unicode.IsControl(char), unicode.Is(unicode.Bidi_Control, char):
			return -1
		default:
			return char
		}
	}, text)
}

// screen draws a text over the one before it.
type screen struct {
	out  *output.Writer
	size func() (width, height int)

	text          string
	width, height int
}

// draw reads the size each time: a person can change it, and then the terminal has
// moved what was drawn. It writes only when something changed.
func (s *screen) draw(text string) {
	width, height := s.size()
	if text == s.text && width == s.width && height == s.height {
		return
	}

	s.text, s.width, s.height = text, width, height
	s.out.Print("%s%s", clearScreen, fitScreen(text, width, height))
}

// end leaves the cursor below what was drawn, which has no newline at its end.
func (s *screen) end() {
	if s.text != "" {
		s.out.Print("\n")
	}
}

// fitScreen cuts a text to a screen, on which the top, where what matters most
// is, would otherwise scroll away. No line is left to wrap, and there is no
// newline at the end: it would scroll a full screen by one.
func fitScreen(text string, width, height int) string {
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")

	if len(lines) > height {
		lines = lines[:height]

		if height > 1 {
			lines[height-1] = "... and more below. See all of it with 'musher work list'"
		}
	}

	for i, line := range lines {
		lines[i] = ansi.Truncate(line, width, "")
	}

	return strings.Join(lines, "\n")
}
