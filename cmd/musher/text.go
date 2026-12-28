package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// How values and texts read on a terminal, for every command. It uses nothing else
// of this package.

// emptyCell is what a table prints when the platform sent nothing.
const emptyCell = "-"

// orDash renders an empty server value as a table dash.
func orDash(value string) string {
	if strings.TrimSpace(value) == "" {
		return emptyCell
	}

	return value
}

// messageOr returns value, or fallback when value is blank.
func messageOr(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}

	return value
}

// yesText is what a table says of a thing that is so.
const yesText = "yes"

func yesOrNo(value bool) string {
	if value {
		return yesText
	}

	return "no"
}

func counted(count int, one, many string) string {
	if count == 1 {
		return "1 " + one
	}

	return fmt.Sprintf("%d %s", count, many)
}

func bytesText(value float64) string {
	const step = 1024

	units := []string{"B", "KiB", "MiB", "GiB", "TiB"}
	unit := 0

	for value >= step && unit < len(units)-1 {
		value /= step
		unit++
	}

	if unit == 0 {
		return strconv.FormatFloat(value, 'f', 0, 64) + " B"
	}

	return strconv.FormatFloat(value, 'f', 1, 64) + " " + units[unit]
}

// formatTimestamp renders a timestamp as RFC 3339, or "" when unknown.
func formatTimestamp(at time.Time) string {
	if at.IsZero() {
		return ""
	}

	return at.UTC().Format(time.RFC3339)
}

// stampLayout is the wall-clock prefix used in non-interactive output, where
// lines are append-only and a reader needs to know when each one happened.
const stampLayout = "15:04:05"

// relativeAge renders a timestamp as a compact age, or "-" when unknown.
func relativeAge(when, now time.Time) string {
	if when.IsZero() {
		return "-"
	}

	elapsed := max(now.Sub(when), 0)

	switch {
	case elapsed < time.Minute:
		return strconv.Itoa(int(elapsed.Seconds())) + "s"
	case elapsed < time.Hour:
		return strconv.Itoa(int(elapsed.Minutes())) + "m"
	case elapsed < 24*time.Hour:
		return strconv.Itoa(int(elapsed.Hours())) + "h"
	default:
		return strconv.Itoa(int(elapsed.Hours()/24)) + "d"
	}
}

// firstLine keeps a table to one line for each row.
func firstLine(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")

	return line
}

// plainWord is an API word as the command line spells it.
func plainWord(wire string) string {
	return strings.ToLower(strings.ReplaceAll(wire, "_", "-"))
}

// phrase is a word of the contract as a person reads it: IN_PROGRESS is "in
// progress".
func phrase(word string) string { return strings.ReplaceAll(plainWord(word), "-", " ") }

// printable is text from a document or a file name, safe to write to a terminal.
func printable(text string) string {
	if text == "" || strings.ContainsFunc(text, func(r rune) bool { return !unicode.IsPrint(r) }) {
		return strconv.Quote(text)
	}

	return text
}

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
