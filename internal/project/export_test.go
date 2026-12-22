package project

import "github.com/musher-dev/musher-cli/internal/document"

// CodeOf is the code a rule reports.
func CodeOf(rule Rule) document.Code {
	return codes[rule]
}

// FindFrom is Find with the home directory given.
func FindFrom(start, home string) (string, error) {
	return find(start, home)
}

// ImagesIn lists the images of the item a CommonMark text shows.
func ImagesIn(source string) []string {
	return imagesIn([]byte(source))
}
