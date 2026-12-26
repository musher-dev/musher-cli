// Package markdown reads what the specifications have rules about from a text in
// listing v2's overview Markdown profile (§4.1), which every long Markdown field
// of a document or of a work item is written in.
package markdown

import (
	"regexp"
	"slices"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

var (
	// mediaPath is listing v2 §5's grammar for a path to an image of the item. The
	// schema holds a field to it.
	mediaPath = regexp.MustCompile(
		`^media/(?:[A-Za-z0-9][A-Za-z0-9._-]*/)*[A-Za-z0-9][A-Za-z0-9._-]*\.(?i:png|jpg|jpeg|webp)$`)

	permittedLink = regexp.MustCompile(`^(?:#|(?i:https?|mailto):)`)
)

// Found is what a CommonMark text has that the rules are about.
type Found struct {
	// Images are the media paths of its images, once each.
	Images []string
	// HTML, OtherScheme and OtherImage say that it has something not allowed: raw
	// HTML, a link that is not https:, http:, mailto: or a fragment, and an image
	// that is not a file under media/.
	HTML, OtherScheme, OtherImage bool
}

// Read parses a text and lists what is in it.
func Read(source []byte) *Found {
	found := &Found{}

	root := goldmark.DefaultParser().Parse(text.NewReader(source))

	//nolint:errcheck // the walk fails only with an error of the function, which returns none
	_ = ast.Walk(root, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}

		switch node := node.(type) {
		case *ast.HTMLBlock, *ast.RawHTML:
			found.HTML = true
		case *ast.AutoLink:
			// One without a scheme is an email address.
			if node.AutoLinkType == ast.AutoLinkURL {
				found.link(node.URL(source))
			}
		case *ast.Link:
			found.link(node.Destination)
		case *ast.Image:
			found.image(node.Destination)
		}

		return ast.WalkContinue, nil
	})

	return found
}

func (f *Found) link(destination []byte) {
	f.OtherScheme = f.OtherScheme || !permittedLink.Match(util.URLEscape(destination, true))
}

func (f *Found) image(destination []byte) {
	// The parser leaves character references in a destination for a renderer.
	name := string(util.URLEscape(destination, true))

	switch {
	case !mediaPath.MatchString(name):
		f.OtherImage = true
	case !slices.Contains(f.Images, name):
		f.Images = append(f.Images, name)
	}
}
