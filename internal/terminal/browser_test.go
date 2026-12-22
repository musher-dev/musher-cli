package terminal

import (
	"slices"
	"testing"

	"github.com/musher-dev/musher-cli/internal/env"
)

func TestBrowserCommands(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, system string
		environment  map[string]string
		want         []string
	}{
		{"macOS", "darwin", nil, []string{"open"}},
		{"Windows", "windows", nil, []string{"rundll32"}},
		{"a Linux desktop", "linux", map[string]string{env.Display: ":0"}, []string{"xdg-open"}},
		{"a Linux server", "linux", nil, nil},
		{"WSL", "linux", map[string]string{env.WSLDistro: "Ubuntu"}, []string{"wslview", "rundll32.exe"}},
		{"over SSH", "darwin", map[string]string{env.SSHConnection: "a b"}, nil},
		{"the person's choice, over SSH too", "linux", map[string]string{env.SSHConnection: "a b", env.Browser: "code-open"}, []string{"code-open"}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			var got []string
			for _, command := range browserCommands(test.system, func(key string) string { return test.environment[key] }) {
				got = append(got, command[0])
			}

			if !slices.Equal(got, test.want) {
				t.Errorf("commands = %v, want %v", got, test.want)
			}
		})
	}
}

func TestOpenBrowserSaysWhetherItCould(t *testing.T) {
	for command, want := range map[string]bool{"true": true, "false": false, "no-such-browser": false} {
		t.Setenv(env.Browser, command)

		if got := OpenBrowser(t.Context(), "https://example.com"); got != want {
			t.Errorf("OpenBrowser with BROWSER=%s = %v, want %v", command, got, want)
		}
	}
}
