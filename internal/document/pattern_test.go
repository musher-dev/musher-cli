package document

import (
	"strings"
	"testing"
)

// TestPatternsMatchAsECMAScript covers the constructs Go refuses or reads
// differently from ECMA-262, which JSON Schema patterns are written in.
func TestPatternsMatchAsECMAScript(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		pattern, matches, refuses string
	}{
		"unicode escape":          {`^[^\u0000-\u001f\u007f]+$`, "text é", "a\tb"},
		"space in a class":        {`^[^\s]+$`, "a\u200bb", "a\u00a0b"},
		"space outside a class":   {`^a\sb$`, "a\u2003b", "a_b"},
		"not a space":             {`^\S$`, "a", "\ufeff"},
		"any character":           {`^a.b$`, "a\u0085b", "a\u2028b"},
		"dot in a class":          {`^[.]$`, ".", "a"},
		"escaped dot":             {`^\.\/$`, "./", "a/"},
		"not a space, in a class": {`^[_\S]$`, "a", "\ufeff"},
		"neither":                 {`^[^x\S]$`, "\u2003", "a"},
		"bracket in a class":      {`^[[:a]+$`, "[:a", "b"},
		"control escape":          {`^\cJ$`, "\n", "J"},
		"code point escape":       {`^\u{e9}$`, "é", "e"},
		"bounds past Go's":        {`^[a-c]{1001,1024}$`, strings.Repeat("abc", 334), strings.Repeat("a", 1000)},
		"exact past Go's":         {`^a{1024}$`, strings.Repeat("a", 1024), strings.Repeat("a", 1023)},
		"open past Go's":          {`^\s{1001,}$`, strings.Repeat(" ", 1500), strings.Repeat(" ", 1000)},
		"bounds from nothing":     {`^a{0,1024}$`, "", strings.Repeat("a", 1025)},
		"nested bounds":           {`^(?:a{1,64}|\((?:b{1,64} ){1,8}\)){1,3}$`, "(b )a(bb b )", "aab"},
		"nested bounds, past":     {`^(?:[)(]{2,64}(?:c{1,64}){0,8}){0,2}d$`, "()c()cd", "()c()c()cd"},
		"escaped backslash":       {`^\\u0041$`, `\u0041`, "A"},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			compiled, err := CompilePattern(tt.pattern)
			if err != nil {
				t.Fatal(err)
			}

			if !compiled.MatchString(tt.matches) {
				t.Errorf("%s does not match %q", tt.pattern, tt.matches)
			}

			if compiled.MatchString(tt.refuses) {
				t.Errorf("%s matches %q", tt.pattern, tt.refuses)
			}

			if compiled.String() != tt.pattern {
				t.Errorf("prints as %s, want %s", compiled, tt.pattern)
			}
		})
	}
}

func TestPatternsWithNoTranslationAreRefused(t *testing.T) {
	t.Parallel()

	for _, pattern := range []string{`[^\S]a(`, `(?=a)`, `(`, `\c1`} {
		if _, err := CompilePattern(pattern); err == nil {
			t.Errorf("%s compiled", pattern)
		}
	}
}
