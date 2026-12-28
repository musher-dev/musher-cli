package hostedagent

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

const (
	address = "https://relay.example.test/bridge/v1"
	secret  = "hunter2"
)

// configure sets the variables of the bridge, and the others to nothing.
func configure(t *testing.T, variables map[string]string) {
	t.Helper()

	for _, name := range []string{"MUSHER_CHAT_RELAY_URL", "MUSHER_CHAT_KEY", "MUSHER_CHAT_KEY_FILE", "HERMES_HOME", "OPENCLAW_STATE_DIR", "OPENCLAW_GATEWAY_PASSWORD"} {
		t.Setenv(name, variables[name])
	}
}

func keyFile(t *testing.T, content string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	return path
}

func TestTheKeyComesFromTheFileThatIsNamed(t *testing.T) {
	flagged, named := keyFile(t, "  of the flag\n"), keyFile(t, "of the variable")

	for name, test := range map[string]struct {
		flag      string
		variables map[string]string
		want      string
	}{
		"the flag":                     {flagged, map[string]string{"MUSHER_CHAT_KEY_FILE": named, "MUSHER_CHAT_KEY": "itself"}, "of the flag"},
		"the variable that names one":  {"", map[string]string{"MUSHER_CHAT_KEY_FILE": named, "MUSHER_CHAT_KEY": "itself"}, "of the variable"},
		"the variable that is the key": {"", map[string]string{"MUSHER_CHAT_KEY": " itself "}, "itself"},
	} {
		test.variables["MUSHER_CHAT_RELAY_URL"], test.variables["HERMES_HOME"] = address+"/", "/home/hermes"
		configure(t, test.variables)

		got, err := (&bridgeFlags{harness: "hermes", keyFile: test.flag}).settings()
		if err != nil || got == nil || *got != (settings{base: address, key: test.want, harness: "hermes", home: "/home/hermes"}) {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
}

func TestChatIsOffWithoutAnAddressOrAKey(t *testing.T) {
	empty := keyFile(t, "\n")

	for name, variables := range map[string]map[string]string{
		"nothing":       {},
		"no key":        {"MUSHER_CHAT_RELAY_URL": address},
		"a blank key":   {"MUSHER_CHAT_RELAY_URL": address, "MUSHER_CHAT_KEY": " "},
		"an empty file": {"MUSHER_CHAT_RELAY_URL": address, "MUSHER_CHAT_KEY_FILE": empty, "MUSHER_CHAT_KEY": secret},
		"no address":    {"MUSHER_CHAT_KEY": secret},
	} {
		configure(t, variables)

		if got, err := (&bridgeFlags{harness: "hermes"}).settings(); got != nil || err != nil {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
}

func TestEachHarnessHasItsDriver(t *testing.T) {
	configure(t, map[string]string{
		"MUSHER_CHAT_RELAY_URL": address, "MUSHER_CHAT_KEY": secret, "HERMES_HOME": t.TempDir(),
		"OPENCLAW_STATE_DIR": t.TempDir(), "OPENCLAW_GATEWAY_PASSWORD": " as it is ",
	})

	for name, want := range map[string]string{"hermes": "*hermes.Hermes", "openclaw": "*openclaw.OpenClaw", "OpenClaw": "*openclaw.OpenClaw"} {
		got, err := (&bridgeFlags{harness: name}).settings()
		if err != nil {
			t.Fatal(err)
		}

		if driver := fmt.Sprintf("%T", got.driver(nil, nil)); driver != want || !strings.EqualFold(got.harness, name) {
			t.Errorf("%s is driven by %s as %s", name, driver, got.harness)
		}

		if isOpenClaw := got.harness == "openclaw"; isOpenClaw != (got.password == " as it is ") {
			t.Errorf("%s has the password %q", name, got.password)
		}
	}
}

func TestWrongSettingsHaveAnExitCode(t *testing.T) {
	sound := map[string]string{"MUSHER_CHAT_RELAY_URL": address, "MUSHER_CHAT_KEY": secret, "HERMES_HOME": "/home/hermes", "OPENCLAW_STATE_DIR": "/data", "OPENCLAW_GATEWAY_PASSWORD": secret}

	for name, test := range map[string]struct {
		harness         string
		variable, value string
		code            int
		says            string
	}{
		"no harness":      {"", "", "", clierrors.ExitUsage, "--harness"},
		"another harness": {"other", "", "", clierrors.ExitUsage, "--harness does not take other"},
		"no https":        {"hermes", "MUSHER_CHAT_RELAY_URL", "http://a.test/b", clierrors.ExitConfig, "MUSHER_CHAT_RELAY_URL must use https"},
		"no home":         {"hermes", "HERMES_HOME", "", clierrors.ExitConfig, "HERMES_HOME is not set"},
		"no state":        {"openclaw", "OPENCLAW_STATE_DIR", "", clierrors.ExitConfig, "OPENCLAW_STATE_DIR is not set"},
		"no password":     {"openclaw", "OPENCLAW_GATEWAY_PASSWORD", "", clierrors.ExitConfig, "OPENCLAW_GATEWAY_PASSWORD is not set"},
		"no such file":    {"hermes", "MUSHER_CHAT_KEY_FILE", "/nowhere/key", clierrors.ExitConfig, "Cannot read the key"},
	} {
		configure(t, sound)

		if test.variable != "" {
			t.Setenv(test.variable, test.value)
		}

		_, err := (&bridgeFlags{harness: test.harness}).settings()
		if !clierrors.ExitsWith(err, test.code) || !strings.Contains(err.Error(), test.says) || strings.Contains(err.Error(), secret) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
