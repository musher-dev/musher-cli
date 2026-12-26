package markdown_test

import (
	"testing"

	"github.com/musher-dev/musher-cli/internal/markdown"
)

func TestRead(t *testing.T) {
	t.Parallel()

	for source, bad := range map[string]bool{
		"See the *spring* [list](https://docs.example).": false,
		"`<b>` is code":                    false,
		"<b>bold</b>":                      true,
		"[file](ftp://files.example/a)":    true,
		"![x](https://docs.example/x.png)": true,
	} {
		found := markdown.Read([]byte(source))
		if got := found.HTML || found.OtherScheme || found.OtherImage; got != bad {
			t.Errorf("Read(%q) = %+v", source, found)
		}
	}
}
