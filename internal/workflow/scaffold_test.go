package workflow

import (
	"strings"
	"testing"
)

func TestSlugFromName(t *testing.T) {
	t.Parallel()

	for name, want := range map[string]string{
		"web":                   "web",
		"My App":                "my-app",
		"platform_api":          "platform-api",
		"acme.example.com":      "acme-example-com",
		"a--b_":                 "a-b",
		"":                      "",
		"/":                     "",
		".":                     "",
		"a":                     "",
		"9lives":                "",
		"001":                   "",
		"caf\u00e9":             "",
		"web (copy)":            "",
		strings.Repeat("a", 63): strings.Repeat("a", 63),
		strings.Repeat("a", 64): "",
	} {
		if got := SlugFromName(name); got != want {
			t.Errorf("SlugFromName(%q) = %q, want %q", name, got, want)
		}
	}
}
