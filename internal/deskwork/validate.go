package deskwork

import (
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/musher-dev/musher-cli/internal/markdown"
)

// The most an item may hold. Text is counted in characters.
const (
	maxTitle      = 200
	maxSummary    = 1000
	maxResult     = 2000
	maxStanding   = 500
	maxNotes      = 20000
	maxLabel      = 200
	maxLink       = 2048
	maxSentence   = 280
	maxCheckText  = 500
	maxNote       = 280
	maxName       = 200
	maxSystem     = 64
	maxExternalID = 512

	maxLinks  = 20
	maxChecks = 20
	maxBlocks = 10

	// MaxLimit is the highest limit on items in progress.
	MaxLimit = 100
)

var (
	linkGrammar = regexp.MustCompile(`^https://[^\s/?#]+\S*$`)
	partGrammar = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	idGrammar   = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	refGrammar  = regexp.MustCompile(`^w-[0-9a-hjkmnp-tv-z]{4,8}$`)
	deskGrammar = regexp.MustCompile(`^[a-z][a-z0-9-]{0,61}[a-z0-9]$`)
)

// IsRef reports whether a word is written as an item's ref is: w-7k3f.
func IsRef(word string) bool { return refGrammar.MatchString(word) }

// CheckDesk refuses a desk that is not written as a desk's handle is.
func CheckDesk(desk string) error {
	if deskGrammar.MatchString(desk) {
		return nil
	}

	return refuse(CodeInvalid, "Use the desk's handle, such as product-engineering",
		"%q is not a desk's handle: 2 to 63 lowercase letters, digits and hyphens, beginning with a letter", desk)
}

// checkText holds a text to its length. A required one may not be blank.
func checkText(field, value string, most int, required bool) error {
	if required && blank(value) {
		return refuse(CodeInvalid, "Send it again with "+field, "%s is needed", field)
	}

	if !utf8.ValidString(value) {
		return refuse(CodeInvalid, "Send it as UTF-8", "%s is not valid UTF-8", field)
	}

	if got := utf8.RuneCountInString(value); got > most {
		return refuse(CodeInvalid, "Shorten it, and link to where the details live",
			"%s has %d characters and may have %d", field, got, most)
	}

	found, has := textControl(value)

	return checkControl(field, found, has)
}

// checkLine is checkText for a text on one line, with no space around it.
func checkLine(field, value string, most int, required bool) error {
	if err := checkText(field, value, most, required); err != nil {
		return err
	}

	if strings.ContainsAny(value, "\r\n") {
		return refuse(CodeInvalid, "Write it on one line", "%s has more than one line", field)
	}

	if strings.TrimSpace(value) != value {
		return refuse(CodeInvalid, "Remove it", "%s has space around it", field)
	}

	found, has := lineControl(value)

	return checkControl(field, found, has)
}

// checkLink holds a link to the grammar the desk schema gives one. It is never
// fetched.
func checkLink(field, link string, required bool) error {
	if link == "" && !required {
		return nil
	}

	if utf8.RuneCountInString(link) > maxLink || !linkGrammar.MatchString(link) || strings.IndexFunc(link, notInLink) >= 0 {
		return refuse(CodeInvalid, "Use the full https address of the page",
			"%s is not an https link of at most %d characters", field, maxLink)
	}

	return nil
}

// checkWord holds a value to a closed list.
func checkWord[W ~string](field string, value W, allowed ...W) error {
	if slices.Contains(allowed, value) {
		return nil
	}

	words := make([]string, len(allowed))
	for i, word := range allowed {
		words[i] = string(word)
	}

	return refuse(CodeInvalid, "Use one of "+strings.Join(words, ", "), "%s may not be %q", field, string(value))
}

func checkCount(field string, got, most int) error {
	if got <= most {
		return nil
	}

	return refuse(CodeInvalid, "Keep the ones that matter, and link to the rest", "An item has at most %d %s", most, field)
}

func checkLinks(links []Link) error {
	if err := checkCount("links", len(links), maxLinks); err != nil {
		return err
	}

	for i := range links {
		if err := firstError(
			checkLine("A link's label", links[i].Label, maxLabel, false),
			checkLink("link", links[i].Link, true),
		); err != nil {
			return err
		}
	}

	return nil
}

// checkNotes holds the notes to listing v2's overview profile, which every long
// Markdown field of the specifications has.
func checkNotes(notes string) error {
	if err := checkText("notes", notes, maxNotes, false); err != nil {
		return err
	}

	used := markdown.Read([]byte(notes))

	switch {
	case used.HTML:
		return refuse(CodeInvalid, "Write it as code to show it", "notes hold raw HTML")
	case used.OtherScheme:
		return refuse(CodeInvalid, "Link to an https address", "notes have a link that is not https:, http:, mailto: or a # fragment")
	case used.OtherImage || len(used.Images) > 0:
		return refuse(CodeInvalid, "Link to the image instead", "notes show an image, and an item has no files")
	}

	return nil
}

func checkSource(source *Source) error {
	if source == nil {
		return nil
	}

	if err := firstError(
		checkLine("source.system", source.System, maxSystem, true),
		checkLine("source.externalId", source.ExternalID, maxExternalID, true),
		checkLine("source.title", source.Title, maxTitle, false),
		checkLink("source.link", source.Link, false),
	); err != nil {
		return err
	}

	if source.Priority != "" {
		if err := checkWord("source.priority", source.Priority, PriorityUrgent, PriorityHigh, PriorityMedium, PriorityLow); err != nil {
			return err
		}
	}

	if source.State != "" {
		return checkWord("source.state", source.State, SourceOpen, SourceClosed)
	}

	return nil
}

func firstError(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}

	return nil
}
