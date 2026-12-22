package project

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"

	"github.com/musher-dev/musher-cli/internal/document"
)

// The size limits of listing v2 §5, in bytes.
const (
	maxIconBytes    = 1 << 20
	maxImageBytes   = 5 << 20
	maxPreviewBytes = 300 << 10
)

// mediaPath is listing v2 §5's grammar for a path to an image of the item. The
// schema holds a field to it.
var mediaPath = regexp.MustCompile(
	`^media/(?:[A-Za-z0-9][A-Za-z0-9._-]*/)*[A-Za-z0-9][A-Za-z0-9._-]*\.(?i:png|jpg|jpeg|webp)$`)

// mediaFile is an image a document names.
type mediaFile struct {
	path    string
	pointer string
	limit   int64
}

// media decides the rules about the images of a listing (listing v2 §5) or an
// agent, which are the same (agent v2 §4).
func (c *check) media() {
	screenshots := c.screenshots()

	named := slices.Concat(
		c.image(maxIconBytes, "icon"),
		c.image(maxPreviewBytes, "ogImage"),
		c.image(maxIconBytes, "profile", "avatar"),
		screenshots,
		c.markdown(),
	)

	c.distinct(screenshots)

	if c.item == nil {
		if len(named) > 0 {
			c.lack(RuleMediaExists, named[0].pointer, missingRoot)
		}

		return
	}

	for _, file := range named {
		c.mediaFile(file)
	}
}

func (c *check) image(limit int64, field ...string) []mediaFile {
	name, stated := lookup(c.source.Value(), append([]string{"spec"}, field...)...).(string)
	if !stated {
		return nil
	}

	return []mediaFile{{path: name, pointer: document.Pointer(append([]string{"spec"}, field...)...), limit: limit}}
}

func (c *check) screenshots() []mediaFile {
	list, _ := c.spec("screenshots").([]any) //nolint:errcheck // absent when there are none
	found := make([]mediaFile, 0, len(list))

	for i, screenshot := range list {
		if name, stated := lookup(screenshot, "file").(string); stated {
			pointer := document.Pointer("spec", "screenshots", strconv.Itoa(i), "file")
			found = append(found, mediaFile{path: name, pointer: pointer, limit: maxImageBytes})
		}
	}

	return found
}

// distinct reports a screenshot that repeats an earlier one, at the later.
func (c *check) distinct(screenshots []mediaFile) {
	seen := map[string]bool{}

	for _, screenshot := range screenshots {
		if seen[screenshot.path] {
			c.report(RuleScreenshotsDistinct, "ERR_DUPLICATE_MEDIA_PATH", screenshot.pointer, "an earlier screenshot already uses this file")
		}

		seen[screenshot.path] = true
	}
}

// markdown decides the rules about every field written in Markdown (listing v2
// §4.1), and lists the images in them.
func (c *check) markdown() []mediaFile {
	var found []mediaFile

	read := func(field place) {
		if !field.present {
			return
		}

		used := readMarkdown([]byte(field.text()))
		for _, name := range used.images {
			found = append(found, mediaFile{path: name, pointer: field.pointer, limit: maxImageBytes})
		}

		if used.html {
			c.report(RuleNoRawHTML, "ERR_RAW_HTML", field.pointer, "holds raw HTML, which is not allowed; write it as code to show it")
		}

		if used.otherScheme {
			c.report(RuleLinkScheme, "ERR_DISALLOWED_SCHEME", field.pointer, "has a link that is not https:, http:, mailto: or a # fragment")
		}

		if used.otherImage {
			c.report(RuleImageLocal, "ERR_IMAGE_NOT_LOCAL", field.pointer, "shows an image that is not a png, jpg, jpeg or webp file under media/")
		}
	}

	spec := rootOf(c.source).at("spec")
	for _, name := range []string{"overview", "gettingStarted", "charter"} {
		read(spec.at(name))
	}

	answers := spec.at("faqs")
	for i := range answers.list() {
		read(answers.item(i).at("answer"))
	}

	return found
}

// markdown is what a CommonMark text has that the rules are about.
type markdown struct {
	// images are the media paths of its images, once each.
	images []string
	// html, otherScheme and otherImage say that it has something not allowed.
	html, otherScheme, otherImage bool
}

var permittedLink = regexp.MustCompile(`^(?:#|(?i:https?|mailto):)`)

func readMarkdown(source []byte) *markdown {
	found := &markdown{}

	root := goldmark.DefaultParser().Parse(text.NewReader(source))

	//nolint:errcheck // the walk fails only with an error of the function, which returns none
	_ = ast.Walk(root, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}

		switch node := node.(type) {
		case *ast.HTMLBlock, *ast.RawHTML:
			found.html = true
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

func (m *markdown) link(destination []byte) {
	m.otherScheme = m.otherScheme || !permittedLink.Match(util.URLEscape(destination, true))
}

func (m *markdown) image(destination []byte) {
	// The parser leaves character references in a destination for a renderer.
	name := string(util.URLEscape(destination, true))

	switch {
	case !mediaPath.MatchString(name):
		m.otherImage = true
	case !slices.Contains(m.images, name):
		m.images = append(m.images, name)
	}
}

// mediaFile decides whether an image is there, inside the item and small
// enough. The path is safe to repeat in a message: it has matched mediaPath.
func (c *check) mediaFile(file mediaFile) {
	target := c.item.resolve(file.path)

	if !contains(c.item.resolved, target) {
		c.report(RuleMediaInside, "ERR_PATH_ESCAPE", file.pointer, file.path+" leads outside the item")

		return
	}

	info, err := os.Stat(target)
	if err != nil || !info.Mode().IsRegular() {
		c.report(RuleMediaExists, "ERR_MEDIA_NOT_FOUND", file.pointer, "the item has no file "+file.path)

		return
	}

	if info.Size() > file.limit {
		c.report(RuleMediaSize, "ERR_MEDIA_TOO_LARGE", file.pointer,
			fmt.Sprintf("%s is %d bytes; the limit here is %d", file.path, info.Size(), file.limit))
	}
}
