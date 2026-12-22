package document

import "testing"

// TestPatternsMatchAsECMAScript covers the constructs Go refuses or reads
// differently from ECMA-262, which JSON Schema patterns are written in.
func TestPatternsMatchAsECMAScript(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		pattern, matches, refuses string
	}{
		"unicode escape":        {`^[^\u0000-\u001f\u007f]+$`, "text é", "a\tb"},
		"space in a class":      {`^[^\s]+$`, "a\u200bb", "a\u00a0b"},
		"space outside a class": {`^a\sb$`, "a\u2003b", "a_b"},
		"not a space":           {`^\S$`, "a", "\ufeff"},
		"any character":         {`^a.b$`, "a\u0085b", "a\u2028b"},
		"dot in a class":        {`^[.]$`, ".", "a"},
		"escaped dot":           {`^\.\/$`, "./", "a/"},
		"nested bounds":         {`^(?:a{1,64}|\((?:b{1,64} ){1,8}\)){1,3}$`, "(b )a(bb b )", "aab"},
		"nested bounds, past":   {`^(?:[)(]{2,64}(?:c{1,64}){0,8}){0,2}d$`, "()c()cd", "()c()c()cd"},
		"escaped backslash":     {`^\\u0041$`, `\u0041`, "A"},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			compiled, err := compilePattern(tt.pattern)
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

	for _, pattern := range []string{`[\S]`, `(?=a)`, `(`} {
		if _, err := compilePattern(pattern); err == nil {
			t.Errorf("%s compiled", pattern)
		}
	}
}
