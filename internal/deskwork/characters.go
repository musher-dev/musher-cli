package deskwork

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode"

	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
)

// byteOrderMark counts as white space on Musher, and not in Go.
const byteOrderMark = "\ufeff"

// Musher refuses control characters, and nothing else that cannot be seen: joined
// emoji and right-to-left text need format characters. A text may have line
// breaks and tabs, and a link no white space either.

// textControl is the first character of a text that may not be in it.
func textControl(text string) (found rune, has bool) {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	at := strings.IndexFunc(text, func(char rune) bool { return char != '\n' && char != '\t' && unicode.IsControl(char) })

	return runeAt(text, at)
}

func lineControl(line string) (found rune, has bool) {
	return runeAt(line, strings.IndexFunc(line, unicode.IsControl))
}

func runeAt(text string, at int) (found rune, has bool) {
	if at < 0 {
		return 0, false
	}

	for _, char := range text[at:] {
		return char, true
	}

	return 0, false
}

func notInLink(char rune) bool { return unicode.IsControl(char) || unicode.IsSpace(char) }

func checkControl(field string, found rune, has bool) error {
	if !has {
		return nil
	}

	return refuse(CodeInvalid, "Send it again without that character", "%s has the control character %U", field, found)
}

// blank reports whether nothing can be read in a text.
func blank(text string) bool {
	return strings.TrimSpace(strings.ReplaceAll(text, byteOrderMark, " ")) == ""
}

// clean replaces what a list written before the rule above may still hold. It says
// which fields it changed. A mark stands in for each character, so that a reader
// sees that something was there, and no text gets longer or empty.
type clean struct{ fields []string }

func (c *clean) note(field string, changed bool) {
	if changed {
		c.fields = append(c.fields, field)
	}
}

func (c *clean) text(field string, text *string) {
	cleaned := cleanText(*text)
	c.note(field, cleaned != *text)
	*text = cleaned
}

func cleanText(text string) string {
	if _, has := textControl(text); !has {
		return text
	}

	return strings.Map(func(char rune) rune {
		switch {
		case char == '\r':
			return '\n'
		case char != '\n' && char != '\t' && unicode.IsControl(char):
			return unicode.ReplacementChar
		default:
			return char
		}
	}, strings.ReplaceAll(text, "\r\n", "\n"))
}

func (c *clean) line(field string, line *string) {
	if _, has := lineControl(*line); !has {
		return
	}

	c.note(field, true)

	*line = strings.Map(func(char rune) rune {
		if unicode.IsControl(char) {
			return unicode.ReplacementChar
		}

		return char
	}, *line)
}

// link writes the character as a link may have it, so that it still leads there.
func (c *clean) link(field string, link *string) {
	if strings.IndexFunc(*link, notInLink) < 0 {
		return
	}

	c.note(field, true)

	var written strings.Builder

	for _, char := range *link {
		if !notInLink(char) {
			written.WriteRune(char)

			continue
		}

		for _, octet := range []byte(string(char)) {
			fmt.Fprintf(&written, "%%%02X", octet)
		}
	}

	*link = written.String()
}

func (c *clean) item(item *Item) {
	c.line("title", &item.Title)
	c.text("summary", &item.Summary)
	c.text("standing", &item.Standing)
	c.text("notes", &item.Notes)
	c.text("result", &item.Result)

	if source := item.Source; source != nil {
		c.line("source", &source.System)
		c.line("source", &source.ExternalID)
		c.line("source", &source.Title)
		c.link("source", &source.Link)
	}

	for i := range item.Links {
		c.line("links", &item.Links[i].Label)
		c.link("links", &item.Links[i].Link)
	}

	for i := range item.Checks {
		check := &item.Checks[i]
		c.line("checks", &check.Sentence)
		c.text("checks", &check.Evidence)
		c.link("checks", &check.EvidenceLink)
		c.text("checks", &check.Reason)
	}

	for i := range item.Blocks {
		c.line("blocks", &item.Blocks[i].Note)
		c.link("blocks", &item.Blocks[i].Link)
	}

	for _, party := range []*Party{item.Holder, item.Delegate} {
		if party != nil {
			c.line("names", &party.Name)
		}
	}

	c.line("names", &item.AddedBy.Name)
}

// logged cleans a line of the log.
func (c *clean) logged(line *Line) error {
	c.line("history", &line.Actor.Name)

	var arguments any
	if err := json.Unmarshal(line.Arguments, &arguments); err != nil {
		return repoerrors.Errorf("read a line of the log: %w", err)
	}

	encoded, err := encode(c.value(arguments))
	line.Arguments = encoded

	return err
}

func (c *clean) value(value any) any {
	switch value := value.(type) {
	case string:
		c.text("history", &value)

		return value
	case []any:
		for i := range value {
			value[i] = c.value(value[i])
		}
	case map[string]any:
		for name := range value {
			value[name] = c.value(value[name])
		}
	default:
	}

	return value
}

// cleanAll replaces what Musher would refuse, and names the fields of each item
// it changed.
func (o *Outgoing) cleanAll() error {
	changed := make(map[string]*clean, len(o.Items))

	for i := range o.Items {
		item := &o.Items[i].Item
		changed[item.ID] = &clean{}
		changed[item.ID].item(item)
	}

	for i := range o.Lines {
		cleaned := changed[o.Lines[i].ItemID]
		if cleaned == nil {
			cleaned = &clean{}
		}

		if err := cleaned.logged(&o.Lines[i]); err != nil {
			return err
		}
	}

	for i := range o.Items {
		fields := changed[o.Items[i].Item.ID].fields
		slices.Sort(fields)
		o.Items[i].Cleaned = slices.Compact(fields)
	}

	return nil
}
