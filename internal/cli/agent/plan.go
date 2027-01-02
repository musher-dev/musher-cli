package agent

import (
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"unicode"

	"github.com/musher-dev/musher-cli/internal/healthreport"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/wording"
)

// printPlan shows a person how an agent would be started. Everything in it can hold the
// words of a document, so nothing reaches the terminal as it is.
func printPlan(out *output.Writer, plan *runPlan) {
	var none *connection

	out.Print("%s\n", plan.line("would run", none.state()))

	for _, warning := range plan.Warnings {
		out.Warning("%s", warning)
	}

	out.Print("\nCommand:\n  %s\n", asTyped(plan.Command))

	if len(plan.Environment) > 0 {
		out.Print("\nEnvironment:\n")

		for _, name := range slices.Sorted(maps.Keys(plan.Environment)) {
			out.Print("  %s=%s\n", name, typed(plan.Environment[name]))
		}
	}

	for _, file := range plan.Files {
		out.Print("\nFile %s, mode %s:\n", wording.Printable(file.Path), file.Mode)

		for line := range strings.SplitSeq(wording.Paragraph(file.Content), "\n") {
			out.Print("%s\n", strings.TrimRight("  "+line, " "))
		}
	}

	if plan.Check != nil {
		out.Print("\nChecked before the agent starts, that the text above is told to it:\n  %s\n", asTyped(plan.Check.Command))
	}

	printNoEffect(out, plan)
	out.Println()
	out.Info("Nothing was started, written or sent")
}

// line says who the agent is, which file says so, on what it runs, at which desk and who
// says so, and what Musher knows of it.
func (p *runPlan) line(runs, state string) string {
	line := who(p.Briefing) + " from " + p.origin() + " " + runs + " on " +
		strings.TrimSpace(p.Harness.Product+" "+p.Harness.Version)

	if p.staffs != nil {
		line += ", at the desk " + wording.Printable(p.staffs.Name) + " from " + wording.Printable(p.from)
	}

	switch {
	case p.Untold != "":
		line += ", NOT told its charter"
	case p.keepsSettings:
		line += ", told its charter"
	}

	return line + ", " + state
}

// told is whether the agent is told its charter, in the words of a health report.
func (p *runPlan) told() (state, reason string) {
	switch {
	case p.unsure || len(p.left) > 0:
		return healthreport.CharterUnknown, "" // what an earlier run left may be told
	case p.lacks != "":
		return healthreport.CharterNotTold, healthreport.CharterNoSpec
	case p.TooLong:
		return healthreport.CharterNotTold, healthreport.CharterTooLong
	case p.Untold != "":
		return healthreport.CharterNotTold, healthreport.CharterSettingsOff
	default:
		return healthreport.CharterTold, ""
	}
}

// origin says where the spec was read.
func (p *runPlan) origin() string {
	if p.Revision > 0 {
		return "Musher, revision " + strconv.Itoa(p.Revision) + " of its spec,"
	}

	return wording.Printable(p.File)
}

func printNoEffect(out *output.Writer, plan *runPlan) {
	if len(plan.NoEffect) == 0 {
		return
	}

	out.Print("\nFields of the spec that have no effect here:\n")

	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	for _, field := range plan.NoEffect {
		_, _ = table.Write([]byte("  " + field.Name + "\t" + field.Reason + "\n")) //nolint:errcheck // Flush says it
	}

	_ = table.Flush() //nolint:errcheck // a broken pipe has nobody left to tell
}

func asTyped(command []string) string {
	arguments := make([]string, 0, len(command))
	for _, argument := range command {
		arguments = append(arguments, typed(argument))
	}

	return strings.Join(arguments, " ")
}

// plainArgument needs no quotes in a shell.
var plainArgument = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./\[\]-]+$`)

// typed is an argument as a person would type it in a shell. It is only shown: no shell
// ever reads it.
func typed(argument string) string {
	switch {
	case plainArgument.MatchString(argument):
		return argument
	case strings.ContainsFunc(argument, func(char rune) bool { return !unicode.IsPrint(char) }):
		return wording.Printable(argument)
	default:
		return "'" + strings.ReplaceAll(argument, "'", `'\''`) + "'"
	}
}
