package project

import (
	"fmt"
	"os"
	"slices"
	"strconv"

	"github.com/musher-dev/musher-cli/internal/document"
	"github.com/musher-dev/musher-cli/internal/markdown"
)

// The size limits of listing v2 §5, in bytes.
const (
	maxIconBytes    = 1 << 20
	maxImageBytes   = 5 << 20
	maxPreviewBytes = 300 << 10
)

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

		used := markdown.Read([]byte(field.text()))
		for _, name := range used.Images {
			found = append(found, mediaFile{path: name, pointer: field.pointer, limit: maxImageBytes})
		}

		if used.HTML {
			c.report(RuleNoRawHTML, "ERR_RAW_HTML", field.pointer, "holds raw HTML, which is not allowed; write it as code to show it")
		}

		if used.OtherScheme {
			c.report(RuleLinkScheme, "ERR_DISALLOWED_SCHEME", field.pointer, "has a link that is not https:, http:, mailto: or a # fragment")
		}

		if used.OtherImage {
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

// mediaFile decides whether an image is there, inside the item and small
// enough. The path is safe to repeat in a message: internal/markdown has held it to
// listing v2 §5's grammar.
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
