package workflow

import (
	"net/url"
	"slices"
	"strings"

	"github.com/musher-dev/musher-cli/internal/deployspec"
)

// secretEnv lists the variables of a musher.yaml whose values look like
// secrets, in order. That file had no way to say that one is.
func secretEnv(app *deployspec.App) []string {
	var keys []string

	for _, key := range sortedKeys(app.Spec.Workload.Env) {
		if looksSecret(key, app.Spec.Workload.Env[key]) {
			keys = append(keys, key)
		}
	}

	return keys
}

// looksSecret guesses from a variable's name, and from a value that carries a
// credential whatever its name. It leans towards yes: a wrong yes costs one
// --env, and a wrong no puts a secret in a file that gets committed.
func looksSecret(key, value string) bool {
	if strings.TrimSpace(value) == "" {
		return false
	}

	if strings.Contains(value, "PRIVATE KEY-----") || hasURLPassword(value) {
		return true
	}

	words := strings.FieldsFunc(strings.ToUpper(key), func(r rune) bool { return r == '_' || r == '-' || r == '.' })
	if len(words) == 0 || slices.Contains(words, "PUBLIC") || slices.Contains(words, "PUBLISHABLE") {
		return false
	}

	switch last := words[len(words)-1]; last {
	case "PASSWORD", "PASSWD", "PASSPHRASE", "SECRET", "SECRETS", "TOKEN", "APIKEY", "CREDENTIAL", "CREDENTIALS":
		return true
	case "KEY", "PASS", "PWD", "PAT":
		return len(words) > 1
	default:
		// Such as SECRET_KEY_BASE.
		return slices.Contains(words, "SECRET") && slices.Contains(words, "KEY") && last != "ID"
	}
}

// hasURLPassword reports whether a value is a URL with a password in it, as a
// database's address often is.
func hasURLPassword(value string) bool {
	address, err := url.Parse(strings.TrimSpace(value))
	if err != nil || address.User == nil {
		return false
	}

	password, _ := address.User.Password()

	return password != ""
}
