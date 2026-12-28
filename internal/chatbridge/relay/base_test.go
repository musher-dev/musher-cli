package relay_test

import (
	"strings"
	"testing"

	"github.com/musher-dev/musher-cli/internal/chatbridge/relay"
)

func TestParseBase(t *testing.T) {
	t.Parallel()

	for address, want := range map[string]string{
		"\thttps://api.example.test/bridge/v1/\n": "https://api.example.test/bridge/v1",
		"https://api.example.test:8443/b//":       "https://api.example.test:8443/b",
		"HTTPS://api.example.test/b":              "https://api.example.test/b",
	} {
		if got, err := relay.ParseBase(address); err != nil || got != want {
			t.Errorf("%q: %q, %v, want %q", address, got, err, want)
		}
	}

	for address, want := range map[string]string{
		"not a url":                         "is not a URL",
		"https://":                          "is not a URL",
		"https://a b/":                      "is not a URL",
		"http://api.example.test/b":         "must use https",
		"https://me:hunter2@example.test/b": "must not carry credentials",
		"https://api.example.test/b?x=1":    "must have no query",
		"https://api.example.test/b?":       "must have no query",
		"https://api.example.test/b#":       "must have no query",
		"https://api.example.test":          "must have a path",
		"https://api.example.test/":         "must have a path",
	} {
		_, err := relay.ParseBase(address)
		if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%q: %v, want %q", address, err, want)
		}
	}
}
