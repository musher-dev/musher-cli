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
// schema holds a field to it. An image in Markdown that does not match breaks
// another rule, which this package does not decide.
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
		c.markdownImages(),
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
			c.report(RuleScreenshotsDistinct, screenshot.pointer, "an earlier screenshot already uses this file")
		}

		seen[screenshot.path] = true
	}
}

// markdownImages finds the images in every field written in Markdown.
func (c *check) markdownImages() []mediaFile {
	var found []mediaFile

	read := func(value any, pointer string) {
		source, stated := value.(string)
		if !stated {
			return
		}

		for _, name := range imagesIn([]byte(source)) {
			found = append(found, mediaFile{path: name, pointer: pointer, limit: maxImageBytes})
		}
	}

	for _, field := range []string{"overview", "gettingStarted", "charter"} {
		read(c.spec(field), document.Pointer("spec", field))
	}

	answers, _ := c.spec("faqs").([]any) //nolint:errcheck // absent when there are none
	for i, faq := range answers {
		read(lookup(faq, "answer"), document.Pointer("spec", "faqs", strconv.Itoa(i), "answer"))
	}

	return found
}

// imagesIn lists the media paths of the images in a CommonMark text, once each.
func imagesIn(source []byte) []string {
	var found []string

	root := goldmark.DefaultParser().Parse(text.NewReader(source))

	//nolint:errcheck // the walk fails only with an error of the function, which returns none
	_ = ast.Walk(root, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		image, isImage := node.(*ast.Image)
		if !entering || !isImage {
			return ast.WalkContinue, nil
		}

		// The parser leaves character references in a destination for a renderer.
		name := string(util.URLEscape(image.Destination, true))
		if mediaPath.MatchString(name) && !slices.Contains(found, name) {
			found = append(found, name)
		}

		return ast.WalkContinue, nil
	})

	return found
}

// mediaFile decides whether an image is there, inside the item and small
// enough. The path is safe to repeat in a message: it has matched mediaPath.
func (c *check) mediaFile(file mediaFile) {
	target := c.item.resolve(file.path)

	if !contains(c.item.resolved, target) {
		c.report(RuleMediaInside, file.pointer, file.path+" leads outside the item")

		return
	}

	info, err := os.Stat(target)
	if err != nil || !info.Mode().IsRegular() {
		c.report(RuleMediaExists, file.pointer, "the item has no file "+file.path)

		return
	}

	if info.Size() > file.limit {
		c.report(RuleMediaSize, file.pointer,
			fmt.Sprintf("%s is %d bytes; the limit here is %d", file.path, info.Size(), file.limit))
	}
}
