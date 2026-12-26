package project

import (
	"time"

	"github.com/musher-dev/musher-cli/internal/document"
	"github.com/musher-dev/musher-cli/internal/markdown"
)

// CodesOf are the codes a rule reports.
func CodesOf(rule Rule) []document.Code {
	return codes[rule]
}

// RuleOf is the rule a diagnostic of the semantic phase came from.
func RuleOf(found *Diagnostic) Rule {
	return found.rule
}

// FindFrom is Find with the home directory given.
func FindFrom(start, home string) (string, error) {
	return find(start, home)
}

// ImagesIn lists the images of the item a CommonMark text shows.
func ImagesIn(source string) []string {
	return markdown.Read([]byte(source)).Images
}

// NotAllowedIn says what a CommonMark text has that a document may not hold.
func NotAllowedIn(source string) (html, link, image bool) {
	found := markdown.Read([]byte(source))

	return found.HTML, found.OtherScheme, found.OtherImage
}

// PeriodOf is the shortest time between two runs of a schedule.
func PeriodOf(cron string) (time.Duration, bool) {
	read, valid := readCron(cron)
	if !valid {
		return 0, false
	}

	return read.period(), true
}

// ProtocolFiles are the embedded files of the connection protocols.
var ProtocolFiles = protocolFiles
